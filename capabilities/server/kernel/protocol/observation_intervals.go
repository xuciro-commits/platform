package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"platformserver/platform"
)

func intervalRuleSchema(kind string) platform.ExprSchema {
	refs := map[string]platform.ExprType{
		"sample.at":         {Kind: "datetime"},
		"sample.receivedAt": {Kind: "datetime"},
	}
	if kind == "pose" {
		refs["sample.inside"] = platform.ExprType{Kind: "boolean"}
		refs["sample.frame"] = platform.ExprType{Kind: "text"}
	} else {
		refs["sample.value"] = platform.ExprType{Kind: kind}
	}
	return platform.ExprSchema{Refs: refs}
}

func pointSegmentDistance(px, py float64, a, b platform.ObservationVertex) float64 {
	dx := b.X - a.X
	dy := b.Y - a.Y
	lenSq := dx*dx + dy*dy
	if lenSq <= 1e-18 {
		return math.Hypot(px-a.X, py-a.Y)
	}
	t := ((px-a.X)*dx + (py-a.Y)*dy) / lenSq
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-(a.X+t*dx), py-(a.Y+t*dy))
}

func CheckPoseContainment(pose platform.ObservationPose, fence platform.ObservationFence) (string, error) {
	if err := pose.Check(); err != nil {
		return "", err
	}
	if err := fence.Check(); err != nil {
		return "", err
	}
	if strings.TrimSpace(pose.Frame) != strings.TrimSpace(fence.Frame) {
		return "uncertain", nil
	}
	verts := fence.Poly
	if len(verts) == 0 {
		verts = []platform.ObservationVertex{
			{X: fence.MinX, Y: fence.MinY},
			{X: fence.MaxX, Y: fence.MinY},
			{X: fence.MaxX, Y: fence.MaxY},
			{X: fence.MinX, Y: fence.MaxY},
		}
	}
	minDist := math.Inf(1)
	inside := false
	for i, j := 0, len(verts)-1; i < len(verts); j, i = i, i+1 {
		d := pointSegmentDistance(pose.X, pose.Y, verts[j], verts[i])
		if d < minDist {
			minDist = d
		}
		xi, yi := verts[i].X, verts[i].Y
		xj, yj := verts[j].X, verts[j].Y
		if ((yi > pose.Y) != (yj > pose.Y)) && (pose.X < (xj-xi)*(pose.Y-yi)/(yj-yi)+xi) {
			inside = !inside
		}
	}
	if minDist < 1e-9 || minDist < pose.Accuracy {
		return "uncertain", nil
	}
	if inside {
		return "inside", nil
	}
	return "outside", nil
}

func decodeObservationPosePoint(raw string) (platform.ObservationPose, error) {
	var pose platform.ObservationPose
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 1024 {
		return pose, fmt.Errorf("state observation pose exceeds its bounded shape")
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&pose); err != nil {
		return pose, fmt.Errorf("state observation pose is invalid: %w", err)
	}
	if dec.More() {
		return pose, fmt.Errorf("state observation pose contains trailing tokens")
	}
	if err := pose.Check(); err != nil {
		return pose, err
	}
	return pose, nil
}

func intervalPointValue(kind, value string, engines ...platform.RuleEngine) (platform.ExprValue, error) {
	if kind == "decimal" {
		if err := platform.CheckObservationDecimal(value); err != nil {
			return platform.ExprValue{}, err
		}
	}
	var literal any = value
	if kind == "float" {
		f, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return platform.ExprValue{}, fmt.Errorf("state observation float values must be finite numbers")
		}
		literal = f
	}
	if kind == "boolean" {
		if value != "true" && value != "false" {
			return platform.ExprValue{}, fmt.Errorf("state observation boolean values must be true or false")
		}
		literal = value == "true"
	}
	if len(value) > 256 || kind == "choice" && value == "" {
		return platform.ExprValue{}, fmt.Errorf("state observation value exceeds its declared scalar shape")
	}
	program, err := platform.RuleEngineOf(engines).CompileExpr(platform.ExprLiteralValue(kind, literal), platform.ExprSchema{})
	if err != nil {
		return platform.ExprValue{}, err
	}
	result, err := program.Eval(platform.ExprContext{})
	return result.Value, err
}

func AnalyzeObservationIntervals(policy platform.ObservationIntervals, input platform.ObservationIntervalInput, now time.Time, engines ...platform.RuleEngine) (platform.ObservationIntervalResult, error) {
	out := platform.ObservationIntervalResult{
		Version:   platform.ObservationIntervalVersion,
		Revision:  input.Revision,
		Since:     input.Since,
		Until:     input.Until,
		Count:     len(input.Points),
		Intervals: []platform.ObservationInterval{},
		Unknown:   []platform.ObservationUnknown{},
	}
	if input.Since.IsZero() || !input.Since.Before(input.Until) || input.Until.Sub(input.Since) > time.Duration(platform.ObservationMaxWindowSeconds)*time.Second || input.Revision == "" || len(input.Revision) > 256 || len(input.Points) > platform.ObservationMaxPoints {
		return out, fmt.Errorf("state observations need a bounded window and source revision")
	}
	if err := policy.Check(platform.ObservationMaxWindowSeconds, engines...); err != nil {
		return out, err
	}
	condition, err := platform.RuleEngineOf(engines).CompileExpr(policy.When, intervalRuleSchema(policy.ValueKind))
	if err != nil {
		return out, err
	}
	type segment struct {
		since, until time.Time
		matching     bool
		unknown      string
	}
	var segments []segment
	appendSegment := func(s segment) {
		if !s.since.Before(s.until) {
			return
		}
		if len(segments) > 0 {
			if last := &segments[len(segments)-1]; last.until.Equal(s.since) && last.matching == s.matching && last.unknown == s.unknown {
				last.until = s.until
				return
			}
		}
		segments = append(segments, s)
	}
	counts := map[string]int64{}
	values := make([]platform.ExprValue, len(input.Points))
	poseStates := make([]string, len(input.Points))
	poseFrames := make([]string, len(input.Points))
	for i, point := range input.Points {
		untrusted := point.Clock == "untrusted"
		if point.At.Before(input.Since) || !point.At.Before(input.Until) || i > 0 && !input.Points[i-1].At.Before(point.At) || point.ReceivedAt.IsZero() || (!untrusted && point.ReceivedAt.Before(point.At)) || point.ReceivedAt.After(now) || !slices.Contains([]string{"good", "bad", "uncertain", "stale"}, point.Quality) {
			return out, fmt.Errorf("state observation points must preserve ordered event time, arrival time and quality")
		}
		effQuality := point.Quality
		if untrusted && effQuality == "good" {
			effQuality = "uncertain"
		}
		counts[effQuality]++
		if effQuality == "good" {
			if policy.ValueKind == "pose" {
				pose, err := decodeObservationPosePoint(point.Value)
				if err != nil {
					return out, err
				}
				state, err := CheckPoseContainment(pose, *policy.Fence)
				if err != nil {
					return out, err
				}
				poseStates[i] = state
				poseFrames[i] = strings.TrimSpace(pose.Frame)
			} else {
				value, err := intervalPointValue(policy.ValueKind, point.Value, engines...)
				if err != nil {
					return out, err
				}
				values[i] = value
			}
		}
	}
	coverage := input.Coverage
	if coverage == nil || coverage.AvailableSince.IsZero() || coverage.AvailableSince.After(input.Since) || coverage.CompleteUntil.Before(input.Until) || coverage.Truncated || coverage.Good != counts["good"] || coverage.Bad != counts["bad"] || coverage.Uncertain != counts["uncertain"] || coverage.Stale != counts["stale"] {
		out.Unknown = append(out.Unknown, platform.ObservationUnknown{Since: input.Since, Until: input.Until, Reason: "coverage"})
		return out, nil
	}
	cursor := input.Since
	for i, point := range input.Points {
		if cursor.Before(point.At) {
			appendSegment(segment{since: cursor, until: point.At, unknown: "gap"})
		}
		until := input.Until
		if i+1 < len(input.Points) {
			until = input.Points[i+1].At
		}
		if expires := point.At.Add(time.Duration(policy.MaxGapSeconds) * time.Second); expires.Before(until) {
			until = expires
		}
		s := segment{since: point.At, until: until}
		effQuality := point.Quality
		if point.Clock == "untrusted" && effQuality == "good" {
			effQuality = "uncertain"
		}
		switch {
		case point.ReceivedAt.After(input.Until.Add(time.Duration(policy.LatenessSeconds) * time.Second)):
			s.unknown = "late"
		case effQuality != "good":
			s.unknown = effQuality
		case policy.ValueKind == "pose" && poseStates[i] == "uncertain":
			s.unknown = "uncertain"
		default:
			refs := map[string]platform.ExprValue{
				"sample.at":         {Kind: "datetime", Status: "value", Data: platform.Raw(point.At.UTC())},
				"sample.receivedAt": {Kind: "datetime", Status: "value", Data: platform.Raw(point.ReceivedAt.UTC())},
			}
			if policy.ValueKind == "pose" {
				insideRaw := []byte("false")
				if poseStates[i] == "inside" {
					insideRaw = []byte("true")
				}
				refs["sample.inside"] = platform.ExprValue{Kind: "boolean", Status: "value", Data: insideRaw}
				refs["sample.frame"] = platform.ExprPresent("text", poseFrames[i])
			} else {
				refs["sample.value"] = values[i]
			}
			ctx := platform.ExprContext{
				Refs:  refs,
				Now:   now.UTC(),
				Today: now.UTC().Format(time.DateOnly),
			}
			evaluated, failure := condition.Eval(ctx)
			if failure != nil {
				return out, failure
			}
			if evaluated.Value.Status != "value" {
				s.unknown = "rule"
			} else {
				s.matching = bytes.Equal(evaluated.Value.Data, []byte("true"))
			}
		}
		appendSegment(s)
		cursor = until
	}
	if cursor.Before(input.Until) {
		appendSegment(segment{since: cursor, until: input.Until, unknown: "gap"})
	}
	for i, s := range segments {
		if s.unknown != "" {
			out.Unknown = append(out.Unknown, platform.ObservationUnknown{Since: s.since, Until: s.until, Reason: s.unknown})
		} else if s.matching {
			out.Intervals = append(out.Intervals, platform.ObservationInterval{
				Since:     s.since,
				Until:     s.until,
				OpenStart: i == 0 || segments[i-1].unknown != "",
				OpenEnd:   i == len(segments)-1 || segments[i+1].unknown != "",
			})
		}
	}
	if len(out.Intervals)+len(out.Unknown) > policy.MaxIntervals {
		return out, fmt.Errorf("state observation intervals exceed their declared result bound")
	}
	out.Ready = len(out.Unknown) == 0
	return out, nil
}

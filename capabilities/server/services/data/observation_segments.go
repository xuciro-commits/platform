package data

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	observationprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
)

type observationBindingWindow struct {
	ID         string    `json:"id"`
	Device     string    `json:"device"`
	ValidFrom  time.Time `json:"validFrom"`
	ValidUntil time.Time `json:"validUntil,omitempty"`
	HasUntil   bool      `json:"hasUntil,omitempty"`
}

func parseBindingTimestamp(raw json.RawMessage) (time.Time, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return time.Time{}, false
	}
	var text string
	if json.Unmarshal(trimmed, &text) != nil {
		return time.Time{}, false
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04"} {
		if parsed, err := time.Parse(layout, text); err == nil {
			return parsed.UTC(), true
		}
	}
	return time.Time{}, false
}

func (o Observations) resolveSubjectBindings(m platform.Member, app, subjectRecord string, b platform.ObservationSubjectBinding, at time.Time) ([]observationBindingWindow, []string, *platform.Error) {
	if o.host.QueryRecords == nil {
		return nil, nil, ObservationUnavailable(fmt.Errorf("observation binding query is unavailable"))
	}
	bindingEntity, found := o.host.Entity(b.Object.Name)
	if !found || bindingEntity.App != b.Object.App {
		return nil, nil, ObservationUnavailable(fmt.Errorf("observation subject binding object is unavailable"))
	}
	bindingFields := []string{b.SubjectField, b.DeviceField, b.ValidFromField}
	if b.ValidUntilField != "" {
		bindingFields = append(bindingFields, b.ValidUntilField)
	}
	slices.Sort(bindingFields)
	bindingFields = slices.Compact(bindingFields)

	withheld, refusal := o.host.AuthorizeRead(m, app, platform.AuthzRequest{
		Principal: m.ID,
		Tenant:    m.Tenant,
		Kind:      "read",
		Type:      bindingEntity.Type,
		Fields:    bindingFields,
	}, at)
	if refusal != nil {
		return nil, nil, refusal
	}
	if withheld {
		return nil, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Observation fields are outside this member's permissions")
	}

	domain := platform.Raw([][]any{{b.SubjectField, "=", subjectRecord}})
	rows, refusal := o.host.QueryRecords(m, bindingEntity.Type, platform.Query{Domain: domain, Sort: []string{"id"}, Limit: 256}, at)
	if refusal != nil {
		return nil, nil, refusal
	}
	var windows []observationBindingWindow
	var sources []string
	for _, row := range rows {
		raw := platform.Raw(row)
		var values map[string]json.RawMessage
		if json.Unmarshal(raw, &values) != nil {
			continue
		}
		var id, device string
		_ = json.Unmarshal(values["id"], &id)
		if id == "" {
			continue
		}
		rowWithheld, rowRefusal := o.host.AuthorizeRead(m, app, platform.AuthzRequest{
			Principal: m.ID,
			Tenant:    m.Tenant,
			Kind:      "read",
			Type:      bindingEntity.Type,
			Record:    id,
			Fields:    bindingFields,
		}, at)
		if rowRefusal != nil {
			return nil, nil, rowRefusal
		}
		if rowWithheld {
			return nil, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Observation fields are outside this member's permissions")
		}
		if json.Unmarshal(values[b.DeviceField], &device) != nil || strings.TrimSpace(device) == "" || len(device) > 256 {
			return nil, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A subject binding record needs a readable device identifier")
		}
		validFrom, okFrom := parseBindingTimestamp(values[b.ValidFromField])
		if !okFrom {
			return nil, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A subject binding record needs a valid start timestamp")
		}
		win := observationBindingWindow{ID: id, Device: strings.TrimSpace(device), ValidFrom: validFrom}
		if b.ValidUntilField != "" {
			if validUntil, okUntil := parseBindingTimestamp(values[b.ValidUntilField]); okUntil {
				if !validFrom.Before(validUntil) {
					return nil, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A subject binding end timestamp must follow its start timestamp")
				}
				win.ValidUntil = validUntil
				win.HasUntil = true
			}
		}
		windows = append(windows, win)
		sources = append(sources, bindingEntity.Type+"/"+id)
		for _, f := range bindingFields {
			sources = append(sources, bindingEntity.Type+"/"+id+"#"+f)
		}
	}
	slices.SortFunc(windows, func(a, b observationBindingWindow) int {
		if c := a.ValidFrom.Compare(b.ValidFrom); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	for i := 1; i < len(windows); i++ {
		prev, cur := windows[i-1], windows[i]
		if !prev.HasUntil || cur.ValidFrom.Before(prev.ValidUntil) {
			return nil, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Overlapping device bindings on the subject make telemetry attribution ambiguous")
		}
	}
	return windows, sources, nil
}

func (p ObservationPlan) resolveSegments(since, until time.Time) []platform.ObservationSegment {
	if !p.UseBindings {
		if p.Device == "" {
			return nil
		}
		return []platform.ObservationSegment{{Device: p.Device, Since: since, Until: until}}
	}
	if len(p.Bindings) == 0 {
		if p.Device != "" {
			return []platform.ObservationSegment{{Device: p.Device, Since: since, Until: until}}
		}
		return nil
	}
	var out []platform.ObservationSegment
	for _, b := range p.Bindings {
		segSince := since
		if b.ValidFrom.After(segSince) {
			segSince = b.ValidFrom
		}
		segUntil := until
		if b.HasUntil && b.ValidUntil.Before(segUntil) {
			segUntil = b.ValidUntil
		}
		if segSince.Before(segUntil) {
			out = append(out, platform.ObservationSegment{Device: b.Device, Since: segSince, Until: segUntil})
		}
	}
	return out
}

type rawObservationAdapterAnswer struct {
	Window    platform.ObservationWindow         `json:"window"`
	Points    []platform.ObservationPoint        `json:"points,omitempty"`
	Coverage  *platform.ObservationCoverage      `json:"coverage,omitempty"`
	Latest    *platform.ObservationSample        `json:"latest,omitempty"`
	Intervals *platform.ObservationIntervalInput `json:"intervals,omitempty"`
}

func (o Observations) callAdapter(ctx context.Context, plan ObservationPlan, device string, since, until time.Time, knownAt *time.Time, mode string, limit int, now time.Time) (rawObservationAdapterAnswer, error) {
	if IsInternalTelemetryAddress(plan.Connection.Address) {
		owner := o.host.DataOwner()
		if owner == nil || owner.Telemetry() == nil {
			return rawObservationAdapterAnswer{}, fmt.Errorf("observation telemetry store is unavailable")
		}
		return owner.Telemetry().QueryAdapter(plan.Info.Definition, device, since.UTC(), until.UTC(), knownAt, mode, limit, now)
	}
	var answer rawObservationAdapterAnswer
	var kt *time.Time
	if knownAt != nil {
		u := knownAt.UTC()
		kt = &u
	}
	body, err := json.Marshal(struct {
		Device  string     `json:"device"`
		Signal  string     `json:"signal"`
		Since   time.Time  `json:"since"`
		Until   time.Time  `json:"until"`
		KnownAt *time.Time `json:"knownAt,omitempty"`
		Mode    string     `json:"mode"`
		Limit   int        `json:"limit,omitempty"`
	}{device, plan.Info.Definition.Signal, since.UTC(), until.UTC(), kt, mode, limit})
	if err != nil {
		return answer, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, plan.Connection.Resolve(plan.Info.Definition.Path), bytes.NewReader(body))
	if err != nil {
		return answer, fmt.Errorf("observation adapter address is invalid")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if plan.Header != "" {
		request.Header.Set("Authorization", plan.Header)
	}
	response, err := o.host.Send(request, plan.Connection.AllowPrivate)
	if err != nil {
		return answer, fmt.Errorf("observation storage did not answer")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return answer, fmt.Errorf("observation storage answered %d", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, observationResponseBytes+1))
	if err != nil || len(raw) > observationResponseBytes {
		return answer, fmt.Errorf("observation answer exceeds its read budget")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&answer); err != nil {
		return answer, fmt.Errorf("observation storage returned an invalid shape")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return answer, fmt.Errorf("observation storage returned trailing data")
	}
	return answer, nil
}

func (o Observations) fetchMultiSegment(ctx context.Context, plan ObservationPlan, q ObservationRead, segments []platform.ObservationSegment, now time.Time) (platform.ObservationResult, error) {
	since, until := q.Since.UTC(), q.Until.UTC()
	result := platform.ObservationResult{
		Ref:      plan.Info.Ref,
		Version:  plan.Info.Version,
		Object:   plan.Info.Definition.Object,
		Record:   q.Record,
		Device:   plan.Device,
		Segments: segments,
		KnownAt:  q.KnownAt,
		Signal:   plan.Info.Definition.Signal,
		Sources:  plan.Sources,
	}
	if result.Device == "" && len(segments) > 0 {
		result.Device = segments[len(segments)-1].Device
	}

	if q.Mode == "intervals" {
		policy := *plan.Info.Definition.Intervals
		if len(segments) == 0 {
			emptyInput := platform.ObservationIntervalInput{
				Since:    since,
				Until:    until,
				Revision: "unbound",
				Points:   []platform.ObservationStatePoint{},
				Coverage: &platform.ObservationCoverage{AvailableSince: since, CompleteUntil: until},
			}
			analysis, err := observationprotocol.AnalyzeObservationIntervals(policy, emptyInput, now, o.host.Rules())
			if err != nil {
				return result, err
			}
			result.Intervals = &analysis
			return result, nil
		}
		var stitched []platform.ObservationStatePoint
		counts := map[string]int64{}
		revision := ""
		availSince := since
		completeUntil := until
		truncated := false
		coverageMissing := false

		for i, seg := range segments {
			ans, err := o.callAdapter(ctx, plan, seg.Device, seg.Since, seg.Until, q.KnownAt, "intervals", q.Limit, now)
			if err != nil {
				return result, err
			}
			if ans.Latest != nil && (result.Latest == nil || !ans.Latest.At.Before(result.Latest.At)) {
				result.Latest = ans.Latest
			}
			if ans.Intervals == nil || ans.Window != (platform.ObservationWindow{}) || len(ans.Points) > 0 || ans.Coverage != nil || !ans.Intervals.Since.Equal(seg.Since) || !ans.Intervals.Until.Equal(seg.Until) || len(ans.Intervals.Points) > q.Limit {
				return result, fmt.Errorf("state observations must match their requested window and bounded point shape")
			}
			if revision == "" {
				revision = ans.Intervals.Revision
			}
			cov := ans.Intervals.Coverage
			if cov == nil || cov.AvailableSince.IsZero() || cov.AvailableSince.After(seg.Since) || cov.CompleteUntil.Before(seg.Until) {
				coverageMissing = true
			} else {
				if i == 0 || cov.AvailableSince.Before(availSince) {
					availSince = cov.AvailableSince
				}
				if cov.CompleteUntil.Before(completeUntil) {
					completeUntil = cov.CompleteUntil
				}
				if cov.Truncated {
					truncated = true
				}
			}
			// Verify adapter's own coverage counts match its raw points before KnownAt / clock normalization
			rawCounts := map[string]int64{}
			for _, pt := range ans.Intervals.Points {
				rawCounts[pt.Quality]++
			}
			if cov == nil || cov.Good != rawCounts["good"] || cov.Bad != rawCounts["bad"] || cov.Uncertain != rawCounts["uncertain"] || cov.Stale != rawCounts["stale"] {
				coverageMissing = true
			}
			for _, pt := range ans.Intervals.Points {
				// Enforce strict event-time [seg.Since, seg.Until) attribution
				if pt.At.Before(seg.Since) || !pt.At.Before(seg.Until) {
					return result, fmt.Errorf("state observation points must preserve ordered event time, arrival time and quality")
				}
				// Enforce bi-temporal KnownAt cutoff: sample.ReceivedAt <= KnownAt
				if q.KnownAt != nil && pt.ReceivedAt.After(q.KnownAt.UTC()) {
					continue
				}
				if pt.ReceivedAt.Before(pt.At) && pt.Clock == "" {
					return result, fmt.Errorf("state observation points must preserve ordered event time, arrival time and quality")
				}
				effQuality := pt.Quality
				if pt.Clock == "untrusted" && effQuality == "good" {
					effQuality = "uncertain"
				}
				pt.Quality = effQuality
				counts[effQuality]++
				stitched = append(stitched, pt)
			}
		}
		if len(stitched) > q.Limit {
			return result, fmt.Errorf("observation points exceed the requested bounded read")
		}
		if availSince.After(since) {
			availSince = since
		}
		var mergedCov *platform.ObservationCoverage
		if !coverageMissing {
			mergedCov = &platform.ObservationCoverage{
				AvailableSince: availSince,
				CompleteUntil:  completeUntil,
				Truncated:      truncated,
				Good:           counts["good"],
				Bad:            counts["bad"],
				Uncertain:      counts["uncertain"],
				Stale:          counts["stale"],
			}
		}
		if revision == "" {
			revision = "stitched"
		}
		analysis, err := observationprotocol.AnalyzeObservationIntervals(policy, platform.ObservationIntervalInput{
			Since:    since,
			Until:    until,
			Revision: revision,
			Points:   stitched,
			Coverage: mergedCov,
		}, now, o.host.Rules())
		if err != nil {
			return result, err
		}
		result.Intervals = &analysis
		return result, nil
	}

	// Summary or Points mode over multiple segments (or empty unbound subject)
	unit := plan.Info.Definition.Unit
	if len(segments) == 0 {
		result.Window = platform.ObservationWindow{Since: since, Until: until, Unit: unit}
		if plan.Info.Definition.RequireComplete {
			return result, fmt.Errorf("observation window is not complete or is outside available storage")
		}
		return result, nil
	}
	var allPoints []platform.ObservationPoint
	sum := new(big.Rat)
	var minRat, maxRat *big.Rat
	var minStr, maxStr, firstStr, lastStr string
	var firstAt, lastAt time.Time
	var totalCount int64
	mergedCov := &platform.ObservationCoverage{AvailableSince: since, CompleteUntil: until}
	hasCov := true

	segMode := q.Mode
	segLimit := q.Limit
	if len(segments) > 1 && q.Mode == "summary" {
		segMode = "points"
		segLimit = platform.ObservationMaxPoints
	}
	for _, seg := range segments {
		ans, err := o.callAdapter(ctx, plan, seg.Device, seg.Since, seg.Until, q.KnownAt, segMode, segLimit, now)
		if err != nil {
			return result, err
		}
		if ans.Latest != nil && (result.Latest == nil || !ans.Latest.At.Before(result.Latest.At)) {
			result.Latest = ans.Latest
		}
		if ans.Intervals != nil {
			return result, fmt.Errorf("state intervals cannot replace a numeric observation window")
		}
		if err := observationprotocol.CheckObservationWindowRange(ans.Window, seg.Since, seg.Until, unit); err != nil {
			return result, err
		}
		if ans.Coverage == nil {
			hasCov = false
		} else {
			if ans.Coverage.AvailableSince.After(seg.Since) || ans.Coverage.CompleteUntil.Before(seg.Until) || ans.Coverage.Truncated {
				mergedCov.Truncated = true
			}
			mergedCov.Good += ans.Coverage.Good
			mergedCov.Bad += ans.Coverage.Bad
			mergedCov.Uncertain += ans.Coverage.Uncertain
			mergedCov.Stale += ans.Coverage.Stale
		}
		if len(segments) == 1 {
			if plan.Info.Definition.RequireComplete {
				if ans.Coverage == nil {
					return result, fmt.Errorf("observation storage did not declare window coverage")
				}
				if err := observationprotocol.CheckObservationCoverage(*ans.Coverage, ans.Window); err != nil {
					return result, err
				}
			}
			if q.Mode == "summary" && len(ans.Points) > 0 || q.Mode == "points" && len(ans.Points) > q.Limit {
				return result, fmt.Errorf("observation storage exceeded the requested point shape")
			}
			if q.Mode == "points" {
				if err := observationprotocol.CheckObservationPoints(ans.Points, ans.Window, q.Limit); err != nil {
					return result, err
				}
			}
			result.Window, result.Points, result.Coverage = ans.Window, ans.Points, ans.Coverage
			return result, nil
		}
		if err := observationprotocol.CheckObservationPoints(ans.Points, ans.Window, segLimit); err != nil {
			return result, err
		}
		for _, pt := range ans.Points {
			r, ok := new(big.Rat).SetString(pt.Value)
			if !ok {
				return result, fmt.Errorf("invalid decimal observation point")
			}
			if totalCount == 0 {
				minRat, maxRat = new(big.Rat).Set(r), new(big.Rat).Set(r)
				minStr, maxStr, firstStr = pt.Value, pt.Value, pt.Value
				firstAt = pt.At
			} else {
				if r.Cmp(minRat) < 0 {
					minRat.Set(r)
					minStr = pt.Value
				}
				if r.Cmp(maxRat) > 0 {
					maxRat.Set(r)
					maxStr = pt.Value
				}
			}
			sum.Add(sum, r)
			lastStr, lastAt = pt.Value, pt.At
			totalCount++
			if q.Mode == "points" {
				allPoints = append(allPoints, pt)
			}
		}
	}
	win := platform.ObservationWindow{Since: since, Until: until, Unit: unit, Count: totalCount}
	if totalCount > 0 {
		avg := new(big.Rat).Quo(sum, big.NewRat(totalCount, 1))
		win.Min, win.Max = minStr, maxStr
		win.Sum = strings.TrimRight(strings.TrimRight(sum.FloatString(6), "0"), ".")
		win.Mean = strings.TrimRight(strings.TrimRight(avg.FloatString(6), "0"), ".")
		win.First, win.Last = firstStr, lastStr
		win.FirstAt, win.LastAt = firstAt, lastAt
	}
	if q.Mode == "points" && len(allPoints) > q.Limit {
		return result, fmt.Errorf("observation points exceed the requested bounded read")
	}
	result.Window = win
	if q.Mode == "points" {
		result.Points = allPoints
	}
	if hasCov {
		result.Coverage = mergedCov
	}
	if plan.Info.Definition.RequireComplete {
		if result.Coverage == nil {
			return result, fmt.Errorf("observation storage did not declare window coverage")
		}
		if err := observationprotocol.CheckObservationCoverage(*result.Coverage, result.Window); err != nil {
			return result, err
		}
	}
	return result, nil
}

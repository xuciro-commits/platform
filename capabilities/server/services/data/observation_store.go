package data

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

const (
	InternalTelemetryAddress    = "https://telemetry.platform.internal"
	TelemetryMaxPointsPerStream = 2048
	TelemetryMaxStreams         = 2048
	TelemetryMaxIngestBatch     = 1000
)

func IsInternalTelemetryAddress(address string) bool {
	return strings.TrimRight(strings.TrimSpace(address), "/") == InternalTelemetryAddress
}

type ObservationSampleInput struct {
	Device     string     `json:"device"`
	Value      any        `json:"value,omitempty"`
	Quality    string     `json:"quality,omitempty"`
	At         time.Time  `json:"at"`
	ReceivedAt *time.Time `json:"receivedAt,omitempty"`
	Clock      string     `json:"clock,omitempty"`
	Sequence   string     `json:"sequence,omitempty"`
	Reason     string     `json:"reason,omitempty"`
}

type ObservationIngestRequest struct {
	fieldDisplay bool                     // Set only after resolving the paired instrument and its source.
	Samples      []ObservationSampleInput `json:"samples"`
}

type ObservationIngestAnswer struct {
	Accepted int    `json:"accepted"`
	Revision string `json:"revision"`
}

type telemetryStreamKey struct {
	Device string
	Signal string
}

type storedTelemetryPoint struct {
	Sample platform.ObservationSample
	Scalar string
}

type telemetryRingStream struct {
	Points      []storedTelemetryPoint
	LastEvicted time.Time
	LastTouched time.Time
	RevisionSeq uint64
}

type telemetrySubscriber struct {
	id      uint64
	signals map[string]bool
	ch      chan platform.ObservationSample
}

type TelemetryStore struct {
	mu          sync.RWMutex
	streams     map[telemetryStreamKey]*telemetryRingStream
	subscribers map[uint64]*telemetrySubscriber
	nextSubID   uint64
	generation  string
}

func newTelemetryStore() *TelemetryStore {
	return &TelemetryStore{
		streams:     make(map[telemetryStreamKey]*telemetryRingStream),
		subscribers: make(map[uint64]*telemetrySubscriber),
		generation:  "ring-v1",
	}
}

func (s *TelemetryStore) Subscribe(signals []string) (<-chan platform.ObservationSample, func()) {
	filter := make(map[string]bool, len(signals))
	for _, sig := range signals {
		filter[sig] = true
	}
	ch := make(chan platform.ObservationSample, 256)
	s.mu.Lock()
	s.nextSubID++
	id := s.nextSubID
	s.subscribers[id] = &telemetrySubscriber{id: id, signals: filter, ch: ch}
	s.mu.Unlock()
	cancel := func() {
		s.mu.Lock()
		if sub, ok := s.subscribers[id]; ok {
			delete(s.subscribers, id)
			close(sub.ch)
		}
		s.mu.Unlock()
	}
	return ch, cancel
}

func normalizeTelemetryValue(def platform.ObservationDefinition, quality string, rawValue any) (string, any, string, error) {
	valueKind := "decimal"
	if def.Intervals != nil {
		valueKind = def.Intervals.ValueKind
	}
	if rawValue == nil {
		if quality != "good" {
			return "", nil, valueKind, nil
		}
		return "", nil, valueKind, fmt.Errorf("good-quality telemetry samples require a value")
	}
	encoded, err := json.Marshal(rawValue)
	if err != nil || len(encoded) > 2048 {
		return "", nil, valueKind, fmt.Errorf("telemetry sample value exceeds its bounded shape")
	}
	switch valueKind {
	case "pose":
		var pose platform.ObservationPose
		if rawText, ok := rawValue.(string); ok {
			encoded = []byte(rawText)
		}
		dec := json.NewDecoder(bytes.NewReader(encoded))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&pose); err != nil || dec.More() {
			return "", nil, valueKind, fmt.Errorf("telemetry pose sample requires frame, x, y and accuracy")
		}
		if err := pose.Check(); err != nil {
			return "", nil, valueKind, err
		}
		canonical, err := json.Marshal(pose)
		if err != nil {
			return "", nil, valueKind, err
		}
		return string(canonical), pose, "pose", nil
	case "boolean":
		switch v := rawValue.(type) {
		case bool:
			return strconv.FormatBool(v), v, "boolean", nil
		case string:
			if v == "true" || v == "false" {
				return v, v == "true", "boolean", nil
			}
		}
		return "", nil, valueKind, fmt.Errorf("telemetry boolean sample must be true or false")
	case "choice":
		text, ok := rawValue.(string)
		text = strings.TrimSpace(text)
		if !ok || text == "" || len(text) > 256 {
			return "", nil, valueKind, fmt.Errorf("telemetry choice sample must be a non-empty scalar string")
		}
		return text, text, "choice", nil
	case "float":
		var text string
		switch v := rawValue.(type) {
		case string:
			text = strings.TrimSpace(v)
		case float64, int, int64, json.Number:
			text = strings.TrimSpace(string(encoded))
		default:
			return "", nil, valueKind, fmt.Errorf("telemetry float sample must be a finite number")
		}
		f, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return "", nil, valueKind, fmt.Errorf("telemetry float sample must be a finite number")
		}
		formatted := strconv.FormatFloat(f, 'g', -1, 64)
		return formatted, f, "float", nil
	default:
		var text string
		switch v := rawValue.(type) {
		case string:
			text = strings.TrimSpace(v)
		case float64, int, int64, json.Number:
			text = strings.TrimSpace(string(encoded))
		default:
			return "", nil, valueKind, fmt.Errorf("telemetry decimal sample must be a decimal value")
		}
		if err := platform.CheckObservationDecimal(text); err != nil {
			return "", nil, valueKind, err
		}
		return text, text, "decimal", nil
	}
}

func (s *TelemetryStore) Append(connName string, def platform.ObservationDefinition, batch []ObservationSampleInput, now time.Time) (int, string, *platform.Error) {
	if len(batch) == 0 || len(batch) > TelemetryMaxIngestBatch {
		return 0, "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Provide between 1 and 1000 telemetry samples per batch")
	}
	prepared := make([]storedTelemetryPoint, 0, len(batch))
	for _, item := range batch {
		device := strings.TrimSpace(item.Device)
		if device == "" || len(device) > 256 || strings.ContainsAny(device, "\x00\r\n") {
			return 0, "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Each telemetry sample needs a bounded device identifier")
		}
		if item.At.IsZero() {
			return 0, "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Each telemetry sample needs an event timestamp")
		}
		receivedAt := now.UTC()
		if item.ReceivedAt != nil {
			if item.ReceivedAt.IsZero() || item.ReceivedAt.After(now.Add(time.Minute)) {
				return 0, "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Telemetry sample receivedAt cannot exceed the current clock")
			}
			receivedAt = item.ReceivedAt.UTC()
		}
		clock := strings.TrimSpace(item.Clock)
		if clock != "" && clock != "trusted" && clock != "untrusted" {
			return 0, "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Telemetry sample clock must be trusted or untrusted")
		}
		if receivedAt.Before(item.At.UTC()) && clock != "untrusted" {
			return 0, "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Telemetry sample event timestamp exceeds arrival timestamp without untrusted clock flag")
		}
		quality := strings.TrimSpace(item.Quality)
		if quality == "" {
			quality = "good"
		}
		if !slices.Contains([]string{"good", "bad", "uncertain", "stale"}, quality) {
			return 0, "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Telemetry sample quality must be good, bad, uncertain or stale")
		}
		scalar, structured, sampleType, err := normalizeTelemetryValue(def, quality, item.Value)
		if err != nil {
			return 0, "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "{why}", err.Error())
		}
		prepared = append(prepared, storedTelemetryPoint{
			Scalar: scalar,
			Sample: platform.ObservationSample{
				Device:     device,
				Signal:     def.Signal,
				Type:       sampleType,
				Value:      structured,
				Unit:       def.Unit,
				Quality:    quality,
				At:         item.At.UTC(),
				ReceivedAt: receivedAt,
				Reason:     strings.TrimSpace(item.Reason),
				Source: platform.ObservationSampleSource{
					Connection: connName,
					Generation: s.generation,
					Sequence:   strings.TrimSpace(item.Sequence),
					Clock:      clock,
				},
			},
		})
	}

	retentionCutoff := now.UTC().Add(-time.Duration(def.ExpectedRetentionSeconds) * time.Second)
	var broadcast []platform.ObservationSample
	lastRevision := "ring-0"

	s.mu.Lock()
	for _, pt := range prepared {
		key := telemetryStreamKey{Device: pt.Sample.Device, Signal: pt.Sample.Signal}
		stream, exists := s.streams[key]
		if !exists {
			if len(s.streams) >= TelemetryMaxStreams {
				var oldestKey telemetryStreamKey
				var oldestTouch time.Time
				first := true
				for k, candidate := range s.streams {
					if first || candidate.LastTouched.Before(oldestTouch) {
						oldestKey = k
						oldestTouch = candidate.LastTouched
						first = false
					}
				}
				if !first {
					delete(s.streams, oldestKey)
				}
			}
			stream = &telemetryRingStream{}
			s.streams[key] = stream
		}
		stream.RevisionSeq++
		rev := fmt.Sprintf("ring-%d", stream.RevisionSeq)
		pt.Sample.Source.Revision = rev
		lastRevision = rev
		stream.LastTouched = now.UTC()

		idx, exact := slices.BinarySearchFunc(stream.Points, pt.Sample.At, func(existing storedTelemetryPoint, target time.Time) int {
			return existing.Sample.At.Compare(target)
		})
		if exact {
			stream.Points[idx] = pt
		} else {
			stream.Points = slices.Insert(stream.Points, idx, pt)
		}

		pruneIdx := 0
		for pruneIdx < len(stream.Points) && stream.Points[pruneIdx].Sample.At.Before(retentionCutoff) {
			stream.LastEvicted = stream.Points[pruneIdx].Sample.At
			pruneIdx++
		}
		if pruneIdx > 0 {
			stream.Points = slices.Clone(stream.Points[pruneIdx:])
		}
		if overflow := len(stream.Points) - TelemetryMaxPointsPerStream; overflow > 0 {
			stream.LastEvicted = stream.Points[overflow-1].Sample.At
			stream.Points = slices.Clone(stream.Points[overflow:])
		}
		broadcast = append(broadcast, pt.Sample)
	}
	subs := make([]*telemetrySubscriber, 0, len(s.subscribers))
	for _, sub := range s.subscribers {
		subs = append(subs, sub)
	}
	s.mu.Unlock()

	for _, sample := range broadcast {
		for _, sub := range subs {
			if len(sub.signals) > 0 && !sub.signals[sample.Signal] {
				continue
			}
			select {
			case sub.ch <- sample:
			default:
			}
		}
	}
	return len(prepared), lastRevision, nil
}

func (s *TelemetryStore) LatestBefore(device, signal string, since, until time.Time, knownAt *time.Time) *platform.ObservationSample {
	s.mu.RLock()
	defer s.mu.RUnlock()
	stream, exists := s.streams[telemetryStreamKey{Device: device, Signal: signal}]
	if !exists || len(stream.Points) == 0 {
		return nil
	}
	for i := len(stream.Points) - 1; i >= 0; i-- {
		sample := stream.Points[i].Sample
		if !sample.At.Before(until) {
			continue
		}
		if sample.At.Before(since) {
			break
		}
		if knownAt != nil && sample.ReceivedAt.After(knownAt.UTC()) {
			continue
		}
		cp := sample
		return &cp
	}
	return nil
}

func (s *TelemetryStore) QueryAdapter(def platform.ObservationDefinition, device string, since, until time.Time, knownAt *time.Time, mode string, limit int, now time.Time) (rawObservationAdapterAnswer, error) {
	var out rawObservationAdapterAnswer
	retentionFloor := now.UTC().Add(-time.Duration(def.ExpectedRetentionSeconds) * time.Second)
	completeUntil := now.UTC()
	if knownAt != nil && knownAt.UTC().Before(completeUntil) {
		completeUntil = knownAt.UTC()
	}
	if until.After(completeUntil) && knownAt == nil {
		completeUntil = until
	}

	s.mu.RLock()
	stream := s.streams[telemetryStreamKey{Device: device, Signal: def.Signal}]
	var pointsCopy []storedTelemetryPoint
	var lastEvicted time.Time
	rev := "ring-0"
	if stream != nil {
		pointsCopy = slices.Clone(stream.Points)
		lastEvicted = stream.LastEvicted
		rev = fmt.Sprintf("ring-%d", stream.RevisionSeq)
	}
	s.mu.RUnlock()

	availSince := retentionFloor
	if !lastEvicted.IsZero() {
		floor := lastEvicted.Add(time.Nanosecond)
		if len(pointsCopy) > 0 && pointsCopy[0].Sample.At.After(floor) {
			floor = pointsCopy[0].Sample.At
		}
		if floor.After(availSince) {
			availSince = floor
		}
	}

	var matched []storedTelemetryPoint
	for _, pt := range pointsCopy {
		if pt.Sample.At.Before(since) {
			continue
		}
		if !pt.Sample.At.Before(until) {
			break
		}
		if knownAt != nil && pt.Sample.ReceivedAt.After(knownAt.UTC()) {
			continue
		}
		matched = append(matched, pt)
	}

	truncated := false
	if limit > 0 && len(matched) > limit {
		matched = matched[:limit]
		truncated = true
	}

	counts := map[string]int64{}
	var latest *platform.ObservationSample
	for i := range matched {
		counts[matched[i].Sample.Quality]++
		cp := matched[i].Sample
		latest = &cp
	}

	cov := &platform.ObservationCoverage{
		AvailableSince: availSince,
		CompleteUntil:  completeUntil,
		Truncated:      truncated,
		Good:           counts["good"],
		Bad:            counts["bad"],
		Uncertain:      counts["uncertain"],
		Stale:          counts["stale"],
	}

	if mode == "intervals" {
		statePoints := make([]platform.ObservationStatePoint, 0, len(matched))
		for _, pt := range matched {
			statePoints = append(statePoints, platform.ObservationStatePoint{
				At:         pt.Sample.At,
				ReceivedAt: pt.Sample.ReceivedAt,
				Quality:    pt.Sample.Quality,
				Value:      pt.Scalar,
				Clock:      pt.Sample.Source.Clock,
			})
		}
		out.Intervals = &platform.ObservationIntervalInput{
			Since:    since,
			Until:    until,
			Revision: rev,
			Points:   statePoints,
			Coverage: cov,
		}
		out.Latest = latest
		return out, nil
	}

	win := platform.ObservationWindow{Since: since, Until: until, Unit: def.Unit}
	sum := new(big.Rat)
	var minRat, maxRat *big.Rat
	var obsPoints []platform.ObservationPoint
	for _, pt := range matched {
		if pt.Sample.Quality != "good" {
			continue
		}
		r, ok := new(big.Rat).SetString(pt.Scalar)
		if !ok {
			return out, fmt.Errorf("invalid decimal observation point")
		}
		if win.Count == 0 {
			minRat, maxRat = new(big.Rat).Set(r), new(big.Rat).Set(r)
			win.Min, win.Max, win.First = pt.Scalar, pt.Scalar, pt.Scalar
			win.FirstAt = pt.Sample.At
		} else {
			if r.Cmp(minRat) < 0 {
				minRat.Set(r)
				win.Min = pt.Scalar
			}
			if r.Cmp(maxRat) > 0 {
				maxRat.Set(r)
				win.Max = pt.Scalar
			}
		}
		sum.Add(sum, r)
		win.Last, win.LastAt = pt.Scalar, pt.Sample.At
		win.Count++
		if mode == "points" {
			obsPoints = append(obsPoints, platform.ObservationPoint{At: pt.Sample.At, Value: pt.Scalar})
		}
	}
	if win.Count > 0 {
		avg := new(big.Rat).Quo(sum, big.NewRat(win.Count, 1))
		win.Sum = strings.TrimRight(strings.TrimRight(sum.FloatString(6), "0"), ".")
		win.Mean = strings.TrimRight(strings.TrimRight(avg.FloatString(6), "0"), ".")
	}
	out.Window = win
	out.Points = obsPoints
	out.Coverage = cov
	out.Latest = latest
	return out, nil
}

type ObservationIngestPlan struct {
	Info       ObservationInfo
	Connection Connection
	Owner      *Owner
}

func (o Observations) PrepareIngest(m platform.Member, ref platform.AssetRef, req ObservationIngestRequest, at time.Time) (ObservationIngestPlan, *platform.Error) {
	var plan ObservationIngestPlan
	m, refusal := o.host.ObservationMember(m)
	if refusal != nil {
		return plan, refusal
	}
	if ref.Kind != platform.AssetObservation || ref.Check() != nil {
		return plan, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose a declared observation source")
	}
	if req.fieldDisplay {
		_, refusal = o.host.AuthorizeRead(m, App, platform.AuthzRequest{Principal: m.ID, Tenant: m.Tenant, Kind: "action", Type: "field.measurement", Action: "field.measurement.capture"}, at)
	} else {
		refusal = o.host.AuthorizeObservation(m, App, ref.Name+".ingest", "action", []string{Builder, Integrator}, at)
	}
	if refusal != nil {
		return plan, refusal
	}
	definitions, err := o.host.ObservationDefinitions(m)
	if err != nil {
		return plan, ObservationUnavailable(err)
	}
	for _, definition := range definitions {
		if definition.Ref == ref && definition.Observation != nil {
			if definition.OwnerRecord != "" && !o.host.ObservationSourceActive(definition.OwnerRecord) {
				continue
			}
			plan.Info = ObservationInfo{Ref: ref, Version: definition.Version, Definition: *definition.Observation}
			break
		}
	}
	if req.fieldDisplay {
		d := plan.Info.Definition
		if d.Scheduled || d.Decision != nil || d.Unit != "g" || d.Object.Name != "field.station" || d.SubjectBinding == nil || d.SubjectBinding.Object.Name != "field.binding" {
			return plan, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
		}
	}
	if plan.Info.Version == "" {
		return plan, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Observation is unavailable to this member")
	}
	connections, _, refusal := o.host.ObservationConnections()
	if refusal != nil {
		return plan, refusal
	}
	for _, connection := range connections {
		if connection.Name == plan.Info.Definition.Connection.Name && !connection.Archived {
			if plan.Connection.ID != "" {
				return plan, ObservationUnavailable(fmt.Errorf("observation connection is ambiguous"))
			}
			plan.Connection = connection
		}
	}
	if plan.Connection.ID == "" || plan.Connection.State != "ready" {
		return plan, ObservationUnavailable(fmt.Errorf("observation connection is not ready"))
	}
	owner := o.host.DataOwner()
	if owner == nil || owner.Telemetry() == nil {
		return plan, ObservationUnavailable(fmt.Errorf("observation telemetry store is unavailable"))
	}
	plan.Connection, err = owner.ExecutionConnection(plan.Connection)
	if err != nil {
		return plan, ObservationUnavailable(err)
	}
	if !IsInternalTelemetryAddress(plan.Connection.Address) {
		return plan, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Observation source uses an external adapter rather than built-in telemetry storage")
	}
	if !(platform.MarkingSet{Level: plan.Connection.Marking, Compartments: plan.Connection.Compartments}).Cleared(m) {
		return plan, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The data carries a marking the caller is not cleared for")
	}
	plan.Owner = owner
	return plan, nil
}

func (o Observations) Ingest(req ObservationIngestRequest, now time.Time, prepare func() (ObservationIngestPlan, *platform.Error)) (ObservationIngestAnswer, *platform.Error) {
	plan, refusal := prepare()
	if refusal != nil {
		return ObservationIngestAnswer{}, refusal
	}
	accepted, revision, refusal := plan.Owner.Telemetry().Append(plan.Connection.Name, plan.Info.Definition, req.Samples, now)
	if refusal != nil {
		return ObservationIngestAnswer{}, refusal
	}
	return ObservationIngestAnswer{Accepted: accepted, Revision: revision}, nil
}

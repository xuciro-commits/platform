package data

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	observationprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
)

const ObservationStreamMaxRecords = 64

type ObservationStreamFrame struct {
	Kind        string                      `json:"kind" enum:"snapshot,sample,gap"`
	Ref         platform.AssetRef           `json:"ref"`
	Object      platform.AssetRef           `json:"object"`
	Record      string                      `json:"record"`
	Device      string                      `json:"device,omitempty"`
	Status      string                      `json:"status" enum:"ok,uncertain,gap,bad,stale,unbound"`
	Containment string                      `json:"containment,omitempty" enum:"inside,outside,uncertain"`
	At          time.Time                   `json:"at"`
	Sample      *platform.ObservationSample `json:"sample,omitempty"`
	Reason      string                      `json:"reason,omitempty"`
}

func parseObservationStreamRecords(raw string) ([]string, bool) {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		id := strings.TrimSpace(part)
		if id == "" {
			continue
		}
		if len(id) > 200 || strings.ContainsAny(id, "/\x00\r\n") {
			return nil, false
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) == 0 || len(out) > ObservationStreamMaxRecords {
		return nil, false
	}
	return out, true
}

func (p ObservationPlan) matchesDeviceAt(device string, at time.Time) bool {
	if device == "" {
		return false
	}
	if !p.UseBindings {
		return p.Device == device
	}
	if len(p.Bindings) == 0 {
		return p.Device != "" && p.Device == device
	}
	for _, b := range p.Bindings {
		if b.Device != device {
			continue
		}
		if !at.Before(b.ValidFrom) && (!b.HasUntil || at.Before(b.ValidUntil)) {
			return true
		}
	}
	return false
}

func (p ObservationPlan) maxGapDuration() time.Duration {
	def := p.Info.Definition
	if def.Intervals != nil && def.Intervals.MaxGapSeconds > 0 {
		return time.Duration(def.Intervals.MaxGapSeconds) * time.Second
	}
	sec := def.ExpectedGranularitySeconds * 3
	if sec < 1 {
		sec = def.WindowSeconds
	}
	return time.Duration(sec) * time.Second
}

func classifyStreamSample(def platform.ObservationDefinition, sample platform.ObservationSample) (status, containment, reason string) {
	effQuality := sample.Quality
	if sample.Source.Clock == "untrusted" && effQuality == "good" {
		effQuality = "uncertain"
	}
	if effQuality != "good" {
		return effQuality, "", effQuality
	}
	if def.Intervals != nil && def.Intervals.ValueKind == "pose" && def.Intervals.Fence != nil {
		var pose platform.ObservationPose
		if json.Unmarshal(platform.Raw(sample.Value), &pose) != nil {
			return "bad", "", "bad"
		}
		c, err := observationprotocol.CheckPoseContainment(pose, *def.Intervals.Fence)
		if err != nil {
			return "bad", "", "bad"
		}
		if c == "uncertain" {
			return "uncertain", "uncertain", "uncertain"
		}
		return "ok", c, ""
	}
	return "ok", "", ""
}

func (o Observations) PrepareMany(m platform.Member, ref platform.AssetRef, records []string, at time.Time) ([]ObservationPlan, *platform.Error) {
	plans := make([]ObservationPlan, 0, len(records))
	for _, id := range records {
		plan, refusal := o.Prepare(m, ref, id, at, false)
		if refusal != nil {
			return nil, refusal
		}
		if !IsInternalTelemetryAddress(plan.Connection.Address) {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Observation stream requires built-in telemetry storage")
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

type streamRecordTracker struct {
	record    string
	device    string
	hasSample bool
	lastAt    time.Time
	inGap     bool
	maxGap    time.Duration
}

func (o Observations) ServeStream(
	w http.ResponseWriter,
	r *http.Request,
	closing <-chan struct{},
	nowFn func() time.Time,
	prepare func(platform.AssetRef, []string, time.Time) ([]ObservationPlan, *platform.Error),
	onRefusal func(http.ResponseWriter, *platform.Error),
) {
	q := r.URL.Query()
	ref := platform.AssetRef{
		App:  strings.TrimSpace(q.Get("app")),
		Kind: platform.AssetObservation,
		Name: strings.TrimSpace(q.Get("name")),
	}
	records, ok := parseObservationStreamRecords(q.Get("records"))
	if !ok || ref.Check() != nil {
		onRefusal(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose a declared observation source and 1 to 64 record identifiers"))
		return
	}
	now := nowFn().UTC()
	plans, refusal := prepare(ref, records, now)
	if refusal != nil {
		onRefusal(w, refusal)
		return
	}
	owner := o.host.DataOwner()
	if owner == nil || owner.Telemetry() == nil {
		onRefusal(w, ObservationUnavailable(fmt.Errorf("observation telemetry store is unavailable")))
		return
	}
	flusher, canFlush := w.(http.Flusher)
	if !canFlush {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	telemetry := owner.Telemetry()
	def := plans[0].Info.Definition
	sampleCh, unsubscribe := telemetry.Subscribe([]string{def.Signal})
	defer unsubscribe()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)

	writeFrame := func(event string, frame ObservationStreamFrame) {
		raw, err := json.Marshal(frame)
		if err != nil {
			return
		}
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
		flusher.Flush()
	}

	now = nowFn().UTC()
	windowSince := now.Add(-time.Duration(def.WindowSeconds) * time.Second)
	windowUntil := now.Add(time.Second)
	trackers := make(map[string]*streamRecordTracker, len(records))

	for i, recordID := range records {
		plan := plans[i]
		maxGap := plan.maxGapDuration()
		tr := &streamRecordTracker{record: recordID, maxGap: maxGap}
		trackers[recordID] = tr

		segs := plan.resolveSegments(windowSince, windowUntil)
		if len(segs) == 0 {
			tr.inGap = true
			writeFrame("snapshot", ObservationStreamFrame{
				Kind:   "snapshot",
				Ref:    ref,
				Object: def.Object,
				Record: recordID,
				Status: "unbound",
				Reason: "unbound",
				At:     now,
			})
			continue
		}
		var latest *platform.ObservationSample
		activeDevice := segs[len(segs)-1].Device
		for _, seg := range segs {
			cand := telemetry.LatestBefore(seg.Device, def.Signal, seg.Since, seg.Until, nil)
			if cand != nil && (latest == nil || !cand.At.Before(latest.At)) {
				latest = cand
			}
		}
		if latest == nil {
			tr.device = activeDevice
			tr.inGap = true
			writeFrame("snapshot", ObservationStreamFrame{
				Kind:   "snapshot",
				Ref:    ref,
				Object: def.Object,
				Record: recordID,
				Device: activeDevice,
				Status: "gap",
				Reason: "gap",
				At:     now,
			})
			continue
		}
		tr.device = latest.Device
		tr.hasSample = true
		tr.lastAt = latest.At
		if maxGap > 0 && now.Sub(latest.At) > maxGap {
			tr.inGap = true
			writeFrame("snapshot", ObservationStreamFrame{
				Kind:   "snapshot",
				Ref:    ref,
				Object: def.Object,
				Record: recordID,
				Device: latest.Device,
				Status: "gap",
				Reason: "gap",
				At:     now,
				Sample: latest,
			})
			continue
		}
		status, containment, reason := classifyStreamSample(def, *latest)
		writeFrame("snapshot", ObservationStreamFrame{
			Kind:        "snapshot",
			Ref:         ref,
			Object:      def.Object,
			Record:      recordID,
			Device:      latest.Device,
			Status:      status,
			Containment: containment,
			Reason:      reason,
			At:          latest.At,
			Sample:      latest,
		})
	}

	gapTicker := time.NewTicker(100 * time.Millisecond)
	defer gapTicker.Stop()
	keepAliveTicker := time.NewTicker(25 * time.Second)
	defer keepAliveTicker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-closing:
			return
		case sample, open := <-sampleCh:
			if !open {
				return
			}
			curNow := nowFn().UTC()
			freshPlans, refreshErr := prepare(ref, records, curNow)
			if refreshErr != nil {
				return
			}
			plans = freshPlans
			def = plans[0].Info.Definition
			for i, recordID := range records {
				plan := plans[i]
				if !plan.matchesDeviceAt(sample.Device, sample.At) {
					continue
				}
				tr := trackers[recordID]
				tr.maxGap = plan.maxGapDuration()
				if !tr.hasSample || !sample.At.Before(tr.lastAt) {
					tr.hasSample = true
					tr.lastAt = sample.At
					tr.device = sample.Device
					tr.inGap = false
				}
				cp := sample
				status, containment, reason := classifyStreamSample(def, cp)
				if tr.maxGap > 0 && curNow.Sub(tr.lastAt) > tr.maxGap {
					tr.inGap = true
					status, containment, reason = "gap", "", "gap"
				}
				writeFrame("sample", ObservationStreamFrame{
					Kind:        "sample",
					Ref:         ref,
					Object:      def.Object,
					Record:      recordID,
					Device:      cp.Device,
					Status:      status,
					Containment: containment,
					Reason:      reason,
					At:          cp.At,
					Sample:      &cp,
				})
			}
		case <-gapTicker.C:
			curNow := nowFn().UTC()
			for _, recordID := range records {
				tr := trackers[recordID]
				if tr.hasSample && !tr.inGap && tr.maxGap > 0 && curNow.Sub(tr.lastAt) > tr.maxGap {
					tr.inGap = true
					writeFrame("gap", ObservationStreamFrame{
						Kind:   "gap",
						Ref:    ref,
						Object: def.Object,
						Record: recordID,
						Device: tr.device,
						Status: "gap",
						Reason: "gap",
						At:     curNow,
					})
				}
			}
		case <-keepAliveTicker.C:
			_, _ = fmt.Fprint(w, ": keep-alive\n\n")
			flusher.Flush()
		}
	}
}

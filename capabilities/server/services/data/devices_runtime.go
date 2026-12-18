package data

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

type DeviceLiveSample struct {
	DeviceID     string    `json:"deviceId"`
	Value        string    `json:"value"`
	Unit         string    `json:"unit,omitempty"`
	Dimension    string    `json:"dimension,omitempty"`
	Stable       bool      `json:"stable"`
	Event        string    `json:"event,omitempty"`
	Seq          int64     `json:"seq"`
	PlacementSeq int64     `json:"placementSeq"`
	Proof        string    `json:"proof,omitempty"`
	At           time.Time `json:"at"`
}

type deviceLiveSlot struct {
	sample           DeviceLiveSample
	wasZeroOrUnstab  bool
	lastHeartbeatAt  time.Time
	activeThresholds map[string]bool
}

type DeviceLiveHub struct {
	mu      sync.RWMutex
	latest  map[string]*deviceLiveSlot
	subs    map[int]chan DeviceLiveSample
	nextSub int
}

func newDeviceLiveHub() *DeviceLiveHub {
	return &DeviceLiveHub{
		latest: map[string]*deviceLiveSlot{},
		subs:   map[int]chan DeviceLiveSample{},
	}
}

func deviceSlotKey(tenant, deviceID string) string {
	return tenant + "|" + deviceID
}

func isZeroNumeric(raw string) bool {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "0"
	}
	return math.Abs(v) < 1e-9
}

func (h *DeviceLiveHub) Publish(
	tenant string,
	dev Device,
	value string,
	unit string,
	stable bool,
	event string,
	proof string,
	now time.Time,
) (sample DeviceLiveSample, shouldHeartbeat bool, crossed map[string]bool) {
	if h == nil {
		return DeviceLiveSample{}, false, nil
	}
	if strings.TrimSpace(unit) == "" {
		unit = dev.Unit
	}
	key := deviceSlotKey(tenant, dev.ID)
	h.mu.Lock()
	slot, exists := h.latest[key]
	if !exists {
		slot = &deviceLiveSlot{
			wasZeroOrUnstab:  true,
			activeThresholds: map[string]bool{},
		}
		h.latest[key] = slot
	}
	seq := slot.sample.Seq + 1
	placement := slot.sample.PlacementSeq
	zeroVal := isZeroNumeric(value)
	if !stable || zeroVal {
		slot.wasZeroOrUnstab = true
	} else if stable && !zeroVal {
		if slot.wasZeroOrUnstab || value != slot.sample.Value || placement == 0 {
			placement++
			slot.wasZeroOrUnstab = false
		}
	}
	sample = DeviceLiveSample{
		DeviceID:     dev.ID,
		Value:        strings.TrimSpace(value),
		Unit:         strings.TrimSpace(unit),
		Dimension:    dev.Dimension,
		Stable:       stable,
		Event:        strings.TrimSpace(event),
		Seq:          seq,
		PlacementSeq: placement,
		Proof:        proof,
		At:           now.UTC(),
	}
	slot.sample = sample
	if slot.lastHeartbeatAt.IsZero() || now.Sub(slot.lastHeartbeatAt) >= 30*time.Second || (event != "" && event != "tick") {
		shouldHeartbeat = true
		slot.lastHeartbeatAt = now
	}
	crossed = mapsCloneBool(slot.activeThresholds)

	subs := make([]chan DeviceLiveSample, 0, len(h.subs))
	for _, ch := range h.subs {
		subs = append(subs, ch)
	}
	h.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- sample:
		default:
		}
	}
	return sample, shouldHeartbeat, crossed
}

func (h *DeviceLiveHub) SetWireThresholdState(tenant, deviceID, wireID string, active bool) {
	if h == nil {
		return
	}
	key := deviceSlotKey(tenant, deviceID)
	h.mu.Lock()
	defer h.mu.Unlock()
	if slot, ok := h.latest[key]; ok {
		if slot.activeThresholds == nil {
			slot.activeThresholds = map[string]bool{}
		}
		slot.activeThresholds[wireID] = active
	}
}

func (h *DeviceLiveHub) Snapshot(tenant string, filterIDs []string) []DeviceLiveSample {
	if h == nil {
		return nil
	}
	prefix := tenant + "|"
	h.mu.RLock()
	defer h.mu.RUnlock()
	var out []DeviceLiveSample
	for k, slot := range h.latest {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		if len(filterIDs) > 0 && !slices.Contains(filterIDs, slot.sample.DeviceID) {
			continue
		}
		out = append(out, slot.sample)
	}
	slices.SortFunc(out, func(a, b DeviceLiveSample) int {
		return strings.Compare(a.DeviceID, b.DeviceID)
	})
	return out
}

func (h *DeviceLiveHub) Subscribe() (<-chan DeviceLiveSample, func()) {
	ch := make(chan DeviceLiveSample, 64)
	if h == nil {
		close(ch)
		return ch, func() {}
	}
	h.mu.Lock()
	id := h.nextSub
	h.nextSub++
	h.subs[id] = ch
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		if existing, ok := h.subs[id]; ok {
			delete(h.subs, id)
			close(existing)
		}
		h.mu.Unlock()
	}
}

func mapsCloneBool(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func evaluateWireCondition(wire DeviceWire, value, event string) (matched bool, edgeOnly bool) {
	op := strings.TrimSpace(wire.Operator)
	if op == "" {
		if strings.TrimSpace(wire.Threshold) != "" {
			op = "gt"
		} else {
			op = "pulse"
		}
	}
	if wantEvent := strings.TrimSpace(wire.SignalEvent); wantEvent != "" && event != "" && !strings.EqualFold(wantEvent, event) {
		return false, false
	}
	if op == "pulse" {
		if wantEvent := strings.TrimSpace(wire.SignalEvent); wantEvent != "" {
			return strings.EqualFold(wantEvent, event) || strings.EqualFold(wantEvent, value), false
		}
		return strings.TrimSpace(event) != "" || strings.TrimSpace(value) != "", false
	}
	if op == "eq" {
		vNum, err1 := strconv.ParseFloat(strings.TrimSpace(value), 64)
		tNum, err2 := strconv.ParseFloat(strings.TrimSpace(wire.Threshold), 64)
		if err1 == nil && err2 == nil {
			return math.Abs(vNum-tNum) < 1e-9, true
		}
		return strings.TrimSpace(value) == strings.TrimSpace(wire.Threshold), true
	}
	vNum, err1 := strconv.ParseFloat(strings.TrimSpace(value), 64)
	tNum, err2 := strconv.ParseFloat(strings.TrimSpace(wire.Threshold), 64)
	if err1 != nil || err2 != nil {
		return false, true
	}
	switch op {
	case "gt":
		return vNum > tNum, true
	case "gte":
		return vNum >= tNum, true
	case "lt":
		return vNum < tNum, true
	case "lte":
		return vNum <= tNum, true
	}
	return false, true
}

type DeviceSignalInput struct {
	Value  string `json:"value"`
	Unit   string `json:"unit,omitempty"`
	Stable *bool  `json:"stable,omitempty"`
	Event  string `json:"event,omitempty"`
	Force  bool   `json:"force,omitempty"`
}

type DeviceSignalAnswer struct {
	Sample         DeviceLiveSample `json:"sample"`
	TriggeredWires []string         `json:"triggeredWires,omitempty"`
	QueuedJobs     int              `json:"queuedJobs"`
	ExecutedSteps  int              `json:"executedSteps"`
}

type DeviceChannelRequest struct {
	Kind    string `json:"kind"`
	Value   string `json:"value,omitempty"`
	Unit    string `json:"unit,omitempty"`
	Stable  *bool  `json:"stable,omitempty"`
	Event   string `json:"event,omitempty"`
	JobID   string `json:"jobId,omitempty"`
	Receipt string `json:"receipt,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

type DeviceChannelJob struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	SourceType string `json:"sourceType,omitempty"`
	SourceID   string `json:"sourceId,omitempty"`
	Content    string `json:"content,omitempty"`
	Copies     int    `json:"copies"`
	Sequence   int64  `json:"sequence"`
}

type DeviceChannelAnswer struct {
	DeviceID       string            `json:"deviceId"`
	Title          string            `json:"title,omitempty"`
	Space          string            `json:"space,omitempty"`
	Organ          string            `json:"organ,omitempty"`
	Dimension      string            `json:"dimension,omitempty"`
	Unit           string            `json:"unit,omitempty"`
	DeliveryMode   string            `json:"deliveryMode,omitempty"`
	State          string            `json:"state,omitempty"`
	HeadJob        *DeviceChannelJob `json:"headJob,omitempty"`
	QueueDepth     int               `json:"queueDepth"`
	Sample         *DeviceLiveSample `json:"sample,omitempty"`
	TriggeredWires []string          `json:"triggeredWires,omitempty"`
}

type DeviceRuntimeHost interface {
	TenantID() string
	ReadDevices(context.Context, platform.Member, time.Time) ([]Device, *platform.Error)
	ReadDevice(context.Context, platform.Member, string, time.Time) (Device, bool)
	ReadDeviceJobs(context.Context, platform.Member, string, time.Time) ([]DeviceJob, *platform.Error)
	ReadDeviceWires(context.Context, platform.Member, time.Time) ([]DeviceWire, *platform.Error)
	SubmitSystem(context.Context, string, string, string, string, any, time.Time) (*pb.ChangeRecord, *platform.Error)
	SignProof(deviceID, value, unit string, seq int64, at time.Time) string
}

type DeviceTenantHost struct {
	ID          string
	Hub         *DeviceLiveHub
	SystemActor platform.Member
	Rows        func(context.Context, platform.Member, string, platform.Query, time.Time) ([]any, *platform.Error)
	SubmitSys   func(authority, schema, targetType, targetID string, payload any, at time.Time) (*pb.ChangeRecord, *platform.Error)
	Sign        func(deviceID, value, unit string, seq int64, at time.Time) string
}

func (h DeviceTenantHost) TenantID() string { return h.ID }

func (h DeviceTenantHost) ReadDevices(ctx context.Context, m platform.Member, at time.Time) ([]Device, *platform.Error) {
	rows, err := h.Rows(ctx, m, DeviceType, platform.Query{Limit: 500, Sort: []string{"id"}}, at)
	if err != nil {
		return nil, err
	}
	out := make([]Device, 0, len(rows))
	for _, raw := range rows {
		var d Device
		if json.Unmarshal(platform.Raw(raw), &d) == nil && !d.Archived {
			out = append(out, d)
		}
	}
	return out, nil
}

func (h DeviceTenantHost) ReadDevice(ctx context.Context, m platform.Member, id string, at time.Time) (Device, bool) {
	rows, err := h.Rows(ctx, m, DeviceType, platform.Query{Domain: platform.Raw([][]string{{"id", "=", id}}), Limit: 1}, at)
	if err != nil || len(rows) == 0 {
		return Device{}, false
	}
	var d Device
	if json.Unmarshal(platform.Raw(rows[0]), &d) != nil || d.ID == "" {
		return Device{}, false
	}
	return d, true
}

func (h DeviceTenantHost) ReadDeviceJobs(ctx context.Context, m platform.Member, deviceID string, at time.Time) ([]DeviceJob, *platform.Error) {
	q := platform.Query{Limit: 500, Sort: []string{"id"}}
	if deviceID != "" {
		q.Domain = platform.Raw([][]string{{"device", "=", deviceID}})
	}
	rows, err := h.Rows(ctx, m, DeviceJobType, q, at)
	if err != nil {
		return nil, err
	}
	out := make([]DeviceJob, 0, len(rows))
	for _, raw := range rows {
		var j DeviceJob
		if json.Unmarshal(platform.Raw(raw), &j) == nil && !j.Archived {
			out = append(out, j)
		}
	}
	return out, nil
}

func (h DeviceTenantHost) ReadDeviceWires(ctx context.Context, m platform.Member, at time.Time) ([]DeviceWire, *platform.Error) {
	rows, err := h.Rows(ctx, m, DeviceWireType, platform.Query{Limit: 500, Sort: []string{"id"}}, at)
	if err != nil {
		return nil, err
	}
	out := make([]DeviceWire, 0, len(rows))
	for _, raw := range rows {
		var w DeviceWire
		if json.Unmarshal(platform.Raw(raw), &w) == nil && !w.Archived {
			out = append(out, w)
		}
	}
	return out, nil
}

func (h DeviceTenantHost) SubmitSystem(_ context.Context, authority, schema, targetType, targetID string, payload any, at time.Time) (*pb.ChangeRecord, *platform.Error) {
	return h.SubmitSys(authority, schema, targetType, targetID, payload, at)
}

func (h DeviceTenantHost) SignProof(deviceID, value, unit string, seq int64, at time.Time) string {
	if h.Sign == nil {
		return ""
	}
	return h.Sign(deviceID, value, unit, seq, at)
}

func SystemDeviceSubmission(tenantID, principalID, authority, schema, targetType, targetID string, payload any) *pb.Submission {
	if authority == "" {
		authority = App
	}
	return &pb.Submission{
		TenantId:       tenantID,
		PrincipalId:    principalID,
		Authority:      authority,
		IdempotencyKey: fmt.Sprintf("devsys:%s:%s:%s", schema, targetID, rand.Text()[:10]),
		Target:         &pb.EntityRef{Type: targetType, Id: targetID},
		Schema:         &pb.SchemaRef{Name: schema, Version: 1},
		Payload:        platform.Raw(payload),
	}
}

func ObserveDeviceSystemWires(rt DeviceTenantHost, s *pb.Submission, now time.Time) {
	schema := s.GetSchema().GetName()
	targetType := s.GetTarget().GetType()
	targetID := s.GetTarget().GetId()
	if targetType == "" || strings.HasPrefix(targetType, "build.device") || strings.HasPrefix(targetType, "platform.") {
		return
	}
	wires, err := rt.ReadDeviceWires(context.Background(), rt.SystemActor, now)
	if err != nil || len(wires) == 0 {
		return
	}
	actionSuffix := ""
	if idx := strings.LastIndexByte(schema, '.'); idx >= 0 {
		actionSuffix = schema[idx+1:]
	}
	for _, wire := range wires {
		if wire.Archived || !wire.Enabled || wire.Direction != "system_to_device" || len(wire.TargetDevices) == 0 {
			continue
		}
		if strings.TrimSpace(wire.TriggerObject) != "" && wire.TriggerObject != targetType {
			continue
		}
		if wantAct := strings.TrimSpace(wire.TriggerField); wantAct != "" && wantAct != "*" && wantAct != actionSuffix && wantAct != schema {
			continue
		}
		jobTitle := fmt.Sprintf("%s · %s/%s", wire.Title, targetType, targetID)
		_, _ = rt.SubmitSystem(context.Background(), App, SchemaDevicePrint, DeviceType, wire.TargetDevices[0], map[string]any{
			"devices":    wire.TargetDevices,
			"kind":       "document",
			"title":      jobTitle,
			"sourceType": targetType,
			"sourceId":   targetID,
			"content":    string(s.GetPayload()),
			"copies":     1,
		}, now)
		_, _ = rt.SubmitSystem(context.Background(), App, SchemaDeviceWireFired, DeviceWireType, wire.ID, map[string]any{}, now)
	}
}

func PairWorkspaceDevice(
	r *http.Request,
	m platform.Member,
	rt DeviceTenantHost,
	start func(tenant, deviceID string, gen int, by string, now time.Time) (string, *platform.Error),
	now time.Time,
) (map[string]string, *platform.Error) {
	if m.Scopes != nil || m.IsAI() {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "A workspace member pairs physical devices")
	}
	dev, ok := rt.ReadDevice(r.Context(), m, r.PathValue("id"), now)
	if !ok || dev.Archived {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	code, err := start(rt.ID, dev.ID, max(1, dev.TokenGeneration), m.ID, now)
	if err != nil {
		return nil, err
	}
	_, _ = rt.SubmitSystem(r.Context(), App, SchemaDeviceMarkPaired, DeviceType, dev.ID, map[string]any{"pairedBy": m.ID}, now)
	return map[string]string{"code": code, "deviceId": dev.ID}, nil
}

func SignalWorkspaceDevice(r *http.Request, m platform.Member, rt DeviceTenantHost, now time.Time) (DeviceSignalAnswer, *platform.Error) {
	var in DeviceSignalInput
	if err := DecodeObservationRequest(r.Body, &in); err != nil {
		return DeviceSignalAnswer{}, err
	}
	dev, ok := rt.ReadDevice(r.Context(), m, r.PathValue("id"), now)
	if !ok || dev.Archived {
		return DeviceSignalAnswer{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	return IngestDeviceSignal(r.Context(), rt.Hub, rt, rt.SystemActor, dev, in, now)
}

func ParseDeviceFilterIDs(r *http.Request) []string {
	raw := strings.TrimSpace(r.URL.Query().Get("ids"))
	if raw == "" {
		return nil
	}
	var ids []string
	for _, p := range strings.Split(raw, ",") {
		if clean := strings.TrimSpace(p); clean != "" {
			ids = append(ids, clean)
		}
	}
	return ids
}

func IngestDeviceSignal(
	ctx context.Context,
	hub *DeviceLiveHub,
	rt DeviceRuntimeHost,
	actor platform.Member,
	dev Device,
	in DeviceSignalInput,
	now time.Time,
) (DeviceSignalAnswer, *platform.Error) {
	stable := true
	if in.Stable != nil {
		stable = *in.Stable
	}
	unit := strings.TrimSpace(in.Unit)
	if unit == "" {
		unit = dev.Unit
	}
	var proof string
	if stable && strings.TrimSpace(in.Value) != "" {
		proof = rt.SignProof(dev.ID, strings.TrimSpace(in.Value), unit, 0, now)
	}
	sample, heartbeat, priorStates := hub.Publish(rt.TenantID(), dev, in.Value, unit, stable, in.Event, proof, now)
	out := DeviceSignalAnswer{Sample: sample}

	if heartbeat || in.Force {
		summary := sample.Value
		if sample.Unit != "" && summary != "" {
			summary = summary + " " + sample.Unit
		}
		if sample.Event != "" {
			if summary != "" {
				summary = sample.Event + " · " + summary
			} else {
				summary = sample.Event
			}
		}
		_, _ = rt.SubmitSystem(ctx, App, SchemaDeviceHeartbeat, DeviceType, dev.ID, map[string]any{
			"lastValue": summary,
			"online":    true,
		}, now)
	}

	wires, err := rt.ReadDeviceWires(ctx, actor, now)
	if err != nil {
		return out, nil
	}
	for _, wire := range wires {
		if wire.Archived || !wire.Enabled || wire.Direction != "signal_to_system" || wire.SourceDevice != dev.ID {
			continue
		}
		matched, edgeOnly := evaluateWireCondition(wire, sample.Value, sample.Event)
		wasActive := priorStates[wire.ID]
		hub.SetWireThresholdState(rt.TenantID(), dev.ID, wire.ID, matched)
		if !matched || (edgeOnly && wasActive && !in.Force) {
			continue
		}
		out.TriggeredWires = append(out.TriggeredWires, wire.ID)
		_, _ = rt.SubmitSystem(ctx, App, SchemaDeviceWireFired, DeviceWireType, wire.ID, map[string]any{}, now)

		signalSummary := fmt.Sprintf("[%s] %s", dev.Title, wire.Title)
		if sample.Value != "" {
			signalSummary += fmt.Sprintf(" (%s %s)", sample.Value, sample.Unit)
		} else if sample.Event != "" {
			signalSummary += fmt.Sprintf(" (%s)", sample.Event)
		}

		if len(wire.TargetDevices) > 0 {
			_, qErr := rt.SubmitSystem(ctx, App, SchemaDevicePrint, DeviceType, wire.TargetDevices[0], map[string]any{
				"devices":    wire.TargetDevices,
				"kind":       "alert",
				"title":      signalSummary,
				"sourceType": DeviceWireType,
				"sourceId":   wire.ID,
				"content":    signalSummary,
				"copies":     1,
			}, now)
			if qErr == nil {
				out.QueuedJobs += len(wire.TargetDevices)
			}
		}

		for _, act := range wire.TargetActions {
			switch act.Kind {
			case "print", "actuator":
				targetDev := strings.TrimSpace(act.DeviceID)
				if targetDev == "" && len(wire.TargetDevices) > 0 {
					targetDev = wire.TargetDevices[0]
				}
				if targetDev == "" {
					continue
				}
				kind := strings.TrimSpace(act.Format)
				if kind == "" {
					kind = "alert"
					if act.Kind == "actuator" {
						kind = "command"
					}
				}
				title := strings.TrimSpace(act.Title)
				if title == "" {
					title = signalSummary
				}
				if _, aErr := rt.SubmitSystem(ctx, App, SchemaDevicePrint, DeviceType, targetDev, map[string]any{
					"devices":    []string{targetDev},
					"kind":       kind,
					"title":      title,
					"sourceType": DeviceWireType,
					"sourceId":   wire.ID,
					"content":    signalSummary,
					"copies":     1,
				}, now); aErr == nil {
					out.QueuedJobs++
					out.ExecutedSteps++
				}
			case "action":
				if strings.TrimSpace(act.Schema) == "" || strings.TrimSpace(act.TargetType) == "" {
					continue
				}
				targetID := strings.TrimSpace(act.TargetID)
				if targetID == "" {
					targetID = fmt.Sprintf("SIG-%s-%d", wire.ID, sample.Seq)
				}
				repl := strings.NewReplacer(
					"{{value}}", sample.Value,
					"{{unit}}", sample.Unit,
					"{{event}}", sample.Event,
					"{{deviceId}}", dev.ID,
					"{{deviceTitle}}", dev.Title,
					"{{space}}", dev.Space,
				)
				payload := map[string]any{}
				for k, v := range act.Payload {
					if s, ok := v.(string); ok {
						payload[k] = repl.Replace(s)
					} else {
						payload[k] = v
					}
				}
				if _, aErr := rt.SubmitSystem(ctx, "", act.Schema, act.TargetType, targetID, payload, now); aErr == nil {
					out.ExecutedSteps++
				}
			}
		}
	}
	return out, nil
}

func HandleDeviceChannel(
	ctx context.Context,
	hub *DeviceLiveHub,
	rt DeviceRuntimeHost,
	systemActor platform.Member,
	deviceID string,
	generation int,
	req DeviceChannelRequest,
	now time.Time,
) (DeviceChannelAnswer, *platform.Error) {
	denied := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	dev, ok := rt.ReadDevice(ctx, systemActor, deviceID, now)
	if !ok || dev.Archived || max(1, dev.TokenGeneration) != generation {
		return DeviceChannelAnswer{}, denied
	}
	ans := DeviceChannelAnswer{
		DeviceID:     dev.ID,
		Title:        dev.Title,
		Space:        dev.Space,
		Organ:        dev.Organ,
		Dimension:    dev.Dimension,
		Unit:         dev.Unit,
		DeliveryMode: dev.DeliveryMode,
		State:        dev.State,
	}
	switch req.Kind {
	case "poll", "":
		jobs, err := rt.ReadDeviceJobs(ctx, systemActor, dev.ID, now)
		if err != nil {
			return ans, err
		}
		var active []DeviceJob
		for _, j := range jobs {
			if !j.Archived && j.Device == dev.ID && (j.State == "queued" || j.State == "running" || j.State == "blocked") {
				active = append(active, j)
			}
		}
		slices.SortFunc(active, func(a, b DeviceJob) int {
			if a.Sequence < b.Sequence {
				return -1
			}
			if a.Sequence > b.Sequence {
				return 1
			}
			return strings.Compare(a.ID, b.ID)
		})
		ans.QueueDepth = len(active)
		if dev.State != "maintenance" && len(active) > 0 && active[0].State != "blocked" {
			head := active[0]
			ans.HeadJob = &DeviceChannelJob{
				ID:         head.ID,
				Kind:       head.Kind,
				Title:      head.Title,
				SourceType: head.SourceType,
				SourceID:   head.SourceID,
				Content:    head.Content,
				Copies:     max(1, head.Copies),
				Sequence:   head.Sequence,
			}
		}
		return ans, nil
	case "sample", "signal":
		sigAns, err := IngestDeviceSignal(ctx, hub, rt, systemActor, dev, DeviceSignalInput{
			Value:  req.Value,
			Unit:   req.Unit,
			Stable: req.Stable,
			Event:  req.Event,
		}, now)
		if err != nil {
			return ans, err
		}
		ans.Sample = &sigAns.Sample
		ans.TriggeredWires = sigAns.TriggeredWires
		return ans, nil
	case "complete", "ack":
		if strings.TrimSpace(req.JobID) == "" {
			return ans, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		_, err := rt.SubmitSystem(ctx, App, SchemaDeviceJobComplete, DeviceJobType, strings.TrimSpace(req.JobID), map[string]any{
			"receipt": req.Receipt,
			"reason":  req.Reason,
		}, now)
		return ans, err
	case "block":
		if strings.TrimSpace(req.JobID) == "" {
			return ans, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		reason := strings.TrimSpace(req.Reason)
		if reason == "" {
			reason = "Device paused"
		}
		_, err := rt.SubmitSystem(ctx, App, SchemaDeviceJobBlock, DeviceJobType, strings.TrimSpace(req.JobID), map[string]any{
			"reason": reason,
		}, now)
		return ans, err
	}
	return ans, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
}

func ServeDeviceChannelHTTP(
	w http.ResponseWriter,
	r *http.Request,
	tenantHeader, token string,
	lookup func(tenantID string) (DeviceTenantHost, bool),
	verify func(tenantID, bearerToken string) (string, int, bool),
	replyErr func(http.ResponseWriter, *platform.Error),
	now time.Time,
) {
	tenantID := strings.TrimSpace(r.Header.Get(tenantHeader))
	rt, exists := lookup(tenantID)
	if !exists {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	deviceID, gen, valid := verify(rt.ID, token)
	if !valid {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var req DeviceChannelRequest
	if err := DecodeObservationRequest(r.Body, &req); err != nil {
		replyErr(w, err)
		return
	}
	ans, refusal := HandleDeviceChannel(r.Context(), rt.Hub, rt, rt.SystemActor, deviceID, gen, req, now)
	if refusal != nil {
		replyErr(w, refusal)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(ans)
}

func ServeDeviceLiveStream(
	w http.ResponseWriter,
	r *http.Request,
	hub *DeviceLiveHub,
	tenant string,
	filterIDs []string,
) {
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	writeFrame := func(kind string, payload any) bool {
		raw, err := json.Marshal(map[string]any{"kind": kind, "data": payload})
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", raw); err != nil {
			return false
		}
		_ = rc.Flush()
		return true
	}

	if !writeFrame("snapshot", hub.Snapshot(tenant, filterIDs)) {
		return
	}

	ch, unsub := hub.Subscribe()
	defer unsub()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			_ = rc.Flush()
		case sample, open := <-ch:
			if !open {
				return
			}
			if len(filterIDs) > 0 && !slices.Contains(filterIDs, sample.DeviceID) {
				continue
			}
			if !writeFrame("sample", sample) {
				return
			}
		}
	}
}

func DeviceChannelHandler(
	tenantHeader string,
	tokenOf func(*http.Request) string,
	lookup func(tenantID string) (DeviceTenantHost, bool),
	verify func(tenantID, bearerToken string) (string, int, bool),
	replyErr func(http.ResponseWriter, *platform.Error),
	now func() time.Time,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ServeDeviceChannelHTTP(w, r, tenantHeader, tokenOf(r), lookup, verify, replyErr, now())
	}
}

func ReadDirectProtocolBody(r *http.Request) ([]byte, string, *platform.Error) {
	var raw json.RawMessage
	if json.NewDecoder(r.Body).Decode(&raw) != nil || !json.Valid(raw) || r.Header.Get("Idempotency-Key") == "" {
		return nil, "", &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	return raw, r.Header.Get("Idempotency-Key"), nil
}

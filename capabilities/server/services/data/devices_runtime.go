package data

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	ruleprotocol "platformserver/kernel/protocol"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

type DeviceSignalInput struct {
	Value   string `json:"value"`
	Unit    string `json:"unit,omitempty"`
	Stable  *bool  `json:"stable,omitempty"`
	Event   string `json:"event,omitempty"`
	Subject string `json:"subject,omitempty"`
}

type DeviceSignalAnswer struct {
	DeviceID            string `json:"deviceId"`
	Value               string `json:"value"`
	Unit                string `json:"unit,omitempty"`
	Event               string `json:"event,omitempty"`
	Stable              bool   `json:"stable"`
	SampleSeq           int64  `json:"sampleSeq"`
	ObservationRevision string `json:"observationRevision,omitempty"`
	Proof               string `json:"proof,omitempty"`
	ChangeID            string `json:"changeId,omitempty"`
}

type DeviceChannelRequest struct {
	Kind       string `json:"kind"`
	Value      string `json:"value,omitempty"`
	Unit       string `json:"unit,omitempty"`
	Stable     *bool  `json:"stable,omitempty"`
	Event      string `json:"event,omitempty"`
	Subject    string `json:"subject,omitempty"`
	DispatchID string `json:"dispatchId,omitempty"`
	Receipt    string `json:"receipt,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

type DeviceChannelDispatch struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Subject  string `json:"subject,omitempty"`
	Content  string `json:"content,omitempty"`
	Copies   int    `json:"copies"`
	Sequence int64  `json:"sequence"`
}

type DeviceChannelAnswer struct {
	DeviceID     string                 `json:"deviceId"`
	Code         string                 `json:"code,omitempty"`
	Title        string                 `json:"title,omitempty"`
	Category     string                 `json:"category,omitempty"`
	Area         string                 `json:"area,omitempty"`
	Dimension    string                 `json:"dimension,omitempty"`
	Unit         string                 `json:"unit,omitempty"`
	State        string                 `json:"state,omitempty"`
	HeadDispatch *DeviceChannelDispatch `json:"headDispatch,omitempty"`
	QueueDepth   int                    `json:"queueDepth"`
	Signal       *DeviceSignalAnswer    `json:"signal,omitempty"`
}

type DeviceTenantHost struct {
	ID          string
	Owner       *Owner
	SystemActor platform.Member
	Rows        func(context.Context, platform.Member, string, platform.Query, time.Time) ([]any, *platform.Error)
	SubmitSys   func(authority, schema, targetType, targetID string, payload any, at time.Time) (*pb.ChangeRecord, *platform.Error)
	Sign        func(deviceID, value, unit string, seq int64, at time.Time) string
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

func (h DeviceTenantHost) ReadDeviceDispatches(ctx context.Context, deviceID string, at time.Time) ([]platform.DispatchRun, *platform.Error) {
	q := platform.Query{Limit: 500, Sort: []string{"id"}}
	if deviceID != "" {
		q.Domain = platform.Raw([][]string{{"device", "=", deviceID}})
	}
	rows, err := h.Rows(ctx, h.SystemActor, ruleprotocol.DispatchType, q, at)
	if err != nil {
		return nil, err
	}
	out := make([]platform.DispatchRun, 0, len(rows))
	for _, raw := range rows {
		var run platform.DispatchRun
		if json.Unmarshal(platform.Raw(raw), &run) == nil && !run.Archived {
			out = append(out, run)
		}
	}
	return out, nil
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
	_, _ = rt.SubmitSys(App, SchemaDeviceMarkPaired, DeviceType, dev.ID, map[string]any{"pairedBy": m.ID}, now)
	return map[string]string{"code": code, "deviceId": dev.ID}, nil
}

func IngestWorkspaceDevice(r *http.Request, m platform.Member, rt DeviceTenantHost, now time.Time) (DeviceSignalAnswer, *platform.Error) {
	var in DeviceSignalInput
	if err := DecodeObservationRequest(r.Body, &in); err != nil {
		return DeviceSignalAnswer{}, err
	}
	dev, ok := rt.ReadDevice(r.Context(), m, r.PathValue("id"), now)
	if !ok || dev.Archived {
		return DeviceSignalAnswer{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	return IngestDeviceSignal(r.Context(), rt, dev, in, now)
}

func IngestDeviceSignal(
	ctx context.Context,
	rt DeviceTenantHost,
	dev Device,
	in DeviceSignalInput,
	now time.Time,
) (DeviceSignalAnswer, *platform.Error) {
	stable := true
	if in.Stable != nil {
		stable = *in.Stable
	}
	val := strings.TrimSpace(in.Value)
	unit := strings.TrimSpace(in.Unit)
	if unit == "" {
		unit = dev.Unit
	}
	ev := strings.TrimSpace(in.Event)

	var obsRev string
	if dev.Observation != "" && rt.Owner != nil && rt.Owner.Telemetry() != nil && rt.Owner.host != nil && val != "" {
		if obs, found := platform.Get[Observation](rt.Owner.host.Automation(platform.Caller{}, App), dev.Observation); found && !obs.Archived {
			if def, dErr := rt.Owner.ExecutionObservation(obs); dErr == nil {
				quality, reason := "good", "stable"
				if !stable {
					quality, reason = "uncertain", "collecting"
				}
				subjectKey := strings.TrimSpace(in.Subject)
				if subjectKey == "" {
					subjectKey = dev.Name
				}
				if _, rev, appErr := rt.Owner.Telemetry().Append(def.Connection.Name, def, []ObservationSampleInput{{
					Device:  subjectKey,
					Value:   val,
					Quality: quality,
					Reason:  reason,
					At:      now.UTC(),
				}}, now); appErr == nil {
					obsRev = rev
				}
			}
		}
	}

	receipt, err := rt.SubmitSys(App, SchemaDeviceReport, DeviceType, dev.ID, map[string]any{
		"value":  val,
		"unit":   unit,
		"event":  ev,
		"stable": stable,
		"online": true,
	}, now)
	if err != nil {
		return DeviceSignalAnswer{}, err
	}

	updated, ok := rt.ReadDevice(ctx, rt.SystemActor, dev.ID, now)
	if !ok {
		updated = dev
	}
	var proof string
	if stable && val != "" && rt.Sign != nil {
		proof = rt.Sign(dev.ID, val, unit, updated.SampleSeq, now)
	}
	return DeviceSignalAnswer{
		DeviceID:            dev.ID,
		Value:               val,
		Unit:                unit,
		Event:               ev,
		Stable:              stable,
		SampleSeq:           updated.SampleSeq,
		ObservationRevision: obsRev,
		Proof:               proof,
		ChangeID:            receipt.GetChangeId(),
	}, nil
}

func HandleDeviceChannel(
	ctx context.Context,
	rt DeviceTenantHost,
	deviceID string,
	generation int,
	req DeviceChannelRequest,
	now time.Time,
) (DeviceChannelAnswer, *platform.Error) {
	denied := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	dev, ok := rt.ReadDevice(ctx, rt.SystemActor, deviceID, now)
	if !ok || dev.Archived || max(1, dev.TokenGeneration) != generation {
		return DeviceChannelAnswer{}, denied
	}
	ans := DeviceChannelAnswer{
		DeviceID:  dev.ID,
		Code:      dev.Name,
		Title:     dev.Title,
		Category:  dev.Category,
		Area:      dev.Area,
		Dimension: dev.Dimension,
		Unit:      dev.Unit,
		State:     dev.State,
	}
	switch req.Kind {
	case "poll", "":
		runs, err := rt.ReadDeviceDispatches(ctx, dev.ID, now)
		if err != nil {
			return ans, err
		}
		var active []platform.DispatchRun
		for _, run := range runs {
			if !run.Archived && run.Device == dev.ID && slices.Contains([]string{"pending", "accepted", "running", "stuck"}, run.State) {
				active = append(active, run)
			}
		}
		slices.SortFunc(active, func(a, b platform.DispatchRun) int {
			if a.Sequence < b.Sequence {
				return -1
			}
			if a.Sequence > b.Sequence {
				return 1
			}
			return strings.Compare(a.ID, b.ID)
		})
		ans.QueueDepth = len(active)
		if dev.State != "maintenance" && len(active) > 0 && active[0].State != "stuck" {
			head := active[0]
			var payload struct {
				Content string `json:"content"`
				Copies  int    `json:"copies"`
				Kind    string `json:"kind"`
			}
			_ = json.Unmarshal(head.Input, &payload)
			kind := head.Kind
			if kind == "" {
				kind = payload.Kind
			}
			copies := head.Copies
			if copies <= 0 {
				copies = max(1, payload.Copies)
			}
			title := head.Title
			if title == "" {
				title = head.Subject
			}
			ans.HeadDispatch = &DeviceChannelDispatch{
				ID:       head.ID,
				Kind:     kind,
				Title:    title,
				Subject:  head.Subject,
				Content:  payload.Content,
				Copies:   copies,
				Sequence: head.Sequence,
			}
		}
		return ans, nil
	case "sample", "signal":
		sigAns, err := IngestDeviceSignal(ctx, rt, dev, DeviceSignalInput{
			Value:   req.Value,
			Unit:    req.Unit,
			Stable:  req.Stable,
			Event:   req.Event,
			Subject: req.Subject,
		}, now)
		if err != nil {
			return ans, err
		}
		ans.Signal = &sigAns
		return ans, nil
	case "complete", "ack":
		targetID := strings.TrimSpace(req.DispatchID)
		if targetID == "" {
			return ans, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		_, err := rt.SubmitSys(App, SchemaDispatchComplete, ruleprotocol.DispatchType, targetID, map[string]any{
			"receipt": req.Receipt,
			"reason":  req.Reason,
		}, now)
		return ans, err
	case "hold", "block":
		targetID := strings.TrimSpace(req.DispatchID)
		if targetID == "" {
			return ans, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		reason := strings.TrimSpace(req.Reason)
		if reason == "" {
			reason = "Equipment queue paused"
		}
		_, err := rt.SubmitSys(App, SchemaDispatchHold, ruleprotocol.DispatchType, targetID, map[string]any{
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
	ans, refusal := HandleDeviceChannel(r.Context(), rt, deviceID, gen, req, now)
	if refusal != nil {
		replyErr(w, refusal)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(ans)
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

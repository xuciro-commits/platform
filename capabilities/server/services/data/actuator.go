package data

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

type endpoint struct {
	Device, Station, OperatorID, Capability, State string
}

func assignedEndpoint(ctx context.Context, h FieldHost, m platform.Member, id string, now time.Time) (endpoint, *platform.Error) {
	var e endpoint
	rows, err := h.FieldRows(ctx, m, "field.endpoint", platform.Query{Domain: platform.Raw([][]string{{"id", "=", id}}), Limit: 1}, now)
	if err != nil {
		return e, err
	}
	if len(rows) != 1 || json.Unmarshal(platform.Raw(rows[0]), &e) != nil || !m.Holds("field", "actuator") || e.OperatorID != m.ID || e.Station == "" || e.Device == "" || e.Capability == "" {
		return e, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	return e, nil
}

// A request is inert until a fresh local trigger. Neither polling nor a
// retry of an earlier trigger can return an existing execution permit.
func actuatorChannel(r *http.Request, h FieldHost, m platform.Member, id string, q FieldRequest, now time.Time) (FieldAnswer, *platform.Error) {
	var out FieldAnswer
	e, err := assignedEndpoint(r.Context(), h, m, id, now)
	if err != nil {
		return out, err
	}
	if q.Kind == "poll" {
		return FieldAnswer{Binding: id, Station: e.Station, Source: e.Device, Capability: e.Capability, From: now.UnixMicro()}, nil
	}
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	if q.Scan == "" || len(q.Scan) > 256 {
		return out, invalid
	}
	domain := [][]string{{"station", "=", e.Station}, {"capability", "=", e.Capability}, {"work", "=", q.Scan}}
	if q.Kind == "scan" {
		if q.Serial != q.Scan {
			return out, invalid
		}
		domain[2] = []string{"serial", "=", q.Serial}
	}
	rows, err := h.FieldRows(r.Context(), m, "field.execution", platform.Query{Domain: platform.Raw(domain), Limit: 1}, now)
	if err != nil {
		return out, err
	}
	var job struct{ ID, State, Endpoint, Serial, Work string }
	if len(rows) != 1 || json.Unmarshal(platform.Raw(rows[0]), &job) != nil || job.ID == "" || q.Kind != "scan" && job.Work != q.Scan {
		return out, platform.Refuse(pb.ErrorCode_ERROR_CODE_NOT_FOUND, "No matching operation at this station")
	}
	payload := map[string]string{"endpoint": id}
	action := q.Kind
	switch action {
	case "take":
		if job.State != "requested" {
			return out, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Operation already consumed. Check its physical result.")
		}
		if q.Captured <= 0 || q.Captured > now.UnixMicro() || now.UnixMicro()-q.Captured >= 5000000 {
			q.Reason = "expired"
		}
		if e.State != "ready" {
			q.Reason = "locked"
		}
		if q.Reason == "" {
			holds, refusal := h.FieldRows(r.Context(), m, "field.execution", platform.Query{Domain: platform.Raw([][]string{{"held", "=", id}}), Limit: 1}, now)
			if refusal != nil {
				return out, refusal
			}
			if len(holds) > 0 {
				q.Reason = "busy"
			}
		}
		if q.Reason != "" {
			action = "rejectjob"
			payload["reason"] = q.Reason
			out.Reason = q.Reason
		} else {
			out.Serial = "XR-" + rand.Text()[:20]
			out.Expires = q.Captured + 5000000
			out.Capability = e.Capability
			out.Source = e.Device
			payload["serial"] = out.Serial
		}
	case "result", "scan":
		if q.Serial == "" || job.Serial != q.Serial || job.Endpoint != id {
			return out, invalid
		}
		payload["serial"] = q.Serial
		if action == "result" {
			payload["reason"] = q.Reason
			payload["outcome"] = q.Value
		}
	default:
		return out, invalid
	}
	// The invocation key is deliberately fresh. Only a new state transition
	// may grant a permit, never a replayed success response.
	m.PairedDevice = true
	_, receipt, refusal := h.Invoke(m, "field.execute/1", action, job.ID, platform.Raw(payload), "execute-"+rand.Text(), now)
	if refusal != nil {
		if action == "take" {
			// A competing station may have taken the physical device since the
			// initial read. Only an untouched request may be voided here.
			_, _, reject := h.Invoke(m, "field.execute/1", "rejectjob", job.ID, platform.Raw(map[string]string{"endpoint": id, "reason": "refused"}), "reject-"+rand.Text(), now)
			if reject != nil {
				return FieldAnswer{}, refusal
			}
		}
		return FieldAnswer{}, refusal
	}
	out.Change = receipt.GetChangeId()
	return out, nil
}

package data

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

type FieldHost interface {
	FieldRows(context.Context, platform.Member, string, platform.Query, time.Time) ([]any, *platform.Error)
	Invoke(platform.Member, string, string, string, []byte, string, time.Time) (*pb.EntityRef, *pb.ChangeRecord, *platform.Error)
	IngestObservationSamples(context.Context, platform.Member, platform.AssetRef, ObservationIngestRequest, time.Time) (ObservationIngestAnswer, *platform.Error)
}

type FieldRequest struct {
	Kind     string `json:"kind"`
	Job      string `json:"job,omitempty"`
	Scan     string `json:"scan,omitempty"`
	Value    string `json:"value,omitempty"`
	Stable   bool   `json:"stable,omitempty"`
	Started  int64  `json:"started,omitempty"`
	Captured int64  `json:"captured,omitempty"`
	First    int64  `json:"first,omitempty"`
	Last     int64  `json:"last,omitempty"`
}
type FieldJob struct {
	ID   string `json:"id"`
	Scan string `json:"scan"`
}
type FieldAnswer struct {
	Binding string     `json:"binding,omitempty"`
	Station string     `json:"station,omitempty"`
	Source  string     `json:"source,omitempty"`
	From    int64      `json:"from,omitempty"`
	Jobs    []FieldJob `json:"jobs,omitempty"`
	Change  string     `json:"change,omitempty"`
}

type instrument struct {
	Station, Source, OperatorID, State string
	ValidFrom, ValidUntil              time.Time
}

func assigned(ctx context.Context, h FieldHost, m platform.Member, id string, now time.Time) (instrument, *platform.Error) {
	var b instrument
	rows, refusal := h.FieldRows(ctx, m, "field.binding", platform.Query{Domain: platform.Raw([][]string{{"id", "=", id}}), Limit: 1}, now)
	if refusal != nil {
		return b, refusal
	}
	if len(rows) != 1 || json.Unmarshal(platform.Raw(rows[0]), &b) != nil || b.OperatorID != m.ID || b.Station == "" || b.Source == "" || b.ValidFrom.IsZero() || now.Before(b.ValidFrom) {
		return b, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	return b, nil
}

func PairBinding(ctx context.Context, h FieldHost, m platform.Member, id string, now time.Time) *platform.Error {
	b, err := assigned(ctx, h, m, id, now)
	if err != nil {
		return err
	}
	if b.State != "active" || !m.Holds("field", "meter") {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	return nil
}

// The authenticated grant selects the instrument. A device cannot supply
// an application, action, target type, station or observation source.
func FieldChannel(r *http.Request, m platform.Member, h FieldHost, now time.Time) (FieldAnswer, *platform.Error) {
	var out FieldAnswer
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	denied := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	if len(m.Scopes) != 2 || !m.Holds("field", "meter") {
		return out, denied
	}
	id, ok := strings.CutPrefix(m.Scopes[1], "field.binding:")
	if !ok {
		return out, denied
	}
	var q FieldRequest
	if err := DecodeObservationRequest(r.Body, &q); err != nil {
		return out, err
	}
	b, refusal := assigned(r.Context(), h, m, id, now)
	if refusal != nil {
		return out, refusal
	}
	if b.State != "active" && q.Kind != "measure.mass/1" {
		return out, denied
	}
	switch q.Kind {
	case "poll":
		rows, err := h.FieldRows(r.Context(), m, "field.measurement", platform.Query{Domain: platform.Raw([][]string{{"station", "=", b.Station}, {"state", "=", "waiting"}}), Limit: 100, Sort: []string{"id"}}, now)
		if err != nil {
			return out, err
		}
		out = FieldAnswer{Binding: id, Station: b.Station, Source: b.Source, From: b.ValidFrom.UnixMicro()}
		for _, row := range rows {
			var task FieldJob
			if json.Unmarshal(platform.Raw(row), &task) != nil || task.ID == "" || task.Scan == "" {
				return FieldAnswer{}, denied
			}
			out.Jobs = append(out.Jobs, task)
		}
		return out, nil
	case "display":
		if q.Captured < b.ValidFrom.UnixMicro() || q.Captured > now.UnixMicro() || now.UnixMicro()-q.Captured > 3000000 {
			return out, invalid
		}
		quality, reason := "uncertain", "collecting"
		if q.Stable {
			quality, reason = "good", "stable"
		}
		_, err := h.IngestObservationSamples(r.Context(), m, platform.AssetRef{App: "build", Kind: platform.AssetObservation, Name: "fieldmass"}, ObservationIngestRequest{fieldDisplay: true, Samples: []ObservationSampleInput{{Device: b.Source, At: time.UnixMicro(q.Captured).UTC(), Value: q.Value, Quality: quality, Reason: reason}}}, now)
		return out, err
	case "measure.mass/1":
		value, err := strconv.ParseInt(q.Value, 10, 64)
		if err != nil || value <= 0 || q.Job == "" || q.Scan == "" || q.First < 1 || q.Last <= q.First || q.Started < b.ValidFrom.UnixMicro() || q.Captured-q.Started < 300000 || q.Captured > now.UnixMicro() || (!b.ValidUntil.IsZero() && q.Captured >= b.ValidUntil.UnixMicro()) {
			return out, invalid
		}
		payload := platform.Raw(map[string]any{"binding": id, "scan": q.Scan, "mass": map[string]string{"amount": q.Value, "unit": "g"}, "started": time.UnixMicro(q.Started).UTC(), "captured": time.UnixMicro(q.Captured).UTC(), "firstseq": q.First, "lastseq": q.Last})
		key := fmt.Sprintf("mass-%x", sha256.Sum256(platform.Raw([]any{id, q.Job, q.First, q.Last, q.Started, q.Captured})))
		_, receipt, errCall := h.Invoke(m, "measure.mass/1", "capture", q.Job, payload, key, now)
		if errCall != nil {
			return out, errCall
		}
		out.Change = receipt.GetChangeId()
		return out, nil
	}
	return out, invalid
}

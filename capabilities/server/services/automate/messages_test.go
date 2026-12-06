package automate

import (
	"encoding/json"
	"testing"

	"platformserver/kernel/protocol"
	"platformserver/platform"
)

func TestMessagePayloadIncludesLiveRecordRefAndDeterministicID(t *testing.T) {
	run := &platform.Run{ID: "run-42", Key: "PO-900", Sequence: 3}
	effect := protocol.MessageEffect{
		Channel:       "ch-approvals",
		Body:          "Ready for vendor sign-off",
		IncludeRecord: true,
		Mentions:      []string{"buyer-1"},
	}
	id1 := MessageTargetID(run.ID, "post", run.Sequence)
	id2 := MessageTargetID(run.ID, "post", run.Sequence)
	if id1 == "" || id1 != id2 {
		t.Fatalf("expected deterministic target ID, got %q vs %q", id1, id2)
	}
	raw := MessagePayload(run, "post", effect, "purchase.order", "title", json.RawMessage(`{"id":"PO-900","title":"Steel Coil Batch"}`))
	var decoded struct {
		Channel       string   `json:"channel"`
		Body          string   `json:"body"`
		Refs          []string `json:"refs"`
		Mentions      []string `json:"mentions"`
		ClientBatchID string   `json:"clientBatchId"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if decoded.Channel != "ch-approvals" || len(decoded.Refs) != 1 || decoded.Refs[0] != "purchase.order/PO-900" {
		t.Fatalf("unexpected message payload: %+v", decoded)
	}
	if decoded.ClientBatchID != "automation:run-42:post:3" {
		t.Fatalf("unexpected clientBatchId: %q", decoded.ClientBatchID)
	}
}

package work

import (
	"testing"

	"platformserver/kernel/protocol"
	"platformserver/platform"
)

func TestWorkDispatchQueueDestinationAndMerge(t *testing.T) {
	directDisp, directQ := destination(platform.Recipient{Member: "user-1"}, "ops")
	if directQ != directQueue || directDisp.Member != "user-1" {
		t.Fatalf("expected direct queue for member recipient, got %q (%+v)", directQ, directDisp)
	}
	roleDisp, roleQ := destination(platform.Recipient{AppRole: "operator"}, "ops")
	if roleQ != "role:ops/operator" || roleDisp.Role != "operator" {
		t.Fatalf("expected app role queue, got %q (%+v)", roleQ, roleDisp)
	}
	unitDisp, unitQ := destination(platform.Recipient{Role: "supervisor", Structure: "reporting", Unit: "PLANT-1"}, "ops")
	if unitQ != "unit:PLANT-1" || unitDisp.Unit != "PLANT-1" || unitDisp.Role != "supervisor" {
		t.Fatalf("expected unit queue, got %q (%+v)", unitQ, unitDisp)
	}
	for _, invalid := range []platform.Recipient{
		{},
		{Member: "user-1", AppRole: "operator"},
		{AppRole: platform.AnyMember},
		{Role: "supervisor", Unit: "PLANT-1"},
	} {
		if _, q := destination(invalid, "ops"); q != brokenQueue {
			t.Fatalf("expected unrouted queue for %+v, got %q", invalid, q)
		}
	}

	legacy := []WorkTask{{Record: platform.Record{ID: "legacy-1"}, Title: "Legacy", State: "open"}}
	routed := []DispatchedTask{dispatchedView(WorkTask{
		Record:   platform.Record{ID: "ops:duty-1"},
		Title:    "Routed",
		Ref:      "ops.ticket/T-1",
		Assignee: "user-1",
		Queue:    directQueue,
		State:    "open",
		Dispatch: &protocol.WorkDispatch{Member: "user-1", Actions: []string{"ops.ticket.finish"}},
	})}
	merged := MergeTasks(legacy, routed)
	if len(merged) != 2 || merged[1].ID != "ops:duty-1" || merged[1].Dispatch == nil || len(legacy) != 1 {
		t.Fatalf("unexpected merged tasks: %+v", merged)
	}
}

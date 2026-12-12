package host

import (
	"context"
	"net/http"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/kernel/transport"
	"platformserver/platform"
	"platformserver/services/objects"
	"time"
)

type ApplyEditsRequest = objects.ApplyEditsRequest

func (t *Tenant) editProposalSource(ctx context.Context, m platform.Member, id string, at time.Time) objects.EditProposalSource {
	return objects.EditProposalSource{
		Operation:  func() (platform.OperationResult, *platform.Error) { return t.ReadOperation(ctx, m, id) },
		AI:         func() (platform.OperationResult, *platform.Error) { return t.ReadCapabilityAI(ctx, m, id, at) },
		ReadStaged: t.staged.Read, Entity: t.Entity,
		ActionTitle: func(schema string) string {
			if app := t.App(t.owner["action:"+schema]); app != nil {
				act, _ := app.Manifest().Actions.Action(schema)
				return act.Title
			}
			return ""
		},
		FlowRun: func() (protocol.FlowInstance, *platform.Error) {
			view, refusal := t.recordOf(m, protocol.FlowInstanceType, id, at)
			run, _ := records.As[protocol.FlowInstance](view.Record)
			return run, refusal
		},
		RetainedRun: func() (protocol.FunctionRun, bool) {
			view, refusal := t.recordOf(m, protocol.FunctionCallType, id, at)
			run, ok := records.As[protocol.FunctionRun](view.Record)
			return run, refusal == nil && ok
		},
		Record: func(typ, targetID string) (objects.RecordView, bool) {
			view, refusal := t.recordOf(m, typ, targetID, at)
			return view, refusal == nil
		},
	}
}

func (h *Host) routesEditProposals(rt *routes) {
	rt.handle(transport.Route{Pattern: "GET /v1/capabilities/calls/{engine}/{id}/edits", Summary: "Review the original pure function's proposed actions without executing them", Answer: platform.EditProposal{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		now := h.Now()
		proposal, refusal := recordRead(t, r.Context(), func(t *Tenant) (platform.EditProposal, *platform.Error) {
			return t.editProposalSource(r.Context(), m, r.PathValue("id"), now).Read(r.PathValue("engine"), r.URL.Query().Get("step"))
		})
		transport.Answer(w, proposal, refusal)
	})
	rt.handle(transport.Route{Pattern: "POST /v1/capabilities/calls/{engine}/{id}/edits", Summary: "Explicitly apply the original edit proposal through the normal authorized action engine", Body: ApplyEditsRequest{}, Answer: protocol.CompositeAnswer{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		var request ApplyEditsRequest
		if err := transport.DecodeBodyLimit(r, &request, 4096); err != nil {
			Reply(w, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose a stable request key"))
			return
		}
		now := h.Now()
		edits, refusal := recordRead(t, r.Context(), func(t *Tenant) ([]protocol.CompositeEdit, *platform.Error) {
			return t.editProposalSource(r.Context(), m, r.PathValue("id"), now).PrepareApply(r.PathValue("engine"), request.Key, request.Step)
		})
		if refusal != nil {
			Reply(w, nil, refusal)
			return
		}
		answer, err := t.Composite(m, request.Key, edits, now)
		if err != nil {
			Reply(w, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, err.Error()))
		} else {
			WriteJSON(w, http.StatusOK, answer)
		}
	})
}

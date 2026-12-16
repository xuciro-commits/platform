package host

import (
	"encoding/json"
	"io"
	"net/http"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/kernel/transport"
	"platformserver/platform"
	aigateway "platformserver/services/ai/gateway"
	dataowner "platformserver/services/data"
	"platformserver/services/data/lineage"
	controlowner "platformserver/services/security/control"
	"strings"
)

func (h *Host) routesIntegration(rt *routes) {
	pairs := controlowner.NewFieldPairs()
	rt.public(transport.Route{Pattern: "POST /v1/field/claim", Summary: "Exchange a one-use field pairing code for a channel credential", Body: map[string]string{}, Answer: map[string]string{}}, pairs.Claim(h.Now))
	rt.handle(transport.Route{Pattern: "POST /v1/field/pair/{id}/{binding}", Summary: "Pair the current operator's dedicated instrument grant", Answer: map[string]string{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (map[string]string, *platform.Error) {
		binding := r.PathValue("binding")
		if err := dataowner.PairBinding(r.Context(), t, m, binding, h.Now()); err != nil {
			return nil, err
		}
		code, err := pairs.Start(consoleOf(t), t.ID, m, r.PathValue("id"), binding, h.Now())
		return map[string]string{"code": code}, err
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/field/channel", Summary: "Poll assigned field work, display a point or deliver a measurement", Body: dataowner.FieldRequest{}, Answer: dataowner.FieldAnswer{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (dataowner.FieldAnswer, *platform.Error) {
		return dataowner.FieldChannel(r, m, t, h.Now())
	}))
	rt.handle(transport.Route{Pattern: "GET /v1/observations", Summary: "Declared external observation sources available through original member and model permissions", Answer: []dataowner.ObservationInfo{}}, translating(func(_ *http.Request, m platform.Member, t *Tenant) ([]dataowner.ObservationInfo, *platform.Error) {
		return t.Observations(m)
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/observations/{app}/{name}/read", Summary: "Read a current protocol point or bounded external window without storing points in tenant state", Body: dataowner.ObservationRead{}, Answer: platform.ObservationResult{}}, observationRoute(func(r *http.Request, m platform.Member, t *Tenant, ref platform.AssetRef, request dataowner.ObservationRead) (platform.ObservationResult, *platform.Error) {
		return t.ReadObservation(r.Context(), m, ref, request, h.Now())
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/observations/{app}/{name}/evaluate", Summary: "Evaluate one external summary with the shared rule language and submit only compact results through the original business action", Body: dataowner.ObservationEvaluate{}, Answer: ObservationEvaluation{}}, observationRoute(func(r *http.Request, m platform.Member, t *Tenant, ref platform.AssetRef, request dataowner.ObservationEvaluate) (ObservationEvaluation, *platform.Error) {
		return t.EvaluateObservation(r.Context(), m, ref, request, h.Now())
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/observations/{app}/{name}/samples", Summary: "Ingest bounded high-frequency telemetry samples into the built-in memory ring without writing raw points to the tenant journal", Body: dataowner.ObservationIngestRequest{}, Answer: dataowner.ObservationIngestAnswer{}}, observationRoute(func(r *http.Request, m platform.Member, t *Tenant, ref platform.AssetRef, request dataowner.ObservationIngestRequest) (dataowner.ObservationIngestAnswer, *platform.Error) {
		return t.IngestObservationSamples(r.Context(), m, ref, request, h.Now())
	}, 512<<10))
	rt.handle(transport.Route{Pattern: "GET /v1/observations/stream", Summary: "Server-sent events: authorized out-of-lane telemetry snapshots, live samples and signal gap transitions", Query: []transport.Param{{Name: "app", Description: "observation owner"}, {Name: "name", Description: "observation name"}, {Name: "records", Description: "comma-separated record IDs (1-64)"}}, Answer: dataowner.ObservationStreamFrame{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		t.StreamObservations(w, r, m, h.Now)
	})
	rt.recordRead(transport.Route{Pattern: "GET /v1/schedules", Summary: "Independent pipeline schedules visible to the caller, with their next due time and last build", Answer: []dataowner.PipelineSchedule{}}, transport.Answering(func(_ *http.Request, m platform.Member, t *Tenant) ([]dataowner.PipelineSchedule, *platform.Error) {
		now := h.Now()
		page, refusal := t.objectOwner(t.Projection).SelectionFrom(t.Projection, m, platform.ScheduleType, platform.Query{Sort: []string{"id"}}, now)
		if refusal != nil {
			return nil, refusal
		}
		return t.DataOwner().PipelineSchedules(page.Records, func(id string) (dataowner.Pipeline, bool) {
			view, refusal := t.recordOf(m, dataowner.PipelineType, id, now)
			if refusal != nil {
				return dataowner.Pipeline{}, false
			}
			return view.Record.(dataowner.Pipeline), true
		})
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/listeners/{path}", Summary: "Deliver an inbound webhook as the connector member with X-Listener-Secret verification", Body: json.RawMessage{}, Answer: SubmissionAnswer{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		out, refusal := dataowner.ReceiveListener(r, func(path, secret, origin string, body []byte) (any, *platform.Error) {
			return t.listenerInput(r.Context(), m, path, secret, origin, body, h.Now())
		})
		record, _ := out.(*pb.ChangeRecord)
		Reply(w, record, refusal)
	})
	rt.handle(transport.Route{Pattern: "POST /v1/protocols/{protocol}/{version}/{action}/{target}", Summary: "Call a protocol action with a record target and stable Idempotency-Key", Body: json.RawMessage{}, Answer: SubmissionAnswer{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		body, err := io.ReadAll(r.Body)
		if err != nil || !json.Valid(body) || r.Header.Get("Idempotency-Key") == "" {
			Reply(w, nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT})
			return
		}
		_, record, refusal, issues := t.invokeDiagnosed(r.Context(), m, r.PathValue("protocol")+"/"+r.PathValue("version"), r.PathValue("action"), r.PathValue("target"), body, r.Header.Get("Idempotency-Key"), h.Now())
		Reply(w, record, t.i18n.Said(refusal, t.Language(m, r)), t.localizedFieldIssues(m, issues, t.Language(m, r))...)
	})
	rt.handle(transport.Route{Pattern: "POST /v1/connectors/{input}", Summary: "Deliver a connector's batch or page as the connector's member (K8)", Body: json.RawMessage{}, Answer: SubmissionAnswer{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		body, _ := io.ReadAll(r.Body)
		out, err := t.Input(m, r.PathValue("input"), body, h.Now())
		record, _ := out.(*pb.ChangeRecord)
		Reply(w, record, err)
	})
	rt.handle(transport.Route{Pattern: "POST /v1/protocols/{protocol}/{version}/{action}", Summary: "Call a protocol's action at the provider the tenant binds", Body: transport.ProtocolCall{}, Answer: SubmissionAnswer{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		var call transport.ProtocolCall
		if json.NewDecoder(r.Body).Decode(&call) != nil {
			Reply(w, nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT})
			return
		}
		_, record, err, issues := t.invokeDiagnosed(r.Context(), m, r.PathValue("protocol")+"/"+r.PathValue("version"), r.PathValue("action"), call.Target, call.Payload, call.IdempotencyKey, h.Now())
		Reply(w, record, t.i18n.Said(err, t.Language(m, r)), t.localizedFieldIssues(m, issues, t.Language(m, r))...)
	})
	rt.handle(transport.Route{Pattern: "POST /v1/capabilities/invoke", Summary: "Route a typed call to its canonical query, action, AI or compute owner", Body: runtimeprotocol.CapabilityInvocation{}, Answer: runtimeprotocol.CapabilityResult{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		var q runtimeprotocol.CapabilityInvocation
		if !readCapabilityBody(w, r, &q) {
			return
		}
		answer, err := t.InvokeCapability(r.Context(), m, q, h.Now())
		if err != nil {
			Reply(w, nil, t.i18n.Said(err, t.Language(m, r)), t.localizedFieldIssues(m, answer.Issues, t.Language(m, r))...)
			return
		}
		WriteJSON(w, http.StatusOK, answer)
	})
	rt.handle(transport.Route{Pattern: "GET /v1/capabilities/calls/compute/{id}", Summary: "Read a retained compute result after rechecking member and protected sources", Answer: platform.OperationResult{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (platform.OperationResult, *platform.Error) {
		return t.ReadOperation(r.Context(), m, r.PathValue("id"))
	}))
	rt.handle(transport.Route{Pattern: "POST /mcp", Summary: "MCP: the caller's catalog as tools (JSON-RPC)", Body: json.RawMessage{}}, h.mcp)
	rt.handle(transport.Route{Pattern: "DELETE /mcp", Summary: "MCP: close the caller's session"}, h.mcp)
	rt.mux.HandleFunc("/mcp", aigateway.ServeMCPMethod)
	rt.mux.HandleFunc("/autoloop/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/autoloop/")
		tenantID, _, ok := strings.Cut(rest, "/")
		tenant := h.tenantByID(tenantID)
		if !ok || tenant == nil || tenant.Agents == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		tenant.Agents.ServeAutoloop(w, r, h.Now, func(req *http.Request) (platform.Member, bool) {
			req.Header.Set(TenantHeader, tenant.ID)
			m, mt, ok := h.member(req)
			return m, ok && mt == tenant
		}, tenant.agentReads, tenant.submitBackground)
	})
	rt.recordRead(transport.Route{Pattern: "GET /v1/lineage", Summary: "Data lineage across connections, sources, datasets, pipelines, object types and writebacks the caller may read, with dataset versions, stale inputs and propagated markings", Query: []transport.Param{{Name: "mode", Description: "overview or focus; defaults from focus/ref"}, {Name: "project", Description: "a project RID used as the overview scope"}, {Name: "focus", Description: "a resource RID or lineage node ID"}, {Name: "ref", Description: "an app/kind/name resource reference"}, {Name: "node", Description: "a legacy lineage node ID"}, {Name: "branch", Description: "a branch ID; reads its staged definitions and no main run evidence"}, {Name: "direction", Description: "upstream, downstream or both"}, {Name: "depth", Description: "1 to 3"}, {Name: "nodeLimit", Description: "response node cap, at most 2000"}, {Name: "edgeLimit", Description: "response edge cap, at most 5000"}, {Name: "fields", Description: "off or on: include field nodes and edges"}, {Name: "field", Description: "a field node ID to trace upstream and downstream"}}, Answer: lineage.Lineage{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (lineage.Lineage, *platform.Error) {
		return lineage.NewReader(t).ReadValues(m, r.URL.Query())
	}))
	rt.handle(transport.Route{Pattern: "GET /v1/integration-effects", Summary: "Build writeback delivery status for builders and integrators, excluding payloads", Answer: []dataowner.IntegrationEffect{}}, transport.Answering(func(_ *http.Request, m platform.Member, t *Tenant) ([]dataowner.IntegrationEffect, *platform.Error) {
		return t.integrationEffects(m, h.Now())
	}))
}

func observationRoute[B, R any](f func(*http.Request, platform.Member, *Tenant, platform.AssetRef, B) (R, *platform.Error), maxBytes ...int64) func(http.ResponseWriter, *http.Request, platform.Member, *Tenant) {
	return func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		var request B
		if refusal := dataowner.DecodeObservationRequest(r.Body, &request, maxBytes...); refusal != nil {
			Reply(w, nil, refusal)
			return
		}
		out, refusal := f(r, m, t, platform.AssetRef{App: r.PathValue("app"), Kind: platform.AssetObservation, Name: r.PathValue("name")}, request)
		transport.Answer(w, out, t.i18n.Said(refusal, t.Language(m, r)))
	}
}

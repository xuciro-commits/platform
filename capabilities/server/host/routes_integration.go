package host

import (
	"context"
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
	build "platformserver/services/resources/authoring"
	controlowner "platformserver/services/security/control"
	"strings"
	"time"
)

func (t *Tenant) deviceHost() dataowner.DeviceTenantHost {
	act, _ := recordRead(t, context.Background(), func(t *Tenant) (platform.Caller, *platform.Error) { return t.automation(build.ID, false), nil })
	return dataowner.DeviceTenantHost{ID: t.ID, Hub: t.DataOwner().DevicesHub(), SystemActor: act.Member,
		Sign: func(id, v, u string, s int64, at time.Time) string {
			return controlowner.SignDeviceProof(t.ID, id, v, u, s, at)
		},
		Rows: func(ctx context.Context, m platform.Member, typ string, q platform.Query, at time.Time) ([]any, *platform.Error) {
			p, e := t.Records(ctx, m, typ, q, at)
			return p.Records, e
		},
		SubmitSys: func(auth, sc, typ, id string, p any, at time.Time) (*pb.ChangeRecord, *platform.Error) {
			if auth == "" {
				auth, _ = recordRead(t, context.Background(), func(t *Tenant) (string, *platform.Error) { return t.owner["action:"+sc], nil })
			}
			if auth == "" {
				auth = build.ID
			}
			c := t.automation(auth, false)
			return t.submitBackground(c.Member, dataowner.SystemDeviceSubmission(t.ID, c.ID, auth, sc, typ, id, p), at)
		}}
}

func (h *Host) routesIntegration(rt *routes) {
	pairs := controlowner.NewFieldPairs()
	rt.public(transport.Route{Pattern: "POST /v1/field/claim", Summary: "Exchange a one-use field pairing code for a channel credential", Body: map[string]string{}, Answer: map[string]string{}}, pairs.Claim(h.Now))
	rt.public(transport.Route{Pattern: "POST /v1/devices/claim", Summary: "Exchange a one-use workspace device pairing code for an independent device credential", Body: map[string]string{}, Answer: map[string]string{}}, pairs.Claim(h.Now))
	rt.public(transport.Route{Pattern: "POST /v1/devices/channel", Summary: "Workspace device channel for standby FIFO print queues, live meter samples and sensor signals", Body: dataowner.DeviceChannelRequest{}, Answer: dataowner.DeviceChannelAnswer{}}, dataowner.DeviceChannelHandler(TenantHeader, bearer, func(id string) (dataowner.DeviceTenantHost, bool) {
		if t := h.tenantByID(id); t != nil {
			return t.deviceHost(), true
		}
		return dataowner.DeviceTenantHost{}, false
	}, controlowner.DevicePrincipal, func(w http.ResponseWriter, e *platform.Error) { Reply(w, nil, e) }, h.Now))
	rt.handle(transport.Route{Pattern: "POST /v1/devices/{id}/pair", Summary: "Issue a 3-minute pairing code for a shared workspace device without binding to any personal session", Answer: map[string]string{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (map[string]string, *platform.Error) {
		return dataowner.PairWorkspaceDevice(r, m, t.deviceHost(), pairs.StartDevice, h.Now())
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/devices/{id}/signal", Summary: "Push or simulate a live reading or discrete sensor signal on a workspace device and fan out matching wiring rules", Body: dataowner.DeviceSignalInput{}, Answer: dataowner.DeviceSignalAnswer{}}, translating(func(r *http.Request, m platform.Member, t *Tenant) (dataowner.DeviceSignalAnswer, *platform.Error) {
		return dataowner.SignalWorkspaceDevice(r, m, t.deviceHost(), h.Now())
	}))
	rt.handle(transport.Route{Pattern: "GET /v1/devices/live", Summary: "Snapshot of latest in-memory readings across workspace devices", Answer: []dataowner.DeviceLiveSample{}}, transport.Answering(func(r *http.Request, _ platform.Member, t *Tenant) ([]dataowner.DeviceLiveSample, *platform.Error) {
		return t.DataOwner().DevicesHub().Snapshot(t.ID, dataowner.ParseDeviceFilterIDs(r)), nil
	}))
	rt.handle(transport.Route{Pattern: "GET /v1/devices/stream", Summary: "Server-sent events: live readings and stability transitions across shared workspace devices", Answer: dataowner.DeviceLiveSample{}}, func(w http.ResponseWriter, r *http.Request, _ platform.Member, t *Tenant) {
		dataowner.ServeDeviceLiveStream(w, r, t.DataOwner().DevicesHub(), t.ID, dataowner.ParseDeviceFilterIDs(r))
	})
	rt.handle(transport.Route{Pattern: "POST /v1/field/pair/{id}/{binding}", Summary: "Pair the current operator's dedicated instrument grant", Answer: map[string]string{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (map[string]string, *platform.Error) {
		return dataowner.PairFieldBindingCode(r.Context(), t, m, r.PathValue("id"), r.PathValue("binding"), h.Now(), func() (string, *platform.Error) {
			return pairs.Start(consoleOf(t), t.ID, m, r.PathValue("id"), r.PathValue("binding"), h.Now())
		})
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/field/channel", Summary: "Poll assigned field work, display a point or deliver a measurement", Body: dataowner.FieldRequest{}, Answer: dataowner.FieldAnswer{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (dataowner.FieldAnswer, *platform.Error) {
		return dataowner.FieldChannel(r, m, t, h.Now())
	}))
	rt.handle(transport.Route{Pattern: "GET /v1/observations", Summary: "Declared external observation sources available through original member and model permissions", Answer: []dataowner.ObservationInfo{}}, translating(func(_ *http.Request, m platform.Member, t *Tenant) ([]dataowner.ObservationInfo, *platform.Error) {
		return t.Observations(m)
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/observations/{app}/{name}/read", Summary: "Read a current protocol point or bounded external window without storing points in tenant state", Body: dataowner.ObservationRead{}, Answer: platform.ObservationResult{}}, observationRoute(func(r *http.Request, m platform.Member, t *Tenant, ref platform.AssetRef, req dataowner.ObservationRead) (platform.ObservationResult, *platform.Error) {
		return t.ReadObservation(r.Context(), m, ref, req, h.Now())
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/observations/{app}/{name}/evaluate", Summary: "Evaluate one external summary with the shared rule language and submit only compact results through the original business action", Body: dataowner.ObservationEvaluate{}, Answer: ObservationEvaluation{}}, observationRoute(func(r *http.Request, m platform.Member, t *Tenant, ref platform.AssetRef, req dataowner.ObservationEvaluate) (ObservationEvaluation, *platform.Error) {
		return t.EvaluateObservation(r.Context(), m, ref, req, h.Now())
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/observations/{app}/{name}/samples", Summary: "Ingest bounded high-frequency telemetry samples into the built-in memory ring without writing raw points to the tenant journal", Body: dataowner.ObservationIngestRequest{}, Answer: dataowner.ObservationIngestAnswer{}}, observationRoute(func(r *http.Request, m platform.Member, t *Tenant, ref platform.AssetRef, req dataowner.ObservationIngestRequest) (dataowner.ObservationIngestAnswer, *platform.Error) {
		return t.IngestObservationSamples(r.Context(), m, ref, req, h.Now())
	}, 512<<10))
	rt.handle(transport.Route{Pattern: "GET /v1/observations/stream", Summary: "Server-sent events: authorized out-of-lane telemetry snapshots, live samples and signal gap transitions", Query: []transport.Param{{Name: "app", Description: "observation owner"}, {Name: "name", Description: "observation name"}, {Name: "records", Description: "comma-separated record IDs (1-64)"}}, Answer: dataowner.ObservationStreamFrame{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		t.StreamObservations(w, r, m, h.Now)
	})
	rt.recordRead(transport.Route{Pattern: "GET /v1/schedules", Summary: "Independent pipeline schedules visible to the caller, with their next due time and last build", Answer: []dataowner.PipelineSchedule{}}, transport.Answering(func(_ *http.Request, m platform.Member, t *Tenant) ([]dataowner.PipelineSchedule, *platform.Error) {
		now := h.Now()
		page, err := t.objectOwner(t.Projection).SelectionFrom(t.Projection, m, platform.ScheduleType, platform.Query{Sort: []string{"id"}}, now)
		return t.DataOwner().ReadPipelineSchedules(page.Records, err, func(id string) (any, *platform.Error) {
			v, e := t.recordOf(m, dataowner.PipelineType, id, now)
			return v.Record, e
		})
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/listeners/{path}", Summary: "Deliver an inbound webhook as the connector member with X-Listener-Secret verification", Body: json.RawMessage{}, Answer: SubmissionAnswer{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		out, err := dataowner.ReceiveListener(r, func(path, secret, origin string, body []byte) (any, *platform.Error) {
			return t.listenerInput(r.Context(), m, path, secret, origin, body, h.Now())
		})
		rec, _ := out.(*pb.ChangeRecord)
		Reply(w, rec, err)
	})
	replyProto := func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant, target string, payload []byte, key string, err *platform.Error) {
		if err != nil {
			Reply(w, nil, err)
		} else {
			_, rec, ref, iss := t.invokeDiagnosed(r.Context(), m, r.PathValue("protocol")+"/"+r.PathValue("version"), r.PathValue("action"), target, payload, key, h.Now())
			Reply(w, rec, t.i18n.Said(ref, t.Language(m, r)), t.localizedFieldIssues(m, iss, t.Language(m, r))...)
		}
	}
	rt.handle(transport.Route{Pattern: "POST /v1/protocols/{protocol}/{version}/{action}/{target}", Summary: "Call a protocol action with a record target and stable Idempotency-Key", Body: json.RawMessage{}, Answer: SubmissionAnswer{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		body, key, err := dataowner.ReadDirectProtocolBody(r)
		replyProto(w, r, m, t, r.PathValue("target"), body, key, err)
	})
	rt.handle(transport.Route{Pattern: "POST /v1/connectors/{input}", Summary: "Deliver a connector's batch or page as the connector's member (K8)", Body: json.RawMessage{}, Answer: SubmissionAnswer{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		body, _ := io.ReadAll(r.Body)
		out, err := t.Input(m, r.PathValue("input"), body, h.Now())
		rec, _ := out.(*pb.ChangeRecord)
		Reply(w, rec, err)
	})
	rt.handle(transport.Route{Pattern: "POST /v1/protocols/{protocol}/{version}/{action}", Summary: "Call a protocol's action at the provider the tenant binds", Body: transport.ProtocolCall{}, Answer: SubmissionAnswer{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		var call transport.ProtocolCall
		var err *platform.Error
		if json.NewDecoder(r.Body).Decode(&call) != nil {
			err = &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		replyProto(w, r, m, t, call.Target, call.Payload, call.IdempotencyKey, err)
	})
	rt.handle(transport.Route{Pattern: "POST /v1/capabilities/invoke", Summary: "Route a typed call to its canonical query, action, AI or compute owner", Body: runtimeprotocol.CapabilityInvocation{}, Answer: runtimeprotocol.CapabilityResult{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		var q runtimeprotocol.CapabilityInvocation
		if readCapabilityBody(w, r, &q) {
			if ans, err := t.InvokeCapability(r.Context(), m, q, h.Now()); err != nil {
				Reply(w, nil, t.i18n.Said(err, t.Language(m, r)), t.localizedFieldIssues(m, ans.Issues, t.Language(m, r))...)
			} else {
				WriteJSON(w, http.StatusOK, ans)
			}
		}
	})
	rt.handle(transport.Route{Pattern: "GET /v1/capabilities/calls/compute/{id}", Summary: "Read a retained compute result after rechecking member and protected sources", Answer: platform.OperationResult{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (platform.OperationResult, *platform.Error) {
		return t.ReadOperation(r.Context(), m, r.PathValue("id"))
	}))
	rt.handle(transport.Route{Pattern: "POST /mcp", Summary: "MCP: the caller's catalog as tools (JSON-RPC)", Body: json.RawMessage{}}, h.mcp)
	rt.handle(transport.Route{Pattern: "DELETE /mcp", Summary: "MCP: close the caller's session"}, h.mcp)
	rt.mux.HandleFunc("/mcp", aigateway.ServeMCPMethod)
	rt.mux.HandleFunc("/autoloop/", func(w http.ResponseWriter, r *http.Request) {
		tenantID, _, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/autoloop/"), "/")
		if t := h.tenantByID(tenantID); ok && t != nil && t.Agents != nil {
			t.Agents.ServeAutoloop(w, r, h.Now, func(req *http.Request) (platform.Member, bool) {
				req.Header.Set(TenantHeader, t.ID)
				m, mt, ok := h.member(req)
				return m, ok && mt == t
			}, t.agentReads, t.submitBackground)
		} else {
			w.WriteHeader(http.StatusNotFound)
		}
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
		var req B
		if err := dataowner.DecodeObservationRequest(r.Body, &req, maxBytes...); err != nil {
			Reply(w, nil, err)
		} else {
			out, err := f(r, m, t, platform.AssetRef{App: r.PathValue("app"), Kind: platform.AssetObservation, Name: r.PathValue("name")}, req)
			transport.Answer(w, out, t.i18n.Said(err, t.Language(m, r)))
		}
	}
}

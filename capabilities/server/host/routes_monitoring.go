package host

import (
	"net/http"
	"net/url"
	runtimekernel "platformserver/kernel"
	"platformserver/kernel/protocol"
	"platformserver/kernel/transport"
	"platformserver/platform"
	build "platformserver/services/resources/authoring"
	"platformserver/services/resources/monitoring"
	controlowner "platformserver/services/security/control"
	"time"
)

func (h *Host) routesMonitoring(rt *routes) {
	rt.authorized(transport.Route{Pattern: "GET /v1/audit", Summary: "Immutable accepted and security audit events, newest first, with retained coverage", Answer: protocol.AuditPage{}, Query: []transport.Param{{Name: "from", Description: "Inclusive RFC 3339 start, default 30 days before to"}, {Name: "to", Description: "Exclusive RFC 3339 end, default now"}, {Name: "member", Description: "member identity"}, {Name: "app", Description: "app identity"}, {Name: "action", Description: "exact action schema or security event"}, {Name: "q", Description: "search member, app, action and target"}, {Name: "cursor", Description: "opaque cursor from the previous page"}, {Name: "limit", Description: "1-200, default 100"}}}, controlowner.PlatformApp, []string{controlowner.Admin, protocol.Auditor}, observed(h, monitoring.ObservationReads.AuditPage))
	rt.authorized(transport.Route{Pattern: "GET /v1/personal-reads", Summary: "Immutable reads of personal data, newest first, with retained coverage", Answer: protocol.PersonalReadPage{}, Query: []transport.Param{{Name: "from", Description: "Inclusive RFC 3339 start, default 30 days before to"}, {Name: "to", Description: "Exclusive RFC 3339 end, default now"}, {Name: "member", Description: "member identity"}, {Name: "type", Description: "record type"}, {Name: "cursor", Description: "opaque cursor from the previous page"}, {Name: "limit", Description: "1-200, default 100"}}}, controlowner.PlatformApp, []string{controlowner.Admin, protocol.Auditor}, observed(h, monitoring.ObservationReads.PersonalReadPage))
	rt.recordRead(transport.Route{Pattern: "GET /v1/monitoring/views", Summary: "The caller's saved monitoring run filters", Answer: []protocol.MonitoringView{}}, transport.Answering(func(_ *http.Request, m platform.Member, t *Tenant) (any, *platform.Error) {
		return t.readFromApp(m, monitoring.ID, monitoring.ReadViews)
	}))
	rt.authorized(transport.Route{Pattern: "GET /v1/monitoring/log-policies", Summary: "Effective tenant and application log policies", Answer: []controlowner.LogPolicyView{}}, controlowner.PlatformApp, []string{controlowner.Admin}, transport.Answering(func(_ *http.Request, _ platform.Member, t *Tenant) ([]controlowner.LogPolicyView, *platform.Error) {
		return t.LogPolicies(), nil
	}))
	rt.authorized(transport.Route{Pattern: "GET /v1/monitoring/usage", Summary: "Workspace usage projection derived from accepted results and AI gateway settlements", Answer: protocol.TenantUsage{}}, controlowner.PlatformApp, []string{controlowner.Admin, protocol.Auditor}, transport.Answering(func(r *http.Request, _ platform.Member, t *Tenant) (protocol.TenantUsage, *platform.Error) {
		return recordRead(t, r.Context(), func(t *Tenant) (protocol.TenantUsage, *platform.Error) {
			return t.tenantUsage(h.Now()), nil
		})
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/monitoring/runs", Summary: "Current and retained runs visible through their original owners, with unfiltered overview counts and recovery actions", Answer: monitoring.MonitoringRunPage{}, Query: []transport.Param{{Name: "type", Description: "sync, build, automation, function or delivery; empty selects all"}, {Name: "status", Description: "ok, failed, pending, running, warning, paused, cancelled or unknown; empty selects all"}, {Name: "offset", Description: "Nonnegative run offset, default 0"}, {Name: "limit", Description: "1-100, default 50"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (monitoring.MonitoringRunPage, *platform.Error) {
		filter, refusal := monitoring.RunFilterFrom(r.URL.Query())
		if refusal != nil {
			return monitoring.MonitoringRunPage{}, refusal
		}
		return t.monitoringRuns(m, filter, h.Now())
	}))
	rt.handle(transport.Route{Pattern: "GET /v1/monitoring/logs", Summary: "Operational logs visible to the caller, newest first, with retention coverage", Answer: protocol.ObservationPage{}, Query: []transport.Param{{Name: "from", Description: "Inclusive RFC 3339 start, default one hour before to"}, {Name: "to", Description: "Exclusive RFC 3339 end, default now"}, {Name: "level", Description: "debug, info, warn or error"}, {Name: "source", Description: "request, submit, run, worker, data or app"}, {Name: "app", Description: "app identity"}, {Name: "member", Description: "member identity; other members always read their own logs"}, {Name: "requestId", Description: "HTTP request identity"}, {Name: "traceId", Description: "W3C trace identity"}, {Name: "runId", Description: "owner run identity"}, {Name: "resource", Description: "resource identity"}, {Name: "q", Description: "search the redacted message and indexed attributes"}, {Name: "cursor", Description: "opaque cursor from the previous page"}, {Name: "limit", Description: "1-200, default 100"}}}, observed(h, monitoring.ObservationReads.Logs))
	rt.handle(transport.Route{Pattern: "GET /v1/monitoring/traces", Summary: "Request traces visible to the caller, grouped by W3C trace identity", Answer: protocol.ObservationPage{}, Query: []transport.Param{{Name: "from", Description: "Inclusive RFC 3339 start"}, {Name: "to", Description: "Exclusive RFC 3339 end"}, {Name: "member", Description: "member identity"}, {Name: "app", Description: "application identity"}, {Name: "q", Description: "search the redacted message"}, {Name: "cursor", Description: "opaque cursor"}, {Name: "limit", Description: "1-200, default 100"}}}, observed(h, monitoring.ObservationReads.Traces))
	rt.handle(transport.Route{Pattern: "GET /v1/monitoring/metrics", Summary: "Fixed operational rollups for the selected time window", Answer: protocol.ObservationSummary{}, Query: []transport.Param{{Name: "from", Description: "Inclusive RFC 3339 start"}, {Name: "to", Description: "Exclusive RFC 3339 end"}}}, observed(h, monitoring.ObservationReads.Metrics))
	rt.authorized(transport.Route{Pattern: "GET /v1/monitoring/alert-rules", Summary: "Data-driven operational alert rules for this workspace", Answer: []protocol.AlertRule{}}, controlowner.PlatformApp, []string{controlowner.Admin, protocol.Auditor}, transport.Answering(func(r *http.Request, _ platform.Member, t *Tenant) ([]protocol.AlertRule, *platform.Error) {
		return recordRead(t, r.Context(), func(view *Tenant) ([]protocol.AlertRule, *platform.Error) {
			return monitoring.CurrentAlertRules(view.Projection), nil
		})
	}))
	rt.handle(transport.Route{Pattern: "GET /v1/monitoring/alerts", Summary: "Active operational and automation alerts visible to the caller", Answer: []monitoring.MonitoringAlert{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) ([]monitoring.MonitoringAlert, *platform.Error) {
		now := h.Now()
		t.SyncAlerts(now)
		return recordRead(t, r.Context(), func(view *Tenant) ([]monitoring.MonitoringAlert, *platform.Error) {
			coverage := monitoring.MonitoringCoverage{Source: "alerts", Basis: "current"}
			processes, refusal := monitoringRecords[protocol.Process](view, m, protocol.ProcessType, &coverage, now)
			if refusal != nil {
				return nil, refusal
			}
			out := build.MonitoringAlerts(processes)
			if m.Holds(controlowner.PlatformApp, controlowner.Admin) || m.Holds(controlowner.PlatformApp, protocol.Auditor) {
				out = append(monitoring.AsMonitoringAlerts(monitoring.CurrentOperationalAlerts(t.ID, view.Projection)), out...)
			}
			return out, nil
		})
	}))
	rt.public(transport.Route{Pattern: "GET /readyz", Summary: "Whether this process can serve tenant reads from its journals and operational store"}, func(w http.ResponseWriter, r *http.Request) {
		for _, t := range h.currentTenants() {
			if err := t.StorageReady(r.Context()); err != nil {
				WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
				return
			}
		}
		WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})
}

func observed[R any](h *Host, read func(monitoring.ObservationReads, url.Values) (R, *platform.Error)) func(http.ResponseWriter, *http.Request, platform.Member, *Tenant) {
	return transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (R, *platform.Error) {
		return read(observationReads(m, t, h.Now()), r.URL.Query())
	})
}

func observationReads(m platform.Member, t *Tenant, now time.Time) monitoring.ObservationReads {
	return monitoring.ObservationReads{
		Tenant: t.ID, Now: now, Member: m.ID,
		TenantWide: m.Holds(controlowner.PlatformApp, controlowner.Admin) || m.Holds(controlowner.PlatformApp, protocol.Auditor),
		LevelRank:  runtimekernel.ObservationLevelRank,
		Query: func(q protocol.ObservationQuery) (protocol.ObservationPage, error) {
			return t.Log().QueryObservations(q)
		},
		Audit: func(q protocol.AuditQuery) (protocol.AuditPage, error) { return t.Log().QueryAuditEntries(q) },
		PersonalReads: func(q protocol.PersonalReadQuery) (protocol.PersonalReadPage, error) {
			return t.Log().QueryPersonalReads(q)
		},
		Summarize: func(member string, from, to time.Time) (protocol.ObservationSummary, error) {
			return t.Log().SummarizeObservations(t.ID, member, from, to)
		},
		Remember: func(action, target string) {
			t.AuditLog.Remember(protocol.AuditEntry{At: now, Member: m.ID, App: controlowner.PlatformApp, Action: action, Target: target})
		},
		Flush:          func() { t.FlushObservations() },
		Dropped:        func() int64 { return t.ObservationBuffer.Dropped() },
		RequestPercent: func() int { return t.logging().RequestPercent() },
	}
}

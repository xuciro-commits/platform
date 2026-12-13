package monitoring

import (
	"encoding/json"
	"net/url"
	"platformserver/kernel/protocol"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

const (
	ID               = "monitoring"
	ViewType         = protocol.MonitoringViewType
	SchemaViewSave   = "monitoring.view.save"
	SchemaViewRemove = "monitoring.view.remove"
	ReadViews        = "monitoring-views"
)

type SavedView = protocol.MonitoringView

type Monitoring struct {
	authority   platform.Authority
	projector   *UsageProjector
	laneTracker *LaneHoldTracker
}

func New(tenant string, authorities platform.Authorities) *Monitoring {
	roles := []string{platform.AnyMember}
	actions := []platform.Action{
		{Schema: SchemaViewSave, Target: ViewType, Capability: "views", Title: "Save monitoring view", Description: "Save a named run type and status filter, or change your own.", Roles: roles,
			Payload: []platform.Field{
				{Name: "title", Type: "string", Required: true, Description: "Its name"},
				{Name: "family", Type: "string", Description: "runs or logs", Choices: []string{"runs", "logs"}},
				{Name: "query", Type: "string", Description: "The page filters as a URL query string"},
				{Name: "time", Type: "string", Description: "15m, 1h, 24h, 7d, 30d or custom", Choices: []string{"15m", "1h", "24h", "7d", "30d", "custom"}},
				{Name: "from", Type: "string", Description: "RFC 3339 start for a custom window"},
				{Name: "to", Type: "string", Description: "RFC 3339 end for a custom window"},
				{Name: "columns", Type: "string", Description: "Comma-separated column keys"},
				{Name: "density", Type: "string", Description: "compact or comfortable", Choices: []string{"compact", "comfortable"}},
				{Name: "type", Type: "string", Description: "Legacy run type filter", Choices: []string{"sync", "build", "automation", "function", "delivery"}},
				{Name: "status", Type: "string", Description: "Legacy run status filter", Choices: []string{"ok", "failed", "pending", "running", "warning", "paused", "cancelled", "unknown"}},
			}},
		{Schema: SchemaViewRemove, Target: ViewType, Capability: "views", Title: "Remove monitoring view", Description: "Remove one of your saved monitoring filters.", Roles: roles, Payload: []platform.Field{}},
		{Schema: SchemaQuotaSet, Target: QuotaType, Capability: "quota", Automation: true, Title: "Assign workspace quota", Description: "Assign a quota plan and soft or hard limits to this workspace.", Payload: []platform.Field{}},
		{Schema: SchemaBackupRecord, Target: BackupType, Capability: "backup", Automation: true, Title: "Record workspace backup", Description: "Record the latest workspace backup status.", Payload: []platform.Field{}},
		{Schema: SchemaAlertRuleSet, Target: AlertRuleType, Capability: "alerts", Roles: []string{platform.AnyMember}, Title: "Configure alert rule", Description: "Configure an operational alert threshold and window.",
			Payload: []platform.Field{
				{Name: "kind", Type: "string", Required: true, Description: "lane_hold, error_rate, backup_failed or disk_free"},
				{Name: "title", Type: "string", Description: "Rule display title"},
				{Name: "threshold", Type: "number", Required: true, Description: "Trigger threshold"},
				{Name: "unit", Type: "string", Description: "ms, percent or status"},
				{Name: "windowSeconds", Type: "integer", Description: "Evaluation window in seconds"},
				{Name: "enabled", Type: "boolean", Description: "Whether the rule is active"},
			}},
		{Schema: SchemaAlertSync, Target: AlertType, Capability: "alerts", Automation: true, Title: "Synchronize operational alert", Description: "Open or resolve an operational alert when signals change.", Payload: []platform.Field{}},
	}
	return &Monitoring{authority: authorities(tenant, ID, platform.NewCatalog(actions...), ViewType, QuotaType, BackupType, AlertRuleType, AlertType), projector: &UsageProjector{}, laneTracker: &LaneHoldTracker{}}
}

func (*Monitoring) ManifestID() string { return ID }

func (m *Monitoring) Manifest() platform.Manifest {
	return platform.Manifest{ID: m.ManifestID(), Title: platform.BuiltinManifestTitle(ID), Version: "1", Actions: m.authority.Catalog(),
		Entities: []platform.RecordType{
			{Type: ViewType, Title: "Monitoring view", Model: SavedView{}, Display: "title",
				Scope: platform.Scope{Default: platform.ScopeOwn, Owner: "owner", Participants: func(value any) []string { return []string{value.(SavedView).Owner} }}},
			{Type: QuotaType, Title: "Workspace quota", Model: protocol.WorkspaceQuota{}, Display: "plan",
				Scope: platform.Scope{Default: platform.ScopeTenant}},
			{Type: BackupType, Title: "Workspace backup", Model: protocol.WorkspaceBackup{}, Display: "status",
				Scope: platform.Scope{Default: platform.ScopeTenant}},
			{Type: AlertRuleType, Title: "Alert rule", Model: protocol.AlertRule{}, Display: "title",
				Scope: platform.Scope{Default: platform.ScopeTenant}},
			{Type: AlertType, Title: "Operational alert", Model: protocol.WorkspaceAlert{}, Display: "title",
				Scope: platform.Scope{Default: platform.ScopeTenant}},
		},
		Reads: []string{ReadViews}, Everyone: []string{ReadViews}}
}

func (m *Monitoring) Authority() platform.Authority { return m.authority }

func (m *Monitoring) Fork(authority platform.Authority) (platform.Service, error) {
	return &Monitoring{authority: authority, projector: m.projector, laneTracker: m.laneTracker}, nil
}

func (m *Monitoring) RecordLaneHold(holder string, held time.Duration, at time.Time) {
	if m != nil && m.laneTracker != nil {
		m.laneTracker.Record(holder, held, at)
	}
}

func (m *Monitoring) LaneTracker() *LaneHoldTracker {
	if m == nil {
		return nil
	}
	return m.laneTracker
}

func (m *Monitoring) DiscardUsage() {
	if m != nil && m.projector != nil {
		m.projector.Reset()
	}
}
func (m *Monitoring) Declarations() []*pb.AuthorityDeclaration { return m.authority.Declarations() }
func (m *Monitoring) SnapshotFormat() string                   { return "platform.ledger.v1" }
func (m *Monitoring) Snapshot() (json.RawMessage, error)       { return m.authority.Snapshot() }
func (m *Monitoring) Restore(raw json.RawMessage) error {
	if m.projector != nil {
		m.projector.Reset()
	}
	return m.authority.Restore(raw)
}

func (m *Monitoring) Submit(c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	return m.authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		name := s.GetSchema().GetName()
		if name == SchemaQuotaSet {
			return m.decideQuota(c, s)
		}
		if name == SchemaBackupRecord {
			return m.decideBackup(c, s)
		}
		if name == SchemaAlertRuleSet {
			return m.decideAlertRule(c, s)
		}
		if name == SchemaAlertSync {
			return m.decideAlertSync(c, s, now)
		}
		if name != SchemaViewSave && name != SchemaViewRemove {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_UNKNOWN_SCHEMA}
		}
		id := s.GetTarget().GetId()
		view, exists := platform.Get[SavedView](c, id)
		if exists && view.Owner != c.ID {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
		}
		if name == SchemaViewRemove {
			if !exists || view.Archived {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
			}
			view.Archived = true
		} else {
			var payload struct {
				Title, Family, Query, Time, From, To, Columns, Density, Type, Status string
			}
			if json.Unmarshal(s.GetPayload(), &payload) != nil || strings.TrimSpace(payload.Title) == "" {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
			}
			if payload.Family == "" {
				payload.Family = "runs"
			}
			if payload.Family != "runs" && payload.Family != "logs" {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose a runs or logs view")
			}
			if len(payload.Query) > 4096 || len(payload.Columns) > 1024 {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "The view query or columns are too long")
			}
			if payload.Time == "" {
				payload.Time = "1h"
			}
			if !slices.Contains([]string{"15m", "1h", "24h", "7d", "30d", "custom"}, payload.Time) {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose a valid view time range")
			}
			if payload.Time == "custom" {
				from, fromErr := time.Parse(time.RFC3339, payload.From)
				to, toErr := time.Parse(time.RFC3339, payload.To)
				if fromErr != nil || toErr != nil || !from.Before(to) || to.Sub(from) > 30*24*time.Hour {
					return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A custom view needs a start and end within 30 days")
				}
				view.From, view.To = from.UTC(), to.UTC()
			}
			if payload.Density == "" {
				payload.Density = "comfortable"
			}
			if payload.Density != "compact" && payload.Density != "comfortable" {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose a valid view density")
			}
			view.ID, view.Title, view.Family, view.Query, view.Time, view.Columns, view.Density = id, payload.Title, payload.Family, payload.Query, payload.Time, payload.Columns, payload.Density
			view.Type, view.Status, view.Owner, view.Archived = payload.Type, payload.Status, c.ID, false
			if err := c.Check(view); err != nil {
				return nil, err
			}
		}
		return func(r *pb.ChangeRecord) { c.Put(r, view) }, nil
	})
}

func (m *Monitoring) Read(c platform.Caller, name string) (any, *platform.Error) {
	if name != ReadViews {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	filter := platform.Expr{Op: "=", Kind: "boolean", Args: []platform.Expr{platform.ExprReference("text", "owner"), platform.ExprLiteralValue("text", c.ID)}}
	views, _, err := platform.Find[SavedView](c, platform.Query{Filter: &filter, Sort: []string{"title"}})
	for index := range views {
		if views[index].Family == "" {
			views[index].Family = "runs"
		}
		if views[index].Query == "" && (views[index].Type != "" || views[index].Status != "") {
			query := url.Values{}
			if views[index].Type != "" {
				query.Set("type", views[index].Type)
			}
			if views[index].Status != "" {
				query.Set("status", views[index].Status)
			}
			views[index].Query = query.Encode()
		}
		if views[index].Time == "" {
			views[index].Time = "1h"
		}
		if views[index].Density == "" {
			views[index].Density = "comfortable"
		}
	}
	return views, err
}

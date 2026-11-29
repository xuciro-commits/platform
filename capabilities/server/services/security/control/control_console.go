package control

import (
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"slices"
	"strconv"
	"time"
)

type HostTenantView struct {
	ID             string                       `json:"id"`
	HealthStatus   string                       `json:"healthStatus,omitempty"`
	Quarantined    bool                         `json:"quarantined,omitempty"`
	Fault          string                       `json:"fault,omitempty"`
	Lifecycle      string                       `json:"lifecycle,omitempty"`
	DeletedAt      *time.Time                   `json:"deletedAt,omitempty"`
	GraceUntil     *time.Time                   `json:"graceUntil,omitempty"`
	Plan           string                       `json:"plan,omitempty"`
	Quota          *protocol.TenantQuota        `json:"quota,omitempty"`
	Usage          *protocol.TenantUsageSummary `json:"usage,omitempty"`
	LaneWaiters    int64                        `json:"laneWaiters"`
	LaneHeldMillis float64                      `json:"laneHeldMillis"`
	SlowHoldMillis float64                      `json:"slowHoldMillis,omitempty"`
	SlowHoldHolder string                       `json:"slowHoldHolder,omitempty"`
	Requests       int                          `json:"requests"`
	Errors         int                          `json:"errors"`
	ErrorRate      float64                      `json:"errorRate"`
	LastBackup     *protocol.BackupStatus       `json:"lastBackup,omitempty"`
	Alerts         []protocol.OperationalAlert  `json:"alerts,omitempty"`
	Apps           []string                     `json:"apps"`
	Members        int                          `json:"members"`
	Audit          int                          `json:"audit"`
	ActiveRelease  string                       `json:"activeRelease,omitempty"`
	Candidates     int                          `json:"candidates"`
	Support        int                          `json:"support"`
	FailedWork     int                          `json:"failedWork"`
	Connectors     int                          `json:"connectors"`
	Started        time.Time                    `json:"started,omitempty"`
}

type HostOverview struct {
	Now             time.Time                   `json:"now"`
	Tenants         []HostTenantView            `json:"tenants"`
	Alerts          []protocol.OperationalAlert `json:"alerts,omitempty"`
	DiskFreeBytes   int64                       `json:"diskFreeBytes"`
	DiskFreePercent float64                     `json:"diskFreePercent"`
	Admins          int                         `json:"admins"`
}

type LifecycleRequest struct {
	Action string `json:"action"`
	Reason string `json:"reason,omitempty"`
}

func (r LifecycleRequest) Prepare(tenant, subject string) (HostAction, error) {
	if err := ValidLifecycleAction(r.Action); err != nil {
		return HostAction{}, err
	}
	return LifecycleAction(tenant, r.Action, r.Reason), nil
}

type SupportAnswer struct {
	Read   string `json:"read"`
	Answer any    `json:"answer,omitempty"`
	Error  string `json:"error,omitempty"`
}

type SupportOpenRequest struct {
	Member  string `json:"member"`
	Reason  string `json:"reason"`
	Minutes int    `json:"minutes"`
}

func (r SupportOpenRequest) Prepare(tenant, subject string, now time.Time) (HostAction, string, error) {
	if err := ValidSupportSession(r.Member, r.Reason, subject, r.Minutes, now); err != nil {
		return HostAction{}, "", err
	}
	action := SupportOpenAction(r)
	id, err := SupportGrantID(tenant, subject, action, now)
	return action, id, err
}

type MigrationRequest struct {
	From        string   `json:"from"`
	Types       []string `json:"types"`
	SourceGrant string   `json:"sourceGrant"`
	TargetGrant string   `json:"targetGrant"`
}

func (r MigrationRequest) Complete() bool { return r.SourceGrant != "" && r.TargetGrant != "" }

func ActiveSupport(grants []protocol.SupportGrant, now time.Time) int {
	n := 0
	for _, g := range grants {
		if g.Expires.After(now) {
			n++
		}
	}
	return n
}

type HostAction struct {
	Name    string
	Request any
	Audit   protocol.AuditEntry
}

func LifecycleAction(tenant, action, reason string) HostAction {
	return HostAction{"lifecycle", struct{ Action, Reason string }{action, reason}, protocol.AuditEntry{Action: "host.lifecycle." + action, Target: tenant + ":" + reason}}
}

func SupportOpenAction(r SupportOpenRequest) HostAction {
	return HostAction{"support.open", struct {
		Member, Reason string
		Minutes        int
	}{r.Member, r.Reason, r.Minutes}, protocol.AuditEntry{Action: "host.support.open", Target: r.Member + ":" + r.Reason}}
}

func SupportUseAction(id string) HostAction {
	return HostAction{"support.use", struct{ ID string }{id}, protocol.AuditEntry{Action: "host.support.use", Target: id}}
}

func MigrationAction(result protocol.MigrationResult) HostAction {
	return HostAction{"migration", result, protocol.AuditEntry{Action: "host.migration", Target: result.Key}}
}

func SupportGrantID(tenant, subject string, action HostAction, now time.Time) (string, error) {
	hash, err := platform.CanonicalDigest([]any{tenant, subject, action.Request, now.UTC()})
	if err != nil {
		return "", err
	}
	return "support:" + strconv.FormatInt(now.UTC().UnixNano(), 36) + ":" + hash[:12], nil
}

func RecordMigration(image *protocol.HostControlImage, result protocol.MigrationResult, member string, now time.Time) {
	image.Migrations = append(image.Migrations, protocol.MigrationManifest{At: now.UTC(), From: result.From, To: result.To, Key: result.Key, Member: member, Types: result.Types})
}

func ApplyTenantTelemetry(view *HostTenantView, status string, waiters int64, heldSec float64, slowSec float64, slowHolder string, summary protocol.ObservationSummary) {
	view.HealthStatus = status
	view.LaneWaiters, view.LaneHeldMillis = waiters, heldSec*1000
	if slowSec > 0 || slowHolder != "" {
		view.SlowHoldMillis, view.SlowHoldHolder = slowSec*1000, slowHolder
	}
	view.Requests, view.Errors = summary.Requests, summary.Errors
	if summary.Requests > 0 {
		view.ErrorRate = float64(summary.Errors) / float64(summary.Requests)
	}
}

type TenantViewSummary struct {
	Started    time.Time
	Failed     int
	Connectors int
	Apps       []string
	Members    int
	Audit      int
	Quarantine string
	DeletedAt  *time.Time
	GraceUntil *time.Time
	Grants     []protocol.SupportGrant
	Now        time.Time
}

func FinishTenantView(view *HostTenantView, sum TenantViewSummary) {
	view.Started, view.FailedWork, view.Connectors = sum.Started, sum.Failed, sum.Connectors
	view.Apps = slices.Clone(sum.Apps)
	if view.Apps == nil {
		view.Apps = []string{}
	}
	slices.Sort(view.Apps)
	view.Members, view.Audit = sum.Members, sum.Audit
	if sum.Quarantine != "" {
		view.Quarantined, view.Fault = true, sum.Quarantine
	}
	view.DeletedAt, view.GraceUntil = sum.DeletedAt, sum.GraceUntil
	view.Support = ActiveSupport(sum.Grants, sum.Now)
}

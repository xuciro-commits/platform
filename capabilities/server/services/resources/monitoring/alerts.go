package monitoring

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	AlertRuleType      = protocol.MonitoringAlertRuleType
	AlertType          = protocol.MonitoringAlertType
	SchemaAlertRuleSet = "monitoring.alertrule.set"
	SchemaAlertSync    = "monitoring.alert.sync"
)

type laneSample struct {
	holder string
	millis float64
	at     time.Time
}

type LaneHoldTracker struct {
	mu       sync.Mutex
	samples  []laneSample
	lastTick time.Time
}

func (l *LaneHoldTracker) AllowBackgroundTick(now time.Time, interval time.Duration) bool {
	if l == nil {
		return true
	}
	t := now.UTC()
	if t.IsZero() {
		t = time.Now().UTC()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.lastTick.IsZero() && t.Sub(l.lastTick) >= 0 && t.Sub(l.lastTick) < interval {
		return false
	}
	l.lastTick = t
	return true
}

func (l *LaneHoldTracker) Record(holder string, held time.Duration, at time.Time) {
	if l == nil || held <= 0 {
		return
	}
	if holder == "host.Tenant.initializeResources" || holder == "kernel.Sequence.ReplayEntries" || strings.Contains(holder, "monitoring.alert.") {
		return
	}
	ms := float64(held) / float64(time.Millisecond)
	if ms < 1 {
		return
	}
	if at.IsZero() {
		at = time.Now().UTC()
	} else {
		at = at.UTC()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := at.Add(-15 * time.Minute)
	kept := l.samples[:0]
	for _, s := range l.samples {
		if !s.at.Before(cutoff) {
			kept = append(kept, s)
		}
	}
	// At most one peak per second of the retained fifteen-minute window.
	if n := len(kept); n > 0 && kept[n-1].at.Truncate(time.Second).Equal(at.Truncate(time.Second)) {
		if ms > kept[n-1].millis {
			kept[n-1] = laneSample{holder: holder, millis: ms, at: at}
		}
	} else {
		kept = append(kept, laneSample{holder: holder, millis: ms, at: at})
	}
	if len(kept) > 901 {
		kept = kept[len(kept)-901:]
	}
	l.samples = kept
}

func (l *LaneHoldTracker) MaxSince(since, until time.Time) (float64, string) {
	if l == nil {
		return 0, ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	var maxMs float64
	var maxHolder string
	for _, s := range l.samples {
		if !s.at.Before(since) && !s.at.After(until) && s.millis > maxMs {
			maxMs = s.millis
			maxHolder = s.holder
		}
	}
	return maxMs, maxHolder
}

func DiskUsage(path string) (freeBytes int64, totalBytes int64, freePercent float64) {
	if strings.TrimSpace(path) == "" {
		path = "."
	}
	avail, total, ok := diskBytes(path)
	if !ok || total == 0 {
		return 0, 0, 100
	}
	pct := math.Round((float64(avail)/float64(total))*1000) / 10
	return int64(avail), int64(total), pct
}

func DefaultAlertRules() []protocol.AlertRule {
	return []protocol.AlertRule{
		{Record: platform.Record{ID: "lane-hold"}, Kind: "lane_hold", Title: "Lane hold exceeded threshold", Threshold: 10, Unit: "ms", WindowSeconds: 60, Enabled: true},
		{Record: platform.Record{ID: "error-rate"}, Kind: "error_rate", Title: "Request error rate exceeded threshold", Threshold: 5, Unit: "percent", WindowSeconds: 300, Enabled: true},
		{Record: platform.Record{ID: "backup-failed"}, Kind: "backup_failed", Title: "Workspace backup failed", Threshold: 1, Unit: "status", WindowSeconds: 0, Enabled: true},
		{Record: platform.Record{ID: "disk-free"}, Kind: "disk_free", Title: "Host disk free space below threshold", Threshold: 10, Unit: "percent", WindowSeconds: 0, Enabled: true},
	}
}

func CurrentAlertRules(store *records.Store) []protocol.AlertRule {
	defaults := DefaultAlertRules()
	if store == nil {
		return defaults
	}
	saved := map[string]protocol.AlertRule{}
	for _, row := range records.RowsOf[protocol.AlertRule](store, AlertRuleType) {
		if !row.Archived && row.ID != "" {
			saved[row.ID] = row
		}
	}
	out := make([]protocol.AlertRule, 0, len(defaults)+len(saved))
	seen := map[string]bool{}
	for _, def := range defaults {
		if override, ok := saved[def.ID]; ok {
			merged := override
			merged.Kind = cmp.Or(override.Kind, def.Kind)
			merged.Title = cmp.Or(override.Title, def.Title)
			merged.Unit = cmp.Or(override.Unit, def.Unit)
			out = append(out, merged)
		} else {
			out = append(out, def)
		}
		seen[def.ID] = true
	}
	for id, extra := range saved {
		if !seen[id] {
			out = append(out, extra)
		}
	}
	slices.SortFunc(out, func(a, b protocol.AlertRule) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func CurrentOperationalAlerts(tenant string, store *records.Store) []protocol.OperationalAlert {
	if store == nil {
		return []protocol.OperationalAlert{}
	}
	var out []protocol.OperationalAlert
	for _, row := range records.RowsOf[protocol.WorkspaceAlert](store, AlertType) {
		if row.Archived || row.State != "open" {
			continue
		}
		out = append(out, protocol.OperationalAlert{
			ID:        row.ID,
			Tenant:    tenant,
			Kind:      row.Kind,
			Severity:  row.Severity,
			Title:     row.Title,
			Message:   row.Message,
			Value:     row.Value,
			Threshold: row.Threshold,
			Unit:      row.Unit,
			OpenedAt:  row.OpenedAt,
		})
	}
	slices.SortFunc(out, func(a, b protocol.OperationalAlert) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func AsMonitoringAlerts(alerts []protocol.OperationalAlert) []MonitoringAlert {
	out := make([]MonitoringAlert, 0, len(alerts))
	for _, a := range alerts {
		out = append(out, MonitoringAlert{
			ID:        "ops:" + a.ID,
			Source:    "incident",
			Kind:      a.Kind,
			Severity:  a.Severity,
			State:     "open",
			Title:     a.Title,
			Object:    AlertType + "/" + a.ID,
			Repeat:    false,
			Message:   a.Message,
			Role:      "platform:admin",
			Value:     a.Value,
			Threshold: a.Threshold,
			Unit:      a.Unit,
			OpenedAt:  a.OpenedAt,
		})
	}
	return out
}

type AlertSignals struct {
	Tenant            string
	Now               time.Time
	CurrentHeldMillis float64
	CurrentHolder     string
	Tracker           *LaneHoldTracker
	Summarize         func(from, to time.Time) (protocol.ObservationSummary, error)
	Backup            *protocol.BackupStatus
	DiskFreePercent   float64
	DiskFreeBytes     int64
}

type evaluatedAlert struct {
	RuleID    string
	Kind      string
	Severity  string
	Title     string
	Message   string
	Value     float64
	Threshold float64
	Unit      string
}

func EvaluateAlertRules(rules []protocol.AlertRule, sig AlertSignals) map[string]evaluatedAlert {
	now := sig.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	fired := map[string]evaluatedAlert{}
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		switch rule.Kind {
		case "lane_hold":
			win := time.Duration(cmp.Or(rule.WindowSeconds, 60)) * time.Second
			maxMs, holder := sig.CurrentHeldMillis, sig.CurrentHolder
			if sig.Tracker != nil {
				if recentMs, recentHolder := sig.Tracker.MaxSince(now.Add(-win), now); recentMs > maxMs {
					maxMs, holder = recentMs, recentHolder
				}
			}
			if maxMs > rule.Threshold {
				val := math.Round(maxMs*10) / 10
				msg := fmt.Sprintf("Tenant %s lane held %.1f ms (threshold %.1f ms)", sig.Tenant, val, rule.Threshold)
				if holder != "" {
					msg += " by " + holder
				}
				fired[rule.ID] = evaluatedAlert{RuleID: rule.ID, Kind: rule.Kind, Severity: "warning", Title: rule.Title, Message: msg, Value: val, Threshold: rule.Threshold, Unit: "ms"}
			}
		case "error_rate":
			if sig.Summarize == nil {
				continue
			}
			win := time.Duration(cmp.Or(rule.WindowSeconds, 300)) * time.Second
			summary, err := sig.Summarize(now.Add(-win), now)
			if err != nil || summary.Requests <= 0 || summary.Errors <= 0 {
				continue
			}
			ratePct := math.Round((float64(summary.Errors)/float64(summary.Requests))*1000) / 10
			if ratePct >= rule.Threshold {
				msg := fmt.Sprintf("Tenant %s error rate %.1f%% (%d/%d requests) exceeded %.1f%%", sig.Tenant, ratePct, summary.Errors, summary.Requests, rule.Threshold)
				fired[rule.ID] = evaluatedAlert{RuleID: rule.ID, Kind: rule.Kind, Severity: "warning", Title: rule.Title, Message: msg, Value: ratePct, Threshold: rule.Threshold, Unit: "percent"}
			}
		case "backup_failed":
			if sig.Backup != nil && sig.Backup.Status == "failed" {
				msg := fmt.Sprintf("Tenant %s backup failed", sig.Tenant)
				if sig.Backup.Error != "" {
					msg += ": " + sig.Backup.Error
				}
				fired[rule.ID] = evaluatedAlert{RuleID: rule.ID, Kind: rule.Kind, Severity: "critical", Title: rule.Title, Message: msg, Value: 1, Threshold: 1, Unit: "status"}
			}
		case "disk_free":
			if sig.DiskFreePercent > 0 && sig.DiskFreePercent < rule.Threshold {
				msg := fmt.Sprintf("Host disk free space %.1f%% is below %.1f%% threshold", sig.DiskFreePercent, rule.Threshold)
				fired[rule.ID] = evaluatedAlert{RuleID: rule.ID, Kind: rule.Kind, Severity: "critical", Title: rule.Title, Message: msg, Value: sig.DiskFreePercent, Threshold: rule.Threshold, Unit: "percent"}
			}
		}
	}
	return fired
}

func ReconcileAlertSubmissions(tenant string, store *records.Store, sig AlertSignals, adminsFn func() []string) (platform.Member, []*pb.Submission) {
	caller := platform.Member{ID: "app:" + ID, Tenant: tenant}
	if store == nil {
		return caller, nil
	}
	now := sig.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	rules := CurrentAlertRules(store)
	ruleByID := map[string]protocol.AlertRule{}
	for _, r := range rules {
		ruleByID[r.ID] = r
	}
	fired := EvaluateAlertRules(rules, sig)

	existing := map[string]protocol.WorkspaceAlert{}
	for _, row := range records.RowsOf[protocol.WorkspaceAlert](store, AlertType) {
		existing[row.ID] = row
	}

	var subs []*pb.Submission
	for id, ev := range fired {
		cur, ok := existing[id]
		if ok && !cur.Archived && cur.State == "open" && cur.Threshold == ev.Threshold && cur.Severity == ev.Severity {
			continue
		}
		noticeKey := fmt.Sprintf("alert:%s:%s:%d", tenant, id, now.UnixNano())
		if ok && !cur.Archived && cur.State == "open" && cur.NoticeKey != "" {
			noticeKey = cur.NoticeKey
		}
		channel := strings.TrimSpace(ruleByID[id].Channel)
		msgID := ""
		wasOpen := ok && !cur.Archived && cur.State == "open"
		if wasOpen && cur.MessageID != "" {
			msgID = cur.MessageID
			channel = cmp.Or(channel, cur.Channel)
		} else if channel != "" {
			msgID = fmt.Sprintf("msg-alert-%s-%d", id, now.UnixNano())
		}
		payload := map[string]any{
			"kind":      ev.Kind,
			"severity":  ev.Severity,
			"state":     "open",
			"title":     ev.Title,
			"message":   ev.Message,
			"value":     ev.Value,
			"threshold": ev.Threshold,
			"unit":      ev.Unit,
			"channel":   channel,
			"messageId": msgID,
			"noticeKey": noticeKey,
			"admins":    adminsFn(),
		}
		subs = append(subs, &pb.Submission{
			TenantId:       tenant,
			PrincipalId:    caller.ID,
			Authority:      ID,
			IdempotencyKey: fmt.Sprintf("alert-sync:%s:%s:%d", tenant, id, now.UnixNano()),
			Target:         &pb.EntityRef{Type: AlertType, Id: id},
			Schema:         &pb.SchemaRef{Name: SchemaAlertSync, Version: 1},
			Payload:        platform.Raw(payload),
		})
		if channel != "" && !wasOpen && msgID != "" {
			subs = append(subs, &pb.Submission{
				TenantId:       tenant,
				PrincipalId:    caller.ID,
				Authority:      protocol.WorkApp,
				IdempotencyKey: fmt.Sprintf("alert-msg-open:%s:%s:%d", tenant, id, now.UnixNano()),
				Target:         &pb.EntityRef{Type: protocol.WorkMessageType, Id: msgID},
				Schema:         &pb.SchemaRef{Name: protocol.SchemaMessagePost, Version: 1},
				Payload: platform.Raw(map[string]any{
					"channel":       channel,
					"kind":          "system",
					"body":          fmt.Sprintf("[%s] %s — %s", strings.ToUpper(ev.Severity), ev.Title, ev.Message),
					"refs":          []string{AlertType + "/" + id},
					"clientBatchId": "alert-open:" + noticeKey,
				}),
			})
		}
	}
	for id, cur := range existing {
		if cur.Archived || cur.State != "open" {
			continue
		}
		if _, stillFired := fired[id]; stillFired {
			continue
		}
		// A brief quiet sample must not close a lane incident and immediately create
		// another notice. Disabled rules still resolve immediately.
		if cur.Kind == "lane_hold" {
			ruleIndex := slices.IndexFunc(rules, func(r protocol.AlertRule) bool { return r.ID == id && r.Enabled })
			if ruleIndex >= 0 {
				quiet := max(2*time.Minute, time.Duration(rules[ruleIndex].WindowSeconds)*time.Second)
				recent, _ := sig.Tracker.MaxSince(now.Add(-quiet), now)
				if now.Sub(cur.OpenedAt) < quiet || recent > rules[ruleIndex].Threshold {
					continue
				}
			}
		}
		resolveKey := fmt.Sprintf("alert-resolve:%s:%s:%d", tenant, id, now.UnixNano())
		channel := cmp.Or(strings.TrimSpace(cur.Channel), strings.TrimSpace(ruleByID[id].Channel))
		payload := map[string]any{
			"kind":      cur.Kind,
			"severity":  cur.Severity,
			"state":     "resolved",
			"title":     cur.Title,
			"message":   cur.Message,
			"value":     cur.Value,
			"threshold": cur.Threshold,
			"unit":      cur.Unit,
			"channel":   channel,
			"messageId": cur.MessageID,
			"noticeKey": cur.NoticeKey,
		}
		subs = append(subs, &pb.Submission{
			TenantId:       tenant,
			PrincipalId:    caller.ID,
			Authority:      ID,
			IdempotencyKey: resolveKey,
			Target:         &pb.EntityRef{Type: AlertType, Id: id},
			Schema:         &pb.SchemaRef{Name: SchemaAlertSync, Version: 1},
			Payload:        platform.Raw(payload),
		})
		if channel != "" {
			replyMsgID := fmt.Sprintf("msg-alert-resolved-%s-%d", id, now.UnixNano())
			msgPayload := map[string]any{
				"channel":       channel,
				"kind":          "system",
				"body":          fmt.Sprintf("Resolved: %s", cur.Title),
				"refs":          []string{AlertType + "/" + id},
				"clientBatchId": "alert-resolved:" + resolveKey,
			}
			if cur.MessageID != "" {
				msgPayload["threadRoot"] = cur.MessageID
			}
			subs = append(subs, &pb.Submission{
				TenantId:       tenant,
				PrincipalId:    caller.ID,
				Authority:      protocol.WorkApp,
				IdempotencyKey: fmt.Sprintf("alert-msg-resolved:%s:%s:%d", tenant, id, now.UnixNano()),
				Target:         &pb.EntityRef{Type: protocol.WorkMessageType, Id: replyMsgID},
				Schema:         &pb.SchemaRef{Name: protocol.SchemaMessagePost, Version: 1},
				Payload:        platform.Raw(msgPayload),
			})
		}
	}
	return caller, subs
}

func PrepareHostAlertRule(tenant, subject string, store *records.Store, req protocol.AlertRuleRequest, now time.Time) (platform.Member, *pb.Submission, protocol.AuditEntry, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return platform.Member{}, nil, protocol.AuditEntry{}, fmt.Errorf("alert rule id is required")
	}
	rules := CurrentAlertRules(store)
	idx := slices.IndexFunc(rules, func(r protocol.AlertRule) bool { return r.ID == id })
	if idx < 0 {
		return platform.Member{}, nil, protocol.AuditEntry{}, fmt.Errorf("unknown alert rule %q", id)
	}
	rule := rules[idx]
	if req.Threshold != nil {
		if *req.Threshold < 0 {
			return platform.Member{}, nil, protocol.AuditEntry{}, fmt.Errorf("alert rule threshold must be nonnegative")
		}
		rule.Threshold = *req.Threshold
	}
	if req.WindowSeconds != nil {
		if *req.WindowSeconds < 0 {
			return platform.Member{}, nil, protocol.AuditEntry{}, fmt.Errorf("alert rule windowSeconds must be nonnegative")
		}
		rule.WindowSeconds = *req.WindowSeconds
	}
	if req.Channel != nil {
		rule.Channel = strings.TrimSpace(*req.Channel)
	}
	if req.Enabled != nil {
		rule.Enabled = *req.Enabled
	}
	actor := "host:" + subject
	caller := platform.Member{ID: "app:" + ID, Tenant: tenant}
	digest, _ := protocol.CanonicalDigest([]any{tenant, actor, rule.ID, rule.Threshold, rule.WindowSeconds, rule.Channel, rule.Enabled, req.Reason, now.UTC().UnixNano()})
	if len(digest) > 24 {
		digest = digest[:24]
	}
	sub := &pb.Submission{
		TenantId:       tenant,
		PrincipalId:    caller.ID,
		Authority:      ID,
		IdempotencyKey: "host-alertrule:" + digest,
		Target:         &pb.EntityRef{Type: AlertRuleType, Id: rule.ID},
		Schema:         &pb.SchemaRef{Name: SchemaAlertRuleSet, Version: 1},
		Payload: platform.Raw(map[string]any{
			"kind":          rule.Kind,
			"title":         rule.Title,
			"threshold":     rule.Threshold,
			"unit":          rule.Unit,
			"windowSeconds": rule.WindowSeconds,
			"channel":       rule.Channel,
			"enabled":       rule.Enabled,
		}),
	}
	target := tenant + ":" + rule.ID
	if req.Reason != "" {
		target += ":" + req.Reason
	}
	audit := protocol.AuditEntry{At: now.UTC(), Member: actor, App: "platform", Action: "host.alertrule.set", Target: target}
	return caller, sub, audit, nil
}

func (m *Monitoring) decideAlertRule(c platform.Caller, s *pb.Submission) (func(*pb.ChangeRecord), *platform.Error) {
	if !c.Automation && !c.Replaying && !c.Member.Holds("platform", "admin") {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	id := strings.TrimSpace(s.GetTarget().GetId())
	if id == "" {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	var payload struct {
		Kind          string  `json:"kind"`
		Title         string  `json:"title"`
		Threshold     float64 `json:"threshold"`
		Unit          string  `json:"unit"`
		WindowSeconds int     `json:"windowSeconds"`
		Channel       string  `json:"channel"`
		Enabled       bool    `json:"enabled"`
	}
	if json.Unmarshal(s.GetPayload(), &payload) != nil || payload.Threshold < 0 || payload.WindowSeconds < 0 || payload.Kind == "" {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	current, _ := platform.Get[protocol.AlertRule](c, id)
	next := protocol.AlertRule{
		Record:        current.Record,
		Kind:          payload.Kind,
		Title:         cmp.Or(strings.TrimSpace(payload.Title), id),
		Threshold:     payload.Threshold,
		Unit:          payload.Unit,
		WindowSeconds: payload.WindowSeconds,
		Channel:       strings.TrimSpace(payload.Channel),
		Enabled:       payload.Enabled,
	}
	next.ID = id
	next.Archived = false
	if err := c.Check(next); err != nil {
		return nil, err
	}
	return func(r *pb.ChangeRecord) { c.Put(r, next) }, nil
}

func (m *Monitoring) decideAlertSync(c platform.Caller, s *pb.Submission, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	if !c.Automation && !c.Replaying {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	id := strings.TrimSpace(s.GetTarget().GetId())
	if id == "" {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	var payload struct {
		Kind      string   `json:"kind"`
		Severity  string   `json:"severity"`
		State     string   `json:"state"`
		Title     string   `json:"title"`
		Message   string   `json:"message"`
		Value     float64  `json:"value"`
		Threshold float64  `json:"threshold"`
		Unit      string   `json:"unit"`
		Channel   string   `json:"channel"`
		MessageID string   `json:"messageId"`
		NoticeKey string   `json:"noticeKey"`
		Admins    []string `json:"admins"`
	}
	if json.Unmarshal(s.GetPayload(), &payload) != nil || (payload.State != "open" && payload.State != "resolved") {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	current, exists := platform.Get[protocol.WorkspaceAlert](c, id)
	next := protocol.WorkspaceAlert{
		Record:    current.Record,
		Kind:      cmp.Or(payload.Kind, current.Kind),
		Severity:  cmp.Or(payload.Severity, current.Severity),
		State:     payload.State,
		Title:     cmp.Or(payload.Title, current.Title),
		Message:   cmp.Or(payload.Message, current.Message),
		Value:     payload.Value,
		Threshold: payload.Threshold,
		Unit:      cmp.Or(payload.Unit, current.Unit),
		Channel:   cmp.Or(strings.TrimSpace(payload.Channel), current.Channel),
		MessageID: cmp.Or(strings.TrimSpace(payload.MessageID), current.MessageID),
		NoticeKey: cmp.Or(payload.NoticeKey, current.NoticeKey),
		OpenedAt:  current.OpenedAt,
	}
	next.ID = id
	if payload.State == "open" {
		next.OpenedAt = now.UTC()
		next.ResolvedAt = nil
		next.Archived = false
	} else {
		if !exists || next.OpenedAt.IsZero() {
			next.OpenedAt = now.UTC()
		}
		resolved := now.UTC()
		next.ResolvedAt = &resolved
		next.Archived = true
	}
	if err := c.Check(next); err != nil {
		return nil, err
	}
	return func(r *pb.ChangeRecord) {
		c.Put(r, next)
		wasOpen := exists && !current.Archived && current.State == "open"
		if payload.State == "open" && !wasOpen && len(payload.Admins) > 0 && next.NoticeKey != "" {
			recipients := make([]platform.Recipient, 0, len(payload.Admins))
			for _, admin := range payload.Admins {
				if admin != "" {
					recipients = append(recipients, platform.Recipient{Member: admin})
				}
			}
			if len(recipients) > 0 {
				c.Notify(platform.Notification{
					Category: protocol.NotificationSystem,
					Title:    next.Title,
					Body:     next.Message,
					Ref:      AlertType + "/" + next.ID,
					Key:      next.NoticeKey,
				}, now, recipients...)
			}
		} else if payload.State == "resolved" && next.NoticeKey != "" {
			platform.MarkSeen(c, next.NoticeKey)
		}
	}, nil
}

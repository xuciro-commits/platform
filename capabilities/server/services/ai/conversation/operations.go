package conversation

import (
	"cmp"
	"encoding/json"
	"math"
	"net/http"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/ai/gateway"
	"slices"
	"strings"
	"time"
)

const (
	maxOperationsAttentionItems = 16
	maxOperationsSummaryItems   = 30
)

var canonicalOperationChannels = []string{
	"voice",
	"webchat",
	BridgeWeCom,
	BridgeFeishu,
	BridgeDingTalk,
	BridgeWebhook,
	"messages",
}

type ChannelOperationsMetric struct {
	ChannelKind         string  `json:"channelKind"`
	BridgeEnabled       bool    `json:"bridgeEnabled"`
	TotalSessions       int     `json:"totalSessions"`
	ActiveSessions      int     `json:"activeSessions"`
	ClosedSessions      int     `json:"closedSessions"`
	PendingHandoffCount int     `json:"pendingHandoffCount"`
	RespondedSessions   int     `json:"respondedSessions"`
	AvgPickupMs         int64   `json:"avgPickupMs"`
	P95PickupMs         int64   `json:"p95PickupMs"`
	AIResolvedCount     int     `json:"aiResolvedCount"`
	AIResolutionRate    float64 `json:"aiResolutionRate"`
	HumanTakeoverCount  int     `json:"humanTakeoverCount"`
	HumanTakeoverRate   float64 `json:"humanTakeoverRate"`
	OutboundCount       int64   `json:"outboundCount,omitempty"`
	OutboundFailedCount int     `json:"outboundFailedCount,omitempty"`
}

type ActiveConversationItem struct {
	SessionID           string    `json:"sessionId"`
	ChannelKind         string    `json:"channelKind"`
	ChannelID           string    `json:"channelId,omitempty"`
	Counterparty        string    `json:"counterparty,omitempty"`
	Controller          string    `json:"controller"`
	PendingConfirmCount int       `json:"pendingConfirmCount,omitempty"`
	HandoffBrief        string    `json:"handoffBrief,omitempty"`
	LastUtterance       string    `json:"lastUtterance,omitempty"`
	Refs                []string  `json:"refs,omitempty"`
	StartedAt           time.Time `json:"startedAt"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

type ArchivedConversationItem struct {
	SessionID      string    `json:"sessionId"`
	ChannelKind    string    `json:"channelKind"`
	ChannelID      string    `json:"channelId,omitempty"`
	Counterparty   string    `json:"counterparty,omitempty"`
	ResolutionMode string    `json:"resolutionMode"`
	PickupMs       int64     `json:"pickupMs"`
	HasPickup      bool      `json:"hasPickup,omitempty"`
	DurationMs     int64     `json:"durationMs"`
	TurnCount      int       `json:"turnCount"`
	Summary        string    `json:"summary"`
	SummaryRefs    []string  `json:"summaryRefs,omitempty"`
	StartedAt      time.Time `json:"startedAt"`
	ClosedAt       time.Time `json:"closedAt"`
}

type ConversationOperationsView struct {
	Tenant                 string                     `json:"tenant"`
	Window                 string                     `json:"window"`
	ChannelFilter          string                     `json:"channelFilter,omitempty"`
	GeneratedAt            time.Time                  `json:"generatedAt"`
	TotalSessions          int                        `json:"totalSessions"`
	ActiveSessions         int                        `json:"activeSessions"`
	ClosedSessions         int                        `json:"closedSessions"`
	PendingHandoffCount    int                        `json:"pendingHandoffCount"`
	PendingConfirmCount    int                        `json:"pendingConfirmCount"`
	RespondedSessions      int                        `json:"respondedSessions"`
	AvgPickupMs            int64                      `json:"avgPickupMs"`
	P95PickupMs            int64                      `json:"p95PickupMs"`
	AIResolvedCount        int                        `json:"aiResolvedCount"`
	AIResolutionRate       float64                    `json:"aiResolutionRate"`
	HumanTakeoverCount     int                        `json:"humanTakeoverCount"`
	HumanTakeoverRate      float64                    `json:"humanTakeoverRate"`
	HydratedCount          int                        `json:"hydratedCount"`
	KnowledgeAssistedCount int                        `json:"knowledgeAssistedCount"`
	Channels               []ChannelOperationsMetric  `json:"channels"`
	AttentionQueue         []ActiveConversationItem   `json:"attentionQueue,omitempty"`
	RecentSummaries        []ArchivedConversationItem `json:"recentSummaries,omitempty"`
}

func normalizeSessionViewMetrics(v *ConversationView) {
	if v == nil {
		return
	}
	if strings.TrimSpace(v.ChannelKind) == "" {
		kind, chID := inferChannelBinding(v.ID)
		v.ChannelKind = kind
		if v.ChannelID == "" {
			v.ChannelID = chID
		}
	}
	if v.StartedAt.IsZero() {
		var earliest time.Time
		note := func(ts time.Time) {
			if !ts.IsZero() && (earliest.IsZero() || ts.Before(earliest)) {
				earliest = ts
			}
		}
		if v.FirstInboundAt != nil {
			note(*v.FirstInboundAt)
		}
		for _, u := range v.Utterances {
			note(u.At)
		}
		for _, t := range v.Tasks {
			note(t.StartedAt)
		}
		if v.ClosedAt != nil {
			note(*v.ClosedAt)
		}
		note(v.UpdatedAt)
		v.StartedAt = earliest
	}

	if v.Controller == "handoff" || (v.Controller == "human" && v.ChannelKind != "messages" && v.ChannelKind != "voice") {
		v.HumanTakeover = true
	}
	if v.ChannelKind == "voice" && v.Controller == "human" && strings.TrimSpace(v.HandoffBrief) != "" {
		v.HumanTakeover = true
	}

	if v.ChannelKind == "messages" {
		for _, u := range v.Utterances {
			if u.At.IsZero() || strings.TrimSpace(u.Text) == "" {
				continue
			}
			if u.Role == "human" && v.FirstInboundAt == nil {
				ts := u.At
				v.FirstInboundAt = &ts
			} else if u.Role == "ai" && v.FirstInboundAt != nil && v.FirstReplyAt == nil {
				ts := clampNotBefore(u.At, *v.FirstInboundAt)
				v.FirstReplyAt = &ts
			}
		}
		return
	}

	if v.ChannelKind == "voice" && v.FirstInboundAt == nil {
		for _, t := range v.Tasks {
			if t.Kind == "hydrate" && !t.StartedAt.IsZero() {
				ts := t.StartedAt
				v.FirstInboundAt = &ts
				break
			}
		}
	}

	for _, u := range v.Utterances {
		if u.Role == "human" {
			v.HumanTakeover = true
		}
		if u.At.IsZero() || strings.TrimSpace(u.Text) == "" {
			continue
		}
		switch u.Role {
		case "customer":
			if v.FirstInboundAt == nil {
				ts := u.At
				v.FirstInboundAt = &ts
			}
		case "human":
			if v.FirstInboundAt != nil && v.FirstReplyAt == nil {
				ts := clampNotBefore(u.At, *v.FirstInboundAt)
				v.FirstReplyAt = &ts
			}
		case "ai":
			if v.FirstInboundAt != nil && v.FirstReplyAt == nil {
				ts := clampNotBefore(u.At, *v.FirstInboundAt)
				v.FirstReplyAt = &ts
			}
		}
	}
	if v.FirstInboundAt != nil && v.FirstReplyAt != nil && !v.FirstReplyAt.After(*v.FirstInboundAt) {
		for _, t := range v.Tasks {
			if t.Status == "done" && t.UpdatedAt.After(*v.FirstInboundAt) {
				ts := t.UpdatedAt
				v.FirstReplyAt = &ts
				break
			}
		}
	}
}

func normalizeWindowParam(raw string, now time.Time) (string, time.Time) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "24h":
		return "24h", now.Add(-24 * time.Hour)
	case "30d":
		return "30d", now.Add(-30 * 24 * time.Hour)
	case "all":
		return "all", time.Time{}
	default:
		return "7d", now.Add(-7 * 24 * time.Hour)
	}
}

func normalizeChannelFilter(raw string) string {
	clean := strings.ToLower(strings.TrimSpace(raw))
	if clean == "" || clean == "all" {
		return ""
	}
	if slices.Contains(canonicalOperationChannels, clean) {
		return clean
	}
	return ""
}

func sessionActivityAt(v ConversationView) time.Time {
	best := v.UpdatedAt
	if v.ClosedAt != nil && v.ClosedAt.After(best) {
		best = *v.ClosedAt
	}
	if v.StartedAt.After(best) {
		best = v.StartedAt
	}
	return best
}

func sessionPickupMs(v ConversationView) (int64, bool) {
	if v.FirstInboundAt == nil || v.FirstReplyAt == nil {
		return 0, false
	}
	ms := v.FirstReplyAt.Sub(*v.FirstInboundAt).Milliseconds()
	if ms <= 0 {
		return 0, false
	}
	return ms, true
}

func isIdleGreetingShell(v ConversationView) bool {
	if v.Closed || len(v.Tasks) > 0 || strings.TrimSpace(v.Counterparty) != "" {
		return false
	}
	return !slices.ContainsFunc(v.Utterances, func(u Utterance) bool {
		return u.Role != "ai" && strings.TrimSpace(u.Text) != ""
	})
}

func isSessionHumanTakeover(v ConversationView) bool {
	if v.HumanTakeover || v.Controller == "handoff" {
		return true
	}
	if v.ChannelKind != "messages" && v.ChannelKind != "voice" && v.Controller == "human" {
		return true
	}
	return false
}

func collectSessionRefs(v ConversationView, readableTypes map[string]bool) []string {
	var out []string
	allow := func(ref string) bool {
		if readableTypes == nil {
			return true
		}
		typ, _, ok := strings.Cut(ref, "/")
		return ok && readableTypes[typ]
	}
	add := func(raw string) {
		clean := strings.TrimSpace(raw)
		if clean == "" || !strings.Contains(clean, "/") || slices.Contains(out, clean) || !allow(clean) {
			return
		}
		if len(out) < 8 {
			out = append(out, clean)
		}
	}
	for _, r := range v.SummaryRefs {
		add(r)
	}
	if v.SubjectRef != "" {
		add(v.SubjectRef)
	}
	for _, t := range v.Tasks {
		for _, r := range t.Refs {
			add(r)
		}
	}
	return out
}

func hasKnowledgeReference(v ConversationView) bool {
	check := func(ref string) bool {
		typ, _, ok := strings.Cut(strings.TrimSpace(ref), "/")
		return ok && (typ == protocol.KnowledgeDocumentType || typ == platform.FileType)
	}
	if slices.ContainsFunc(v.SummaryRefs, check) {
		return true
	}
	for _, t := range v.Tasks {
		if slices.ContainsFunc(t.Refs, check) {
			return true
		}
	}
	return false
}

func summarizeLatencies(samples []int64) (avg int64, p95 int64) {
	if len(samples) == 0 {
		return 0, 0
	}
	sorted := slices.Clone(samples)
	slices.Sort(sorted)
	var sum int64
	for _, val := range sorted {
		sum += val
	}
	avg = sum / int64(len(sorted))
	idx := int(math.Ceil(float64(len(sorted))*0.95)) - 1
	idx = max(0, min(idx, len(sorted)-1))
	p95 = sorted[idx]
	return avg, p95
}

func roundRate(num, den int) float64 {
	if den <= 0 || num <= 0 {
		return 0
	}
	return math.Round((float64(num)*1000)/float64(den)) / 10
}

func BuildOperationsOverview(
	tenant, windowRaw, channelRaw string,
	sessions []ConversationView,
	bridgeOverview ExternalBridgeOverview,
	readableChannels map[string]bool,
	readableTypes map[string]bool,
	now time.Time,
) ConversationOperationsView {
	win, cutoff := normalizeWindowParam(windowRaw, now)
	chFilter := normalizeChannelFilter(channelRaw)

	bridgeByKind := map[string]ExternalBridgeConfig{}
	for _, b := range bridgeOverview.Bridges {
		bridgeByKind[b.Provider] = b
	}
	failedDeliveries := map[string]int{}
	for _, d := range bridgeOverview.Deliveries {
		if d.Status == "failed" {
			failedDeliveries[d.Provider]++
		}
	}

	type bucket struct {
		metric    ChannelOperationsMetric
		latencies []int64
	}
	buckets := map[string]*bucket{}
	for _, kind := range canonicalOperationChannels {
		enabled := true
		var outCount int64
		if cfg, ok := bridgeByKind[kind]; ok {
			enabled = cfg.Enabled
			outCount = cfg.OutboundCount
		}
		buckets[kind] = &bucket{
			metric: ChannelOperationsMetric{
				ChannelKind:         kind,
				BridgeEnabled:       enabled,
				OutboundCount:       outCount,
				OutboundFailedCount: failedDeliveries[kind],
			},
		}
	}

	out := ConversationOperationsView{
		Tenant:        tenant,
		Window:        win,
		ChannelFilter: chFilter,
		GeneratedAt:   now,
	}

	var scopedLatencies []int64
	var attention []ActiveConversationItem
	var summaries []ArchivedConversationItem

	for _, snap := range sessions {
		normalizeSessionViewMetrics(&snap)
		if isIdleGreetingShell(snap) {
			continue
		}
		if !cutoff.IsZero() && sessionActivityAt(snap).Before(cutoff) {
			continue
		}
		if readableChannels != nil && snap.ChannelID != "" && !readableChannels[snap.ChannelID] {
			continue
		}
		kind := snap.ChannelKind
		if !slices.Contains(canonicalOperationChannels, kind) {
			kind = "voice"
		}
		b := buckets[kind]
		takeover := isSessionHumanTakeover(snap)
		pickupMs, hasPickup := sessionPickupMs(snap)

		b.metric.TotalSessions++
		if snap.Closed {
			b.metric.ClosedSessions++
			if !takeover {
				b.metric.AIResolvedCount++
			}
		} else {
			b.metric.ActiveSessions++
			if snap.Controller == "handoff" {
				b.metric.PendingHandoffCount++
			}
		}
		if takeover {
			b.metric.HumanTakeoverCount++
		}
		if hasPickup {
			b.metric.RespondedSessions++
			b.latencies = append(b.latencies, pickupMs)
		}

		if chFilter != "" && kind != chFilter {
			continue
		}

		pendingConfirms := 0
		for _, tk := range snap.Tasks {
			if tk.Status == "confirmation_required" {
				pendingConfirms++
			}
		}
		out.TotalSessions++
		out.PendingConfirmCount += pendingConfirms
		if snap.Hydrated {
			out.HydratedCount++
		}
		if hasKnowledgeReference(snap) {
			out.KnowledgeAssistedCount++
		}
		if takeover {
			out.HumanTakeoverCount++
		}
		if hasPickup {
			out.RespondedSessions++
			scopedLatencies = append(scopedLatencies, pickupMs)
		}

		refs := collectSessionRefs(snap, readableTypes)
		if snap.Closed {
			out.ClosedSessions++
			if !takeover {
				out.AIResolvedCount++
			}
			closedAt := snap.UpdatedAt
			if snap.ClosedAt != nil && !snap.ClosedAt.IsZero() {
				closedAt = *snap.ClosedAt
			}
			durMs := int64(0)
			if !snap.StartedAt.IsZero() && !closedAt.Before(snap.StartedAt) {
				durMs = closedAt.Sub(snap.StartedAt).Milliseconds()
			}
			resMode := "ai"
			if takeover {
				resMode = "human"
			}
			summaryText := strings.TrimSpace(snap.Summary)
			if summaryText == "" {
				summaryText = fallbackSessionSummary(snap, nil).Summary
			}
			summaries = append(summaries, ArchivedConversationItem{
				SessionID:      snap.ID,
				ChannelKind:    kind,
				ChannelID:      snap.ChannelID,
				Counterparty:   snap.Counterparty,
				ResolutionMode: resMode,
				PickupMs:       pickupMs,
				HasPickup:      hasPickup,
				DurationMs:     durMs,
				TurnCount:      len(snap.Utterances),
				Summary:        summaryText,
				SummaryRefs:    refs,
				StartedAt:      cmp.Or(snap.StartedAt, closedAt),
				ClosedAt:       closedAt,
			})
		} else {
			out.ActiveSessions++
			if snap.Controller == "handoff" {
				out.PendingHandoffCount++
			}
			lastText := ""
			for i := len(snap.Utterances) - 1; i >= 0; i-- {
				if snap.Utterances[i].Role == "customer" && strings.TrimSpace(snap.Utterances[i].Text) != "" {
					lastText = strings.TrimSpace(snap.Utterances[i].Text)
					break
				}
			}
			if lastText == "" {
				for i := len(snap.Utterances) - 1; i >= 0; i-- {
					if clean := strings.TrimSpace(snap.Utterances[i].Text); clean != "" {
						lastText = clean
						break
					}
				}
			}
			brief := strings.TrimSpace(snap.HandoffBrief)
			if strings.Contains(brief, "会话自动备料") {
				brief = lastText
			}
			attention = append(attention, ActiveConversationItem{
				SessionID:           snap.ID,
				ChannelKind:         kind,
				ChannelID:           snap.ChannelID,
				Counterparty:        snap.Counterparty,
				Controller:          snap.Controller,
				PendingConfirmCount: pendingConfirms,
				HandoffBrief:        brief,
				LastUtterance:       lastText,
				Refs:                refs,
				StartedAt:           cmp.Or(snap.StartedAt, snap.UpdatedAt),
				UpdatedAt:           snap.UpdatedAt,
			})
		}
	}

	out.AvgPickupMs, out.P95PickupMs = summarizeLatencies(scopedLatencies)
	out.AIResolutionRate = roundRate(out.AIResolvedCount, out.ClosedSessions)
	out.HumanTakeoverRate = roundRate(out.HumanTakeoverCount, out.TotalSessions)

	out.Channels = make([]ChannelOperationsMetric, 0, len(canonicalOperationChannels))
	for _, kind := range canonicalOperationChannels {
		b := buckets[kind]
		b.metric.AvgPickupMs, b.metric.P95PickupMs = summarizeLatencies(b.latencies)
		b.metric.AIResolutionRate = roundRate(b.metric.AIResolvedCount, b.metric.ClosedSessions)
		b.metric.HumanTakeoverRate = roundRate(b.metric.HumanTakeoverCount, b.metric.TotalSessions)
		out.Channels = append(out.Channels, b.metric)
	}

	slices.SortFunc(attention, func(a, b ActiveConversationItem) int {
		prio := func(it ActiveConversationItem) int {
			if it.Controller == "handoff" {
				return 0
			}
			if it.PendingConfirmCount > 0 {
				return 1
			}
			return 2
		}
		if pa, pb := prio(a), prio(b); pa != pb {
			return pa - pb
		}
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	if len(attention) > maxOperationsAttentionItems {
		attention = attention[:maxOperationsAttentionItems]
	}
	out.AttentionQueue = attention

	slices.SortFunc(summaries, func(a, b ArchivedConversationItem) int {
		return b.ClosedAt.Compare(a.ClosedAt)
	})
	if len(summaries) > maxOperationsSummaryItems {
		summaries = summaries[:maxOperationsSummaryItems]
	}
	out.RecentSummaries = summaries
	return out
}

func resolveMemberOperationsScope(m platform.Member, tools gateway.Tools, now time.Time) (readableChannels map[string]bool, readableTypes map[string]bool) {
	if canManageIMBridges(m) || tools.Host == nil {
		return nil, nil
	}
	readableChannels = map[string]bool{}
	raw, err := tools.Host.QueryModelObjects(m, protocol.ModelObjectQuery{
		Set:   platform.ObjectSet{Object: protocol.WorkChannelType},
		Limit: 250,
	}, now)
	if err == nil && len(raw) > 0 {
		var page struct {
			Records []map[string]any `json:"records"`
		}
		if json.Unmarshal(raw, &page) == nil {
			for _, rec := range page.Records {
				if id, _ := rec["id"].(string); id != "" {
					readableChannels[id] = true
				}
			}
		}
	}
	readableTypes = map[string]bool{
		protocol.KnowledgeDocumentType: true,
		platform.FileType:              true,
	}
	for _, info := range tools.Host.ModelToolCatalog(m).Entities {
		readableTypes[info.Type] = true
	}
	return readableChannels, readableTypes
}

func ServeOperationsOverview(
	w http.ResponseWriter,
	r *http.Request,
	tenant string,
	m platform.Member,
	tools gateway.Tools,
	now time.Time,
	say func(string) string,
	replyErr func(http.ResponseWriter, *platform.Error),
	writeOut func(http.ResponseWriter, int, any),
) {
	if m.Agent || protocol.ReadAICaller(m) != nil {
		replyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, say("Workspace member access is required")))
		return
	}
	readableChannels, readableTypes := resolveMemberOperationsScope(m, tools, now)
	sessions := HubFor(tenant).AllSnapshots()
	if !canManageIMBridges(m) {
		sessions = slices.DeleteFunc(sessions, func(v ConversationView) bool {
			return v.ChannelID == "" && v.HumanMember != "" && v.HumanMember != m.ID
		})
	}
	bridgeOv := ExternalBridgeHubFor(tenant).Overview()
	view := BuildOperationsOverview(
		tenant,
		r.URL.Query().Get("window"),
		r.URL.Query().Get("channel"),
		sessions,
		bridgeOv,
		readableChannels,
		readableTypes,
		now,
	)
	writeOut(w, http.StatusOK, view)
}

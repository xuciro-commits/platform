package conversation

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"maps"
	"platformserver/platform"
	"platformserver/services/ai/gateway"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxSessionsPerTenant = 256
	maxUtterancesKept    = 200
	maxTasksKept         = 40
	maxIngestedIDsKept   = 256
	sessionRetention     = 24 * time.Hour
)

type Utterance struct {
	Seq         int       `json:"seq"`
	Role        string    `json:"role"`
	Speaker     string    `json:"speaker"`
	Text        string    `json:"text"`
	Final       bool      `json:"final"`
	Interrupted bool      `json:"interrupted,omitempty"`
	SpokenChars int       `json:"spokenChars,omitempty"`
	At          time.Time `json:"at"`
}

type TaskConfirmation struct {
	ChangeID string `json:"changeId,omitempty"`
	Status   string `json:"status,omitempty"`
	Link     string `json:"link,omitempty"`
	Error    string `json:"error,omitempty"`
}

type ConversationTask struct {
	ID           string                  `json:"id"`
	Epoch        int64                   `json:"epoch"`
	Supersedes   string                  `json:"supersedes,omitempty"`
	Kind         string                  `json:"kind"`
	Goal         string                  `json:"goal"`
	Status       string                  `json:"status"`
	Progress     string                  `json:"progress,omitempty"`
	Summary      string                  `json:"summary,omitempty"`
	Facts        map[string]any          `json:"facts,omitempty"`
	Refs         []string                `json:"refs,omitempty"`
	PendingWrite *gateway.AssistantWrite `json:"pendingWrite,omitempty"`
	Confirmation *TaskConfirmation       `json:"confirmation,omitempty"`
	StartedAt    time.Time               `json:"startedAt"`
	UpdatedAt    time.Time               `json:"updatedAt"`
}

type ConversationView struct {
	ID             string             `json:"id"`
	ChannelKind    string             `json:"channelKind"`
	ChannelID      string             `json:"channelId,omitempty"`
	ThreadRoot     string             `json:"threadRoot,omitempty"`
	SubjectRef     string             `json:"subjectRef,omitempty"`
	Controller     string             `json:"controller"`
	HumanMember    string             `json:"humanMember,omitempty"`
	Counterparty   string             `json:"counterparty,omitempty"`
	Hydrated       bool               `json:"hydrated,omitempty"`
	HumanTakeover  bool               `json:"humanTakeover,omitempty"`
	StartedAt      time.Time          `json:"startedAt,omitempty"`
	FirstInboundAt *time.Time         `json:"firstInboundAt,omitempty"`
	FirstReplyAt   *time.Time         `json:"firstReplyAt,omitempty"`
	Closed         bool               `json:"closed,omitempty"`
	ClosedAt       *time.Time         `json:"closedAt,omitempty"`
	Summary        string             `json:"summary,omitempty"`
	SummaryRefs    []string           `json:"summaryRefs,omitempty"`
	Epoch          int64              `json:"epoch"`
	HandoffBrief   string             `json:"handoffBrief,omitempty"`
	Utterances     []Utterance        `json:"utterances"`
	Tasks          []ConversationTask `json:"tasks"`
	UpdatedAt      time.Time          `json:"updatedAt"`
}

type ConversationEvent struct {
	Type           string            `json:"type"`
	ConversationID string            `json:"conversationId"`
	Seq            int64             `json:"seq"`
	At             time.Time         `json:"at"`
	Snapshot       *ConversationView `json:"snapshot,omitempty"`
	Utterance      *Utterance        `json:"utterance,omitempty"`
	Task           *ConversationTask `json:"task,omitempty"`
	Controller     string            `json:"controller,omitempty"`
	Previous       string            `json:"previous,omitempty"`
	HandoffBrief   string            `json:"handoffBrief,omitempty"`
	Closed         bool              `json:"closed,omitempty"`
	Summary        string            `json:"summary,omitempty"`
	SummaryRefs    []string          `json:"summaryRefs,omitempty"`
}

type ConversationInput struct {
	Type             string   `json:"type"`
	ChannelKind      string   `json:"channelKind,omitempty"`
	ChannelID        string   `json:"channelId,omitempty"`
	ThreadRoot       string   `json:"threadRoot,omitempty"`
	MessageID        string   `json:"messageId,omitempty"`
	ForceReply       bool     `json:"forceReply,omitempty"`
	SubjectRef       string   `json:"subjectRef,omitempty"`
	Counterparty     string   `json:"counterparty,omitempty"`
	HumanMember      string   `json:"humanMember,omitempty"`
	Role             string   `json:"role,omitempty"`
	Speaker          string   `json:"speaker,omitempty"`
	Text             string   `json:"text,omitempty"`
	UtteranceSeq     int      `json:"utteranceSeq,omitempty"`
	SpokenChars      int      `json:"spokenChars,omitempty"`
	TaskID           string   `json:"taskId,omitempty"`
	Goal             string   `json:"goal,omitempty"`
	TargetController string   `json:"targetController,omitempty"`
	SeedRefs         []string `json:"seedRefs,omitempty"`
}

type heldProposal struct {
	call   platform.ToolCall
	member platform.Member
	title  string
}

type Session struct {
	mu           sync.Mutex
	persistMu    sync.Mutex
	tenant       string
	files        platform.FileStore
	view         ConversationView
	eventSeq     int64
	utteranceSeq int
	cancels      map[string]context.CancelFunc
	superseded   map[string]bool
	proposals    map[string]heldProposal
	ingested     []string
	subs         map[chan ConversationEvent]struct{}
}

type Hub struct {
	mu              sync.Mutex
	tenant          string
	files           platform.FileStore
	inventoryLoaded bool
	sessions        map[string]*Session
	order           []string
}

var tenantHubs struct {
	mu   sync.Mutex
	byID map[string]*Hub
}

func HubFor(tenant string) *Hub {
	tenantHubs.mu.Lock()
	defer tenantHubs.mu.Unlock()
	if tenantHubs.byID == nil {
		tenantHubs.byID = map[string]*Hub{}
	}
	h := tenantHubs.byID[tenant]
	if h == nil {
		h = &Hub{tenant: tenant, sessions: map[string]*Session{}}
		tenantHubs.byID[tenant] = h
	}
	return h
}

func randomID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "-" + base64.RawURLEncoding.EncodeToString(b)
}

func isExternalCustomerChannel(id string) bool {
	return strings.HasPrefix(id, "WEB-") || strings.HasPrefix(id, "EXT-")
}

func inferChannelBinding(id string) (string, string) {
	switch {
	case strings.HasPrefix(id, "WEB-"):
		return "webchat", id
	case strings.HasPrefix(id, "EXT-WECOM-"):
		return BridgeWeCom, id
	case strings.HasPrefix(id, "EXT-FEISHU-"):
		return BridgeFeishu, id
	case strings.HasPrefix(id, "EXT-DINGTALK-"):
		return BridgeDingTalk, id
	case strings.HasPrefix(id, "EXT-"):
		return BridgeWebhook, id
	case strings.HasPrefix(id, "CH-") || strings.HasPrefix(id, "DM-") || strings.HasPrefix(id, "GDM-"):
		return "messages", id
	default:
		return "voice", ""
	}
}

func (h *Hub) Get(id string) *Session {
	clean := strings.TrimSpace(id)
	if clean == "" {
		return nil
	}
	h.mu.Lock()
	if s, ok := h.sessions[clean]; ok {
		h.mu.Unlock()
		return s
	}
	files := h.files
	tenant := h.tenant
	h.mu.Unlock()

	restored := loadPersistedSession(files, tenant, clean)
	if restored == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if existing, ok := h.sessions[clean]; ok {
		return existing
	}
	h.sessions[clean] = restored
	h.order = append(h.order, clean)
	return restored
}

func (h *Hub) GetOrCreate(id string, now time.Time) *Session {
	id = strings.TrimSpace(id)
	h.mu.Lock()
	if s, ok := h.sessions[id]; ok {
		h.mu.Unlock()
		return s
	}
	files := h.files
	tenant := h.tenant
	h.mu.Unlock()

	restored := loadPersistedSession(files, tenant, id)

	h.mu.Lock()
	defer h.mu.Unlock()
	if s, ok := h.sessions[id]; ok {
		return s
	}
	h.pruneLocked(now)
	if restored != nil {
		h.sessions[id] = restored
		h.order = append(h.order, id)
		return restored
	}
	kind, chID := inferChannelBinding(id)
	controller := "human"
	if kind == "webchat" {
		controller = "ai"
	} else if strings.HasPrefix(id, "EXT-") {
		controller = ExternalBridgeHubFor(h.tenant).DefaultControllerForChannel(id)
	}
	s := &Session{
		tenant: h.tenant,
		files:  h.files,
		view: ConversationView{
			ID:          id,
			ChannelKind: kind,
			ChannelID:   chID,
			Controller:  controller,
			StartedAt:   now,
			Utterances:  []Utterance{},
			Tasks:       []ConversationTask{},
			UpdatedAt:   now,
		},
		cancels:    map[string]context.CancelFunc{},
		superseded: map[string]bool{},
		proposals:  map[string]heldProposal{},
		subs:       map[chan ConversationEvent]struct{}{},
	}
	h.sessions[id] = s
	h.order = append(h.order, id)
	return s
}

func (h *Hub) pruneLocked(now time.Time) {
	if len(h.order) < maxSessionsPerTenant {
		return
	}
	kept := h.order[:0]
	for _, id := range h.order {
		s := h.sessions[id]
		if s == nil {
			continue
		}
		s.mu.Lock()
		expired := len(s.subs) == 0 && now.Sub(s.view.UpdatedAt) > sessionRetention
		if expired {
			for _, cancel := range s.cancels {
				cancel()
			}
		}
		s.mu.Unlock()
		if expired {
			delete(h.sessions, id)
		} else {
			kept = append(kept, id)
		}
	}
	for len(kept) >= maxSessionsPerTenant {
		victim := kept[0]
		kept = kept[1:]
		if s := h.sessions[victim]; s != nil {
			s.mu.Lock()
			for _, cancel := range s.cancels {
				cancel()
			}
			s.mu.Unlock()
		}
		delete(h.sessions, victim)
	}
	h.order = kept
}

func (s *Session) Snapshot() ConversationView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cloneViewLocked()
}

func (s *Session) Controller() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.view.Controller
}

func (s *Session) ChannelBinding() (string, string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.view.ChannelKind, s.view.ChannelID, s.view.ThreadRoot
}

func (s *Session) HasIngested(msgID string) bool {
	clean := strings.TrimSpace(msgID)
	if clean == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.ingested, clean)
}

func (s *Session) RememberIngested(msgID string) bool {
	clean := strings.TrimSpace(msgID)
	if clean == "" {
		return true
	}
	s.mu.Lock()
	if slices.Contains(s.ingested, clean) {
		s.mu.Unlock()
		return false
	}
	s.ingested = append(s.ingested, clean)
	if len(s.ingested) > maxIngestedIDsKept {
		s.ingested = s.ingested[len(s.ingested)-maxIngestedIDsKept:]
	}
	s.mu.Unlock()
	s.persist()
	return true
}

func (s *Session) AutoTakeoverFromHandoff(humanMember, humanSpeaker string, now time.Time) bool {
	s.mu.Lock()
	if hm := strings.TrimSpace(humanMember); hm != "" {
		s.view.HumanMember = hm
	}
	if s.view.Controller != "handoff" {
		s.mu.Unlock()
		return false
	}
	prev := s.view.Controller
	s.view.Controller = "human"
	s.view.HumanTakeover = true
	tenant := s.tenant
	channelID := s.view.ChannelID
	s.emitLocked(ConversationEvent{
		Type:         "control.transferred",
		Previous:     prev,
		Controller:   "human",
		HandoffBrief: s.view.HandoffBrief,
	}, now)
	s.mu.Unlock()
	s.persist()
	if tenant != "" && channelID != "" {
		WebChatHubFor(tenant).SyncControl(channelID, "human", humanSpeaker, now)
	}
	return true
}

func (s *Session) MarkHydrated(in ConversationInput, now time.Time) (string, bool) {
	s.mu.Lock()
	s.applyMetadataLocked(in)
	if s.view.StartedAt.IsZero() && !now.IsZero() {
		s.view.StartedAt = now
	}
	if s.view.ChannelKind == "voice" && s.view.FirstInboundAt == nil && !now.IsZero() {
		ts := now
		s.view.FirstInboundAt = &ts
	}
	if tc := strings.ToLower(strings.TrimSpace(in.TargetController)); tc == "ai" || tc == "human" {
		s.view.Controller = tc
	}
	cp := strings.TrimSpace(s.view.Counterparty)
	if s.view.Hydrated || cp == "" {
		s.mu.Unlock()
		return cp, false
	}
	s.view.Hydrated = true
	s.view.UpdatedAt = now
	s.mu.Unlock()
	s.persist()
	return cp, true
}

func (s *Session) MarkClosed(summary string, refs []string, now time.Time) {
	s.mu.Lock()
	closedAt := now
	s.view.Closed = true
	s.view.ClosedAt = &closedAt
	s.view.Summary = strings.TrimSpace(summary)
	s.view.SummaryRefs = slices.Clone(refs)
	s.emitLocked(ConversationEvent{
		Type:        "session.closed",
		Closed:      true,
		Summary:     s.view.Summary,
		SummaryRefs: slices.Clone(refs),
	}, now)
	s.mu.Unlock()
	s.persist()
}

func (s *Session) Reopen(defaultController string, now time.Time) bool {
	s.mu.Lock()
	if !s.view.Closed {
		s.mu.Unlock()
		return false
	}
	s.view.Closed = false
	s.view.ClosedAt = nil
	ctrl := strings.ToLower(strings.TrimSpace(defaultController))
	if ctrl == "ai" || ctrl == "human" {
		s.view.Controller = ctrl
	}
	s.emitLocked(ConversationEvent{
		Type:       "session.reopened",
		Controller: s.view.Controller,
	}, now)
	s.mu.Unlock()
	s.persist()
	return true
}

func (s *Session) cancelActiveTasks(now time.Time) {
	s.mu.Lock()
	changed := false
	for i := range s.view.Tasks {
		t := &s.view.Tasks[i]
		if t.Status == "running" || t.Status == "confirmation_required" {
			s.superseded[t.ID] = true
			if cancel, ok := s.cancels[t.ID]; ok {
				cancel()
				delete(s.cancels, t.ID)
			}
			delete(s.proposals, t.ID)
			t.Status = "cancelled"
			t.PendingWrite = nil
			t.UpdatedAt = now
			cp := *t
			s.emitLocked(ConversationEvent{Type: "task.cancelled", Task: &cp}, now)
			changed = true
		}
	}
	s.mu.Unlock()
	if changed {
		s.persist()
	}
}

func (s *Session) cloneViewLocked() ConversationView {
	cp := s.view
	if s.view.FirstInboundAt != nil {
		t := *s.view.FirstInboundAt
		cp.FirstInboundAt = &t
	}
	if s.view.FirstReplyAt != nil {
		t := *s.view.FirstReplyAt
		cp.FirstReplyAt = &t
	}
	if s.view.ClosedAt != nil {
		t := *s.view.ClosedAt
		cp.ClosedAt = &t
	}
	cp.SummaryRefs = slices.Clone(s.view.SummaryRefs)
	cp.Utterances = slices.Clone(s.view.Utterances)
	cp.Tasks = make([]ConversationTask, len(s.view.Tasks))
	for i, t := range s.view.Tasks {
		tcp := t
		if t.Facts != nil {
			tcp.Facts = maps.Clone(t.Facts)
		}
		tcp.Refs = slices.Clone(t.Refs)
		cp.Tasks[i] = tcp
	}
	return cp
}

func (s *Session) Subscribe() (ConversationView, <-chan ConversationEvent, func()) {
	ch := make(chan ConversationEvent, 48)
	s.mu.Lock()
	snap := s.cloneViewLocked()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	unsub := func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
	return snap, ch, unsub
}

func (s *Session) emitLocked(evt ConversationEvent, now time.Time) {
	s.eventSeq++
	evt.Seq = s.eventSeq
	evt.ConversationID = s.view.ID
	if evt.At.IsZero() {
		evt.At = now
	}
	s.view.UpdatedAt = now
	for ch := range s.subs {
		select {
		case ch <- evt:
		default:
		}
	}
}

func (s *Session) applyMetadataLocked(in ConversationInput) {
	if kind := strings.TrimSpace(in.ChannelKind); kind != "" {
		s.view.ChannelKind = kind
	}
	if chID := strings.TrimSpace(in.ChannelID); chID != "" {
		s.view.ChannelID = chID
	}
	if tr := strings.TrimSpace(in.ThreadRoot); tr != "" {
		s.view.ThreadRoot = tr
	}
	if ref := strings.TrimSpace(in.SubjectRef); ref != "" {
		s.view.SubjectRef = ref
	}
	if cp := strings.TrimSpace(in.Counterparty); cp != "" {
		s.view.Counterparty = cp
	}
	if hm := strings.TrimSpace(in.HumanMember); hm != "" {
		s.view.HumanMember = hm
	}
}

func normalizeRole(role, speaker string) string {
	r := strings.ToLower(strings.TrimSpace(role))
	if r == "customer" || r == "human" || r == "ai" {
		return r
	}
	sp := strings.ToLower(strings.TrimSpace(speaker))
	switch sp {
	case "\u5458\u5de5", "\u5ba2\u670d", "\u5750\u5e2d", "\u6211\u65b9", "agent", "human", "local":
		return "human"
	case "ai", "assistant", "bot":
		return "ai"
	default:
		return "customer"
	}
}

func clampNotBefore(ts, floor time.Time) time.Time {
	if !floor.IsZero() && ts.Before(floor) {
		return floor
	}
	return ts
}

func recordUtteranceMetricsLocked(v *ConversationView, role string, now time.Time) {
	if now.IsZero() {
		return
	}
	if v.StartedAt.IsZero() {
		v.StartedAt = now
	}
	if v.ChannelKind == "messages" {
		if role == "human" {
			if v.FirstInboundAt == nil {
				ts := now
				v.FirstInboundAt = &ts
			}
		} else if role == "ai" && v.FirstInboundAt != nil && v.FirstReplyAt == nil {
			ts := clampNotBefore(now, *v.FirstInboundAt)
			v.FirstReplyAt = &ts
		}
		return
	}
	switch role {
	case "customer":
		if v.FirstInboundAt == nil {
			ts := now
			v.FirstInboundAt = &ts
		}
	case "human":
		v.HumanTakeover = true
		if v.FirstInboundAt == nil {
			ts := now
			v.FirstInboundAt = &ts
		}
		if v.FirstReplyAt == nil {
			ts := clampNotBefore(now, *v.FirstInboundAt)
			v.FirstReplyAt = &ts
		}
	case "ai":
		if v.FirstInboundAt != nil && v.FirstReplyAt == nil {
			ts := clampNotBefore(now, *v.FirstInboundAt)
			v.FirstReplyAt = &ts
		}
	}
}

func (s *Session) AppendUtterance(in ConversationInput, final bool, now time.Time) Utterance {
	s.mu.Lock()
	s.applyMetadataLocked(in)
	text := strings.TrimSpace(in.Text)
	role := normalizeRole(in.Role, in.Speaker)
	if text != "" {
		recordUtteranceMetricsLocked(&s.view, role, now)
	}
	speaker := strings.TrimSpace(in.Speaker)
	if speaker == "" {
		switch role {
		case "human":
			speaker = s.view.HumanMember
			if speaker == "" {
				speaker = "Human"
			}
		case "ai":
			speaker = "AI"
		default:
			speaker = "Customer"
		}
	}
	if !final && len(s.view.Utterances) > 0 {
		last := &s.view.Utterances[len(s.view.Utterances)-1]
		if !last.Final && last.Role == role && last.Speaker == speaker {
			last.Text = text
			last.At = now
			cp := *last
			s.emitLocked(ConversationEvent{Type: "utterance.delta", Utterance: &cp}, now)
			s.mu.Unlock()
			return cp
		}
	}
	if final && len(s.view.Utterances) > 0 {
		last := &s.view.Utterances[len(s.view.Utterances)-1]
		if !last.Final && last.Role == role && last.Speaker == speaker {
			last.Text = text
			last.Final = true
			last.At = now
			cp := *last
			s.emitLocked(ConversationEvent{Type: "utterance.final", Utterance: &cp}, now)
			s.mu.Unlock()
			s.persist()
			return cp
		}
	}
	s.utteranceSeq++
	u := Utterance{
		Seq:     s.utteranceSeq,
		Role:    role,
		Speaker: speaker,
		Text:    text,
		Final:   final,
		At:      now,
	}
	s.view.Utterances = append(s.view.Utterances, u)
	if len(s.view.Utterances) > maxUtterancesKept {
		s.view.Utterances = s.view.Utterances[len(s.view.Utterances)-maxUtterancesKept:]
	}
	evtType := "utterance.delta"
	if final {
		evtType = "utterance.final"
	}
	cp := u
	s.emitLocked(ConversationEvent{Type: evtType, Utterance: &cp}, now)
	s.mu.Unlock()
	if final {
		s.persist()
	}
	return u
}

func (s *Session) InterruptUtterance(seq, spokenChars int, now time.Time) *Utterance {
	s.mu.Lock()
	idx := -1
	if seq > 0 {
		idx = slices.IndexFunc(s.view.Utterances, func(u Utterance) bool { return u.Seq == seq })
	} else {
		for i := len(s.view.Utterances) - 1; i >= 0; i-- {
			if s.view.Utterances[i].Role == "ai" {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		return nil
	}
	u := &s.view.Utterances[idx]
	runes := []rune(u.Text)
	if spokenChars >= 0 && spokenChars < len(runes) {
		u.Text = string(runes[:spokenChars]) + "…"
	}
	u.Interrupted = true
	u.SpokenChars = spokenChars
	u.Final = true
	cp := *u
	s.emitLocked(ConversationEvent{Type: "utterance.interrupted", Utterance: &cp}, now)
	s.mu.Unlock()
	s.persist()
	return &cp
}

func (s *Session) TransferControl(target, brief string, now time.Time) (string, string) {
	target = strings.ToLower(strings.TrimSpace(target))
	if target != "human" && target != "ai" && target != "handoff" {
		target = "human"
	}
	s.mu.Lock()
	prev := s.view.Controller
	s.view.Controller = target
	if target == "human" || target == "handoff" {
		s.view.HumanTakeover = true
	}
	if s.view.ChannelKind == "voice" && target == "human" && s.view.FirstInboundAt != nil && s.view.FirstReplyAt == nil && !now.IsZero() {
		ts := clampNotBefore(now, *s.view.FirstInboundAt)
		s.view.FirstReplyAt = &ts
	}
	if strings.TrimSpace(brief) != "" {
		s.view.HandoffBrief = strings.TrimSpace(brief)
	}
	tenant := s.tenant
	channelID := s.view.ChannelID
	humanMember := s.view.HumanMember
	s.emitLocked(ConversationEvent{
		Type:         "control.transferred",
		Previous:     prev,
		Controller:   target,
		HandoffBrief: s.view.HandoffBrief,
	}, now)
	s.mu.Unlock()
	s.persist()
	if tenant != "" && channelID != "" {
		WebChatHubFor(tenant).SyncControl(channelID, target, humanMember, now)
	}
	return prev, target
}

func (s *Session) startTask(goal, supersedes, kind string, now time.Time) (ConversationTask, context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if supersedes != "" {
		s.cancelTaskLocked(supersedes, now)
	}
	s.view.Epoch++
	id := randomID("tsk")
	ctx, cancel := context.WithCancel(context.Background())
	s.cancels[id] = cancel
	if kind == "" {
		kind = "query"
	}
	task := ConversationTask{
		ID:         id,
		Epoch:      s.view.Epoch,
		Supersedes: supersedes,
		Kind:       kind,
		Goal:       strings.TrimSpace(goal),
		Status:     "running",
		StartedAt:  now,
		UpdatedAt:  now,
	}
	s.view.Tasks = append(s.view.Tasks, task)
	if len(s.view.Tasks) > maxTasksKept {
		s.view.Tasks = s.view.Tasks[len(s.view.Tasks)-maxTasksKept:]
	}
	evtType := "task.requested"
	if supersedes != "" {
		evtType = "task.updated"
	}
	cp := task
	s.emitLocked(ConversationEvent{Type: evtType, Task: &cp}, now)
	return task, ctx
}

func (s *Session) CancelTask(taskID string, now time.Time) bool {
	s.mu.Lock()
	ok := s.cancelTaskLocked(taskID, now)
	s.mu.Unlock()
	if ok {
		s.persist()
	}
	return ok
}

func (s *Session) cancelTaskLocked(taskID string, now time.Time) bool {
	if taskID == "" {
		for i := len(s.view.Tasks) - 1; i >= 0; i-- {
			if s.view.Tasks[i].Status == "running" || s.view.Tasks[i].Status == "confirmation_required" {
				taskID = s.view.Tasks[i].ID
				break
			}
		}
	}
	if taskID == "" {
		return false
	}
	idx := slices.IndexFunc(s.view.Tasks, func(t ConversationTask) bool { return t.ID == taskID })
	if idx < 0 {
		return false
	}
	t := &s.view.Tasks[idx]
	if t.Status == "done" || t.Status == "cancelled" {
		return false
	}
	s.superseded[taskID] = true
	if cancel, ok := s.cancels[taskID]; ok {
		cancel()
		delete(s.cancels, taskID)
	}
	delete(s.proposals, taskID)
	t.Status = "cancelled"
	t.PendingWrite = nil
	t.UpdatedAt = now
	cp := *t
	s.emitLocked(ConversationEvent{Type: "task.cancelled", Task: &cp}, now)
	return true
}

func (s *Session) isStaleLocked(taskID string, epoch int64) bool {
	if s.superseded[taskID] {
		return true
	}
	idx := slices.IndexFunc(s.view.Tasks, func(t ConversationTask) bool { return t.ID == taskID })
	if idx < 0 {
		return true
	}
	return s.view.Tasks[idx].Status == "cancelled" || s.view.Tasks[idx].Epoch != epoch
}

func (s *Session) reportProgress(taskID string, epoch int64, progress string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isStaleLocked(taskID, epoch) {
		return false
	}
	idx := slices.IndexFunc(s.view.Tasks, func(t ConversationTask) bool { return t.ID == taskID })
	if idx < 0 {
		return false
	}
	s.view.Tasks[idx].Progress = progress
	s.view.Tasks[idx].UpdatedAt = now
	cp := s.view.Tasks[idx]
	s.emitLocked(ConversationEvent{Type: "task.progress", Task: &cp}, now)
	return true
}

func (s *Session) attachTaskRefs(taskID string, epoch int64, refs []string, now time.Time) {
	if len(refs) == 0 {
		return
	}
	s.mu.Lock()
	if s.isStaleLocked(taskID, epoch) {
		s.mu.Unlock()
		return
	}
	idx := slices.IndexFunc(s.view.Tasks, func(t ConversationTask) bool { return t.ID == taskID })
	if idx < 0 {
		s.mu.Unlock()
		return
	}
	changed := false
	for _, r := range refs {
		clean := strings.TrimSpace(r)
		if strings.Contains(clean, "/") && !slices.Contains(s.view.Tasks[idx].Refs, clean) && len(s.view.Tasks[idx].Refs) < 8 {
			s.view.Tasks[idx].Refs = append(s.view.Tasks[idx].Refs, clean)
			changed = true
		}
	}
	if !changed {
		s.mu.Unlock()
		return
	}
	s.view.Tasks[idx].UpdatedAt = now
	cp := s.view.Tasks[idx]
	s.emitLocked(ConversationEvent{Type: "task.progress", Task: &cp}, now)
	s.mu.Unlock()
	s.persist()
}

func (s *Session) completeTask(taskID string, epoch int64, summary string, facts map[string]any, refs []string, now time.Time) (ConversationTask, string, bool) {
	s.mu.Lock()
	delete(s.cancels, taskID)
	if s.isStaleLocked(taskID, epoch) {
		s.mu.Unlock()
		return ConversationTask{}, "", false
	}
	idx := slices.IndexFunc(s.view.Tasks, func(t ConversationTask) bool { return t.ID == taskID })
	if idx < 0 {
		s.mu.Unlock()
		return ConversationTask{}, "", false
	}
	t := &s.view.Tasks[idx]
	t.Status = "done"
	t.Progress = ""
	t.Summary = strings.TrimSpace(summary)
	t.Facts = facts
	t.Refs = refs
	t.UpdatedAt = now
	cp := *t
	ctrl := s.view.Controller
	s.emitLocked(ConversationEvent{Type: "task.result", Task: &cp}, now)
	s.mu.Unlock()
	s.persist()
	return cp, ctrl, true
}

func (s *Session) holdTaskWrite(taskID string, epoch int64, summary string, refs []string, write *gateway.AssistantWrite, call platform.ToolCall, member platform.Member, now time.Time) bool {
	s.mu.Lock()
	delete(s.cancels, taskID)
	if s.isStaleLocked(taskID, epoch) {
		s.mu.Unlock()
		return false
	}
	idx := slices.IndexFunc(s.view.Tasks, func(t ConversationTask) bool { return t.ID == taskID })
	if idx < 0 {
		s.mu.Unlock()
		return false
	}
	title := ""
	if write != nil {
		title = write.Title
	}
	s.proposals[taskID] = heldProposal{call: call, member: member, title: title}
	t := &s.view.Tasks[idx]
	t.Kind = "action"
	t.Status = "confirmation_required"
	t.Progress = ""
	t.Summary = strings.TrimSpace(summary)
	t.Refs = refs
	t.PendingWrite = write
	t.UpdatedAt = now
	cp := *t
	s.emitLocked(ConversationEvent{Type: "task.confirmation_required", Task: &cp}, now)
	s.mu.Unlock()
	s.persist()
	return true
}

func (s *Session) failTask(taskID string, epoch int64, reason string, now time.Time) {
	s.mu.Lock()
	delete(s.cancels, taskID)
	if s.isStaleLocked(taskID, epoch) {
		s.mu.Unlock()
		return
	}
	idx := slices.IndexFunc(s.view.Tasks, func(t ConversationTask) bool { return t.ID == taskID })
	if idx < 0 {
		s.mu.Unlock()
		return
	}
	t := &s.view.Tasks[idx]
	t.Status = "failed"
	t.Progress = ""
	t.Summary = strings.TrimSpace(reason)
	t.UpdatedAt = now
	cp := *t
	s.emitLocked(ConversationEvent{Type: "task.result", Task: &cp}, now)
	s.mu.Unlock()
	s.persist()
}

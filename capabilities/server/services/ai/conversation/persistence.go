package conversation

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"platformserver/platform"
	"slices"
	"strings"
)

const maxPersistedStateBytes = 2 << 20

type persistedSession struct {
	View         ConversationView `json:"view"`
	EventSeq     int64            `json:"eventSeq"`
	UtteranceSeq int              `json:"utteranceSeq"`
	Ingested     []string         `json:"ingested,omitempty"`
}

type persistedWebChatRoom struct {
	Token       string             `json:"token"`
	ChannelInit bool               `json:"channelInit"`
	View        WebChatSessionView `json:"view"`
}

func sessionStoreKey(tenant, sessionID string) string {
	return fmt.Sprintf("conversations/%s/sessions/%s.json", url.PathEscape(strings.TrimSpace(tenant)), url.PathEscape(strings.TrimSpace(sessionID)))
}

func webChatStoreKey(tenant, sessionID string) string {
	return fmt.Sprintf("conversations/%s/webchat/%s.json", url.PathEscape(strings.TrimSpace(tenant)), url.PathEscape(strings.TrimSpace(sessionID)))
}

func BindTenantFiles(tenant string, files platform.FileStore) {
	clean := strings.TrimSpace(tenant)
	if clean == "" || files == nil {
		return
	}
	HubFor(clean).setFiles(files)
	WebChatHubFor(clean).setFiles(files)
	ExternalBridgeHubFor(clean).setFiles(files)
}

func EvictInMemoryCache(tenant string) {
	clean := strings.TrimSpace(tenant)
	if clean == "" {
		return
	}
	tenantHubs.mu.Lock()
	delete(tenantHubs.byID, clean)
	tenantHubs.mu.Unlock()

	webChatHubs.mu.Lock()
	delete(webChatHubs.byID, clean)
	webChatHubs.mu.Unlock()

	externalBridgeHubs.mu.Lock()
	delete(externalBridgeHubs.byID, clean)
	externalBridgeHubs.mu.Unlock()
}

func (h *Hub) setFiles(files platform.FileStore) {
	if files == nil {
		return
	}
	h.mu.Lock()
	changed := h.files == nil
	h.files = files
	var list []*Session
	if changed {
		list = make([]*Session, 0, len(h.sessions))
		for _, s := range h.sessions {
			list = append(list, s)
		}
	}
	h.mu.Unlock()
	for _, s := range list {
		s.mu.Lock()
		if s.files == nil {
			s.files = files
		}
		s.mu.Unlock()
	}
}

func (h *WebChatHub) setFiles(files platform.FileStore) {
	if files == nil {
		return
	}
	h.mu.Lock()
	changed := h.files == nil
	h.files = files
	var list []*webChatRoom
	if changed {
		list = make([]*webChatRoom, 0, len(h.rooms))
		for _, r := range h.rooms {
			list = append(list, r)
		}
	}
	h.mu.Unlock()
	for _, r := range list {
		r.mu.Lock()
		if r.files == nil {
			r.files = files
		}
		r.mu.Unlock()
	}
}

func (s *Session) persist() {
	s.mu.Lock()
	files := s.files
	tenant := s.tenant
	id := s.view.ID
	if files == nil || tenant == "" || id == "" {
		s.mu.Unlock()
		return
	}
	state := persistedSession{
		View:         s.cloneViewLocked(),
		EventSeq:     s.eventSeq,
		UtteranceSeq: s.utteranceSeq,
		Ingested:     slices.Clone(s.ingested),
	}
	s.mu.Unlock()

	raw, err := json.Marshal(state)
	if err != nil {
		return
	}
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	_ = files.Put(context.Background(), sessionStoreKey(tenant, id), raw, "application/json")
}

func loadPersistedSession(files platform.FileStore, tenant, id string) *Session {
	if files == nil || tenant == "" || id == "" {
		return nil
	}
	rc, _, err := files.Get(context.Background(), sessionStoreKey(tenant, id))
	if err != nil || rc == nil {
		return nil
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, maxPersistedStateBytes))
	if err != nil || len(raw) == 0 {
		return nil
	}
	var state persistedSession
	if json.Unmarshal(raw, &state) != nil || state.View.ID == "" {
		return nil
	}
	if state.View.Utterances == nil {
		state.View.Utterances = []Utterance{}
	}
	if state.View.Tasks == nil {
		state.View.Tasks = []ConversationTask{}
	}
	for i := range state.View.Tasks {
		if state.View.Tasks[i].Status == "running" || state.View.Tasks[i].Status == "confirmation_required" {
			state.View.Tasks[i].Status = "cancelled"
			state.View.Tasks[i].Progress = ""
			state.View.Tasks[i].PendingWrite = nil
		}
	}
	normalizeSessionViewMetrics(&state.View)
	return &Session{
		tenant:       tenant,
		files:        files,
		view:         state.View,
		eventSeq:     state.EventSeq,
		utteranceSeq: state.UtteranceSeq,
		ingested:     state.Ingested,
		cancels:      map[string]context.CancelFunc{},
		superseded:   map[string]bool{},
		proposals:    map[string]heldProposal{},
		subs:         map[chan ConversationEvent]struct{}{},
	}
}

func (r *webChatRoom) persist() {
	r.mu.Lock()
	files := r.files
	tenant := r.tenant
	sid := r.view.SessionID
	if files == nil || tenant == "" || sid == "" {
		r.mu.Unlock()
		return
	}
	cp := r.view
	cp.VisitorToken = ""
	cp.Messages = make([]WebChatMessage, len(r.view.Messages))
	for i, m := range r.view.Messages {
		mcp := m
		mcp.Refs = slices.Clone(m.Refs)
		cp.Messages[i] = mcp
	}
	state := persistedWebChatRoom{
		Token:       r.token,
		ChannelInit: r.channelInit,
		View:        cp,
	}
	r.mu.Unlock()

	raw, err := json.Marshal(state)
	if err != nil {
		return
	}
	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	_ = files.Put(context.Background(), webChatStoreKey(tenant, sid), raw, "application/json")
}

func loadPersistedWebChatRoom(files platform.FileStore, tenant, sessionID string) *webChatRoom {
	if files == nil || tenant == "" || sessionID == "" {
		return nil
	}
	rc, _, err := files.Get(context.Background(), webChatStoreKey(tenant, sessionID))
	if err != nil || rc == nil {
		return nil
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, maxPersistedStateBytes))
	if err != nil || len(raw) == 0 {
		return nil
	}
	var state persistedWebChatRoom
	if json.Unmarshal(raw, &state) != nil || state.View.SessionID == "" || state.Token == "" {
		return nil
	}
	if state.View.Messages == nil {
		state.View.Messages = []WebChatMessage{}
	}
	return &webChatRoom{
		tenant:      tenant,
		files:       files,
		token:       state.Token,
		channelInit: state.ChannelInit,
		view:        state.View,
		subs:        map[chan WebChatEvent]struct{}{},
	}
}

func (h *Hub) ensureInventoryLoaded() {
	h.mu.Lock()
	if h.inventoryLoaded || h.files == nil || h.tenant == "" {
		h.mu.Unlock()
		return
	}
	files := h.files
	tenant := h.tenant
	h.mu.Unlock()

	prefix := fmt.Sprintf("conversations/%s/sessions/", url.PathEscape(strings.TrimSpace(tenant)))
	cursor := ""
	var loaded []*Session
	for len(loaded) < maxSessionsPerTenant {
		page, err := files.Inventory(context.Background(), prefix, cursor, 128)
		if err != nil {
			break
		}
		for _, item := range page.Files {
			if !strings.HasSuffix(item.Key, ".json") {
				continue
			}
			rawID := strings.TrimSuffix(strings.TrimPrefix(item.Key, prefix), ".json")
			sid, unescErr := url.PathUnescape(rawID)
			if unescErr != nil || strings.TrimSpace(sid) == "" {
				continue
			}
			h.mu.Lock()
			_, exists := h.sessions[sid]
			h.mu.Unlock()
			if exists {
				continue
			}
			if restored := loadPersistedSession(files, tenant, sid); restored != nil {
				loaded = append(loaded, restored)
				if len(loaded) >= maxSessionsPerTenant {
					break
				}
			}
		}
		if page.Next == "" || len(page.Files) == 0 {
			break
		}
		cursor = page.Next
	}

	h.mu.Lock()
	for _, s := range loaded {
		id := s.view.ID
		if _, exists := h.sessions[id]; !exists {
			h.sessions[id] = s
			h.order = append(h.order, id)
		}
	}
	h.inventoryLoaded = true
	h.mu.Unlock()
}

func (h *Hub) AllSnapshots() []ConversationView {
	h.ensureInventoryLoaded()
	h.mu.Lock()
	list := make([]*Session, 0, len(h.sessions))
	for _, id := range h.order {
		if s := h.sessions[id]; s != nil {
			list = append(list, s)
		}
	}
	for id, s := range h.sessions {
		if s != nil && !slices.Contains(h.order, id) {
			list = append(list, s)
		}
	}
	h.mu.Unlock()

	out := make([]ConversationView, 0, len(list))
	for _, s := range list {
		snap := s.Snapshot()
		normalizeSessionViewMetrics(&snap)
		out = append(out, snap)
	}
	return out
}

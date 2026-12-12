package conversation

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxWebChatRoomsPerTenant = 256
	maxWebChatMessagesKept   = 200
)

type WebChatStartRequest struct {
	Tenant         string `json:"tenant,omitempty"`
	SessionID      string `json:"sessionId,omitempty"`
	VisitorToken   string `json:"visitorToken,omitempty"`
	VisitorName    string `json:"visitorName"`
	Organization   string `json:"organization,omitempty"`
	Contact        string `json:"contact,omitempty"`
	InitialMessage string `json:"initialMessage,omitempty"`
}

type WebChatMessageInput struct {
	VisitorToken string `json:"visitorToken,omitempty"`
	Body         string `json:"body,omitempty"`
	RequestHuman bool   `json:"requestHuman,omitempty"`
}

type WebChatMessage struct {
	ID          string                       `json:"id"`
	Role        string                       `json:"role"`
	Speaker     string                       `json:"speaker"`
	Body        string                       `json:"body"`
	Refs        []string                     `json:"refs,omitempty"`
	Attachments []protocol.MessageAttachment `json:"attachments,omitempty"`
	At          time.Time                    `json:"at"`
}

type WebChatSessionView struct {
	Tenant       string           `json:"tenant"`
	SessionID    string           `json:"sessionId"`
	VisitorToken string           `json:"visitorToken,omitempty"`
	VisitorName  string           `json:"visitorName"`
	Organization string           `json:"organization,omitempty"`
	Contact      string           `json:"contact,omitempty"`
	Controller   string           `json:"controller"`
	AgentName    string           `json:"agentName,omitempty"`
	Closed       bool             `json:"closed,omitempty"`
	ClosedAt     *time.Time       `json:"closedAt,omitempty"`
	Summary      string           `json:"summary,omitempty"`
	Messages     []WebChatMessage `json:"messages"`
	UpdatedAt    time.Time        `json:"updatedAt"`
}

type WebChatEvent struct {
	Type       string              `json:"type"`
	SessionID  string              `json:"sessionId"`
	At         time.Time           `json:"at"`
	Snapshot   *WebChatSessionView `json:"snapshot,omitempty"`
	Message    *WebChatMessage     `json:"message,omitempty"`
	Controller string              `json:"controller,omitempty"`
	AgentName  string              `json:"agentName,omitempty"`
	Closed     bool                `json:"closed,omitempty"`
	Summary    string              `json:"summary,omitempty"`
}

type webChatRoom struct {
	mu          sync.Mutex
	persistMu   sync.Mutex
	tenant      string
	files       platform.FileStore
	token       string
	view        WebChatSessionView
	channelInit bool
	subs        map[chan WebChatEvent]struct{}
}

type WebChatHub struct {
	mu     sync.Mutex
	tenant string
	files  platform.FileStore
	rooms  map[string]*webChatRoom
	order  []string
}

var webChatHubs struct {
	mu   sync.Mutex
	byID map[string]*WebChatHub
}

func WebChatHubFor(tenant string) *WebChatHub {
	webChatHubs.mu.Lock()
	defer webChatHubs.mu.Unlock()
	if webChatHubs.byID == nil {
		webChatHubs.byID = map[string]*WebChatHub{}
	}
	h := webChatHubs.byID[tenant]
	if h == nil {
		h = &WebChatHub{tenant: tenant, rooms: map[string]*webChatRoom{}}
		webChatHubs.byID[tenant] = h
	}
	return h
}

func newWebChatID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	raw := strings.ToUpper(base64.RawURLEncoding.EncodeToString(b))
	raw = strings.NewReplacer("-", "X", "_", "Y").Replace(raw)
	return "WEB-" + raw
}

func newVisitorToken() string {
	b := make([]byte, 18)
	_, _ = rand.Read(b)
	return "wc_" + base64.RawURLEncoding.EncodeToString(b)
}

func tokenMatches(expected, got string) bool {
	e := strings.TrimSpace(expected)
	g := strings.TrimSpace(got)
	if e == "" || g == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(e), []byte(g)) == 1
}

func (h *WebChatHub) findRoom(sessionID string) *webChatRoom {
	clean := strings.TrimSpace(sessionID)
	if clean == "" {
		return nil
	}
	h.mu.Lock()
	if room := h.rooms[clean]; room != nil {
		h.mu.Unlock()
		return room
	}
	files := h.files
	tenant := h.tenant
	h.mu.Unlock()

	restored := loadPersistedWebChatRoom(files, tenant, clean)
	if restored == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if existing := h.rooms[clean]; existing != nil {
		return existing
	}
	for len(h.order) >= maxWebChatRoomsPerTenant {
		oldest := h.order[0]
		h.order = h.order[1:]
		delete(h.rooms, oldest)
	}
	h.rooms[clean] = restored
	h.order = append(h.order, clean)
	return restored
}

func (h *WebChatHub) getAuthorized(sessionID, token string) *webChatRoom {
	room := h.findRoom(sessionID)
	if room == nil || !tokenMatches(room.token, token) {
		return nil
	}
	return room
}

func (h *WebChatHub) startOrResume(req WebChatStartRequest, now time.Time) (*webChatRoom, bool) {
	if req.SessionID != "" && req.VisitorToken != "" {
		if existing := h.getAuthorized(req.SessionID, req.VisitorToken); existing != nil {
			return existing, false
		}
	}
	h.mu.Lock()
	for len(h.order) >= maxWebChatRoomsPerTenant {
		oldest := h.order[0]
		h.order = h.order[1:]
		delete(h.rooms, oldest)
	}
	sid := newWebChatID()
	tok := newVisitorToken()
	visitorName := cmp.Or(strings.TrimSpace(req.VisitorName), "访客")
	room := &webChatRoom{
		tenant: h.tenant,
		files:  h.files,
		token:  tok,
		view: WebChatSessionView{
			Tenant:       h.tenant,
			SessionID:    sid,
			VisitorName:  visitorName,
			Organization: strings.TrimSpace(req.Organization),
			Contact:      strings.TrimSpace(req.Contact),
			Controller:   "ai",
			Messages:     []WebChatMessage{},
			UpdatedAt:    now,
		},
		subs: map[chan WebChatEvent]struct{}{},
	}
	h.rooms[sid] = room
	h.order = append(h.order, sid)
	h.mu.Unlock()
	room.persist()
	return room, true
}

func (r *webChatRoom) snapshot(includeToken bool) WebChatSessionView {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := r.view
	if r.view.ClosedAt != nil {
		t := *r.view.ClosedAt
		cp.ClosedAt = &t
	}
	if includeToken {
		cp.VisitorToken = r.token
	} else {
		cp.VisitorToken = ""
	}
	cp.Messages = make([]WebChatMessage, len(r.view.Messages))
	for i, m := range r.view.Messages {
		mcp := m
		mcp.Refs = slices.Clone(m.Refs)
		mcp.Attachments = slices.Clone(m.Attachments)
		cp.Messages[i] = mcp
	}
	return cp
}

func (r *webChatRoom) subscribe() (WebChatSessionView, <-chan WebChatEvent, func()) {
	ch := make(chan WebChatEvent, 32)
	r.mu.Lock()
	snap := r.view
	if r.view.ClosedAt != nil {
		t := *r.view.ClosedAt
		snap.ClosedAt = &t
	}
	snap.VisitorToken = ""
	snap.Messages = slices.Clone(r.view.Messages)
	r.subs[ch] = struct{}{}
	r.mu.Unlock()
	unsub := func() {
		r.mu.Lock()
		delete(r.subs, ch)
		r.mu.Unlock()
	}
	return snap, ch, unsub
}

func (r *webChatRoom) emitLocked(evt WebChatEvent) {
	for ch := range r.subs {
		select {
		case ch <- evt:
		default:
		}
	}
}

func (h *WebChatHub) AppendMessage(sessionID string, msg WebChatMessage) {
	room := h.findRoom(sessionID)
	if room == nil || (strings.TrimSpace(msg.Body) == "" && len(msg.Attachments) == 0) {
		return
	}
	room.mu.Lock()
	if msg.ID != "" && slices.ContainsFunc(room.view.Messages, func(m WebChatMessage) bool { return m.ID == msg.ID }) {
		room.mu.Unlock()
		return
	}
	if msg.ID == "" {
		msg.ID = randomID("wcm")
	}
	if msg.At.IsZero() {
		msg.At = time.Now().UTC()
	}
	room.view.Messages = append(room.view.Messages, msg)
	if len(room.view.Messages) > maxWebChatMessagesKept {
		room.view.Messages = room.view.Messages[len(room.view.Messages)-maxWebChatMessagesKept:]
	}
	room.view.UpdatedAt = msg.At
	cp := msg
	room.emitLocked(WebChatEvent{
		Type:      "webchat.message",
		SessionID: room.view.SessionID,
		At:        msg.At,
		Message:   &cp,
	})
	room.mu.Unlock()
	room.persist()
}

func (h *WebChatHub) SyncControl(sessionID, controller, agentName string, now time.Time) {
	room := h.findRoom(sessionID)
	if room == nil {
		return
	}
	room.mu.Lock()
	changed := room.view.Controller != controller
	if controller != "" {
		room.view.Controller = controller
	}
	if controller == "ai" && room.view.AgentName != "" {
		room.view.AgentName = ""
		changed = true
	} else if cleanAgent := strings.TrimSpace(agentName); cleanAgent != "" && controller == "human" {
		if room.view.AgentName != cleanAgent {
			room.view.AgentName = cleanAgent
			changed = true
		}
	}
	if !changed {
		room.mu.Unlock()
		return
	}
	room.view.UpdatedAt = now
	room.emitLocked(WebChatEvent{
		Type:       "webchat.control",
		SessionID:  room.view.SessionID,
		At:         now,
		Controller: room.view.Controller,
		AgentName:  room.view.AgentName,
	})
	room.mu.Unlock()
	room.persist()
}

func (h *WebChatHub) CloseRoom(sessionID, summary string, now time.Time) {
	room := h.findRoom(sessionID)
	if room == nil {
		return
	}
	room.mu.Lock()
	closedAt := now
	room.view.Closed = true
	room.view.ClosedAt = &closedAt
	room.view.Summary = strings.TrimSpace(summary)
	room.view.UpdatedAt = now
	room.emitLocked(WebChatEvent{
		Type:      "webchat.closed",
		SessionID: room.view.SessionID,
		At:        now,
		Closed:    true,
		Summary:   room.view.Summary,
	})
	room.mu.Unlock()
	room.persist()
}

func (e Engine) ensureWebChatChannel(ctx context.Context, operator platform.Member, room *webChatRoom) {
	room.mu.Lock()
	if room.channelInit {
		room.mu.Unlock()
		return
	}
	room.channelInit = true
	sid := room.view.SessionID
	visitor := room.view.VisitorName
	org := room.view.Organization
	contact := room.view.Contact
	room.mu.Unlock()
	room.persist()

	if e.Tools.Host == nil {
		return
	}
	now := e.now()
	var descParts []string
	descParts = append(descParts, "网页在线客服会话")
	if org != "" {
		descParts = append(descParts, org)
	}
	if contact != "" {
		descParts = append(descParts, contact)
	}
	createSub := &pb.Submission{
		TenantId:       e.Tools.Host.TenantID(),
		PrincipalId:    operator.ID,
		Authority:      protocol.WorkApp,
		IdempotencyKey: "webchat-create:" + sid,
		Target:         &pb.EntityRef{Type: protocol.WorkChannelType, Id: sid},
		Schema:         &pb.SchemaRef{Name: protocol.SchemaChannelCreate, Version: 1},
		Payload: platform.Raw(map[string]any{
			"name":        fmt.Sprintf("在线客服 · %s", visitor),
			"description": strings.Join(descParts, " · "),
			"kind":        "open",
		}),
	}
	_, _, _ = e.Tools.Host.SubmitModelAction(ctx, operator, createSub, now)

	prefSub := &pb.Submission{
		TenantId:       e.Tools.Host.TenantID(),
		PrincipalId:    operator.ID,
		Authority:      protocol.WorkApp,
		IdempotencyKey: "webchat-pref:" + sid + ":" + operator.ID,
		Target:         &pb.EntityRef{Type: protocol.WorkChannelType, Id: sid},
		Schema:         &pb.SchemaRef{Name: protocol.SchemaChannelPreference, Version: 1},
		Payload: platform.Raw(map[string]any{
			"group": "在线客服",
		}),
	}
	_, _, _ = e.Tools.Host.SubmitModelAction(ctx, operator, prefSub, now)
}

func (e Engine) postWebChatVisitorMessage(ctx context.Context, operator platform.Member, room *webChatRoom, body string) *platform.Error {
	clean := strings.TrimSpace(body)
	if clean == "" || e.Tools.Host == nil {
		return nil
	}
	snap := room.snapshot(false)
	evtID := randomID("ev")
	msgID := "MSG-WC-" + evtID
	sub := &pb.Submission{
		TenantId:       e.Tools.Host.TenantID(),
		PrincipalId:    operator.ID,
		Authority:      protocol.WorkApp,
		IdempotencyKey: "webchat-msg:" + evtID,
		Target:         &pb.EntityRef{Type: protocol.WorkMessageType, Id: msgID},
		Schema:         &pb.SchemaRef{Name: protocol.SchemaMessageIngestExternal, Version: 1},
		Payload: platform.Raw(map[string]any{
			"externalSystem":  "webchat",
			"externalEventId": evtID,
			"channel":         snap.SessionID,
			"senderName":      snap.VisitorName,
			"body":            clean,
		}),
	}
	_, refusal, _ := e.Tools.Host.SubmitModelAction(ctx, operator, sub, e.now())
	return refusal
}

func extractVisitorToken(r *http.Request, bodyToken string) string {
	if tok := strings.TrimSpace(bodyToken); tok != "" {
		return tok
	}
	if tok := strings.TrimSpace(r.Header.Get("X-Webchat-Token")); tok != "" {
		return tok
	}
	return strings.TrimSpace(r.URL.Query().Get("token"))
}

func DecodeWebChatStart(w http.ResponseWriter, r *http.Request, replyErr func(http.ResponseWriter, *platform.Error)) (WebChatStartRequest, bool) {
	var req WebChatStartRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req) != nil {
		replyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Invalid webchat payload"))
		return req, false
	}
	return req, true
}

func ServeWebChatStart(
	w http.ResponseWriter,
	r *http.Request,
	req WebChatStartRequest,
	tenant string,
	operator platform.Member,
	engine Engine,
	replyErr func(http.ResponseWriter, *platform.Error),
	writeOut func(http.ResponseWriter, int, any),
) {
	now := engine.now()
	hub := WebChatHubFor(tenant)
	room, created := hub.startOrResume(req, now)
	engine.ensureWebChatChannel(r.Context(), operator, room)

	snap := room.snapshot(true)
	s := HubFor(tenant).GetOrCreate(snap.SessionID, now)
	hydrateKey := strings.TrimSpace(strings.Join([]string{snap.VisitorName, snap.Organization, snap.Contact}, " "))
	if created {
		greet := greetingForChannel("webchat")
		s.AppendUtterance(ConversationInput{
			ChannelKind:  "webchat",
			ChannelID:    snap.SessionID,
			Counterparty: hydrateKey,
			Role:         "ai",
			Speaker:      "AI",
			Text:         greet,
		}, true, now)
		engine.postToWorkChannel(r.Context(), operator, snap.SessionID, "", greet, nil)
		engine.HandleInput(r.Context(), operator, s, ConversationInput{
			Type:             "session.hydrate",
			ChannelKind:      "webchat",
			ChannelID:        snap.SessionID,
			Counterparty:     hydrateKey,
			TargetController: "ai",
		})
	}
	if initMsg := strings.TrimSpace(req.InitialMessage); initMsg != "" {
		if refusal := engine.postWebChatVisitorMessage(r.Context(), operator, room, initMsg); refusal != nil {
			replyErr(w, refusal)
			return
		}
	}
	writeOut(w, http.StatusOK, room.snapshot(true))
}

func ServeWebChatRead(
	w http.ResponseWriter,
	r *http.Request,
	tenant, sessionID string,
	replyErr func(http.ResponseWriter, *platform.Error),
	writeOut func(http.ResponseWriter, int, any),
) {
	room := WebChatHubFor(tenant).getAuthorized(sessionID, extractVisitorToken(r, ""))
	if room == nil {
		replyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Session not found"})
		return
	}
	writeOut(w, http.StatusOK, room.snapshot(false))
}

func ServeWebChatMessage(
	w http.ResponseWriter,
	r *http.Request,
	tenant, sessionID string,
	operator platform.Member,
	engine Engine,
	replyErr func(http.ResponseWriter, *platform.Error),
	writeOut func(http.ResponseWriter, int, any),
) {
	var in WebChatMessageInput
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil {
		replyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Invalid webchat payload"))
		return
	}
	room := WebChatHubFor(tenant).getAuthorized(sessionID, extractVisitorToken(r, in.VisitorToken))
	if room == nil {
		replyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Session not found"})
		return
	}
	if room.snapshot(false).Closed {
		replyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This conversation has already ended"))
		return
	}
	engine.ensureWebChatChannel(r.Context(), operator, room)
	s := HubFor(tenant).GetOrCreate(strings.TrimSpace(sessionID), engine.now())

	if in.RequestHuman {
		now := engine.now()
		brief := engine.buildHandoffBrief(s)
		s.TransferControl("handoff", brief, now)
		WebChatHubFor(tenant).SyncControl(strings.TrimSpace(sessionID), "handoff", "", now)
		notice := "访客请求人工客服专员接入，请稍候。"
		s.AppendUtterance(ConversationInput{Role: "ai", Speaker: "AI", Text: notice}, true, now)
		engine.postToWorkChannel(r.Context(), operator, strings.TrimSpace(sessionID), "", notice, nil)
	}
	if clean := strings.TrimSpace(in.Body); clean != "" {
		if refusal := engine.postWebChatVisitorMessage(r.Context(), operator, room, clean); refusal != nil {
			replyErr(w, refusal)
			return
		}
	}
	writeOut(w, http.StatusOK, room.snapshot(false))
}

func ServeWebChatClose(
	w http.ResponseWriter,
	r *http.Request,
	tenant, sessionID string,
	operator platform.Member,
	engine Engine,
	replyErr func(http.ResponseWriter, *platform.Error),
	writeOut func(http.ResponseWriter, int, any),
) {
	var in WebChatMessageInput
	if r.ContentLength != 0 && json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil {
		replyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Invalid webchat payload"))
		return
	}
	room := WebChatHubFor(tenant).getAuthorized(sessionID, extractVisitorToken(r, in.VisitorToken))
	if room == nil {
		replyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Session not found"})
		return
	}
	s := HubFor(tenant).GetOrCreate(strings.TrimSpace(sessionID), engine.now())
	engine.CloseSession(r.Context(), operator, s)
	writeOut(w, http.StatusOK, room.snapshot(false))
}

func ServeWebChatStream(
	w http.ResponseWriter,
	r *http.Request,
	tenant, sessionID string,
	now time.Time,
	replyErr func(http.ResponseWriter, *platform.Error),
) {
	room := WebChatHubFor(tenant).getAuthorized(sessionID, extractVisitorToken(r, ""))
	if room == nil {
		replyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Session not found"})
		return
	}
	snap, ch, unsub := room.subscribe()
	defer unsub()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)

	initEvt := WebChatEvent{
		Type:      "webchat.snapshot",
		SessionID: snap.SessionID,
		At:        now,
		Snapshot:  &snap,
	}
	if raw, err := json.Marshal(initEvt); err == nil {
		_, _ = fmt.Fprintf(w, "event: webchat\ndata: %s\n\n", raw)
		if flusher != nil {
			flusher.Flush()
		}
	}

	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		case evt := <-ch:
			raw, err := json.Marshal(evt)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: webchat\ndata: %s\n\n", raw); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

func ServeWebChatAttachment(
	w http.ResponseWriter,
	r *http.Request,
	tenant, sessionID, hash string,
	replyErr func(http.ResponseWriter, *platform.Error),
) {
	room := WebChatHubFor(tenant).getAuthorized(sessionID, extractVisitorToken(r, ""))
	if room == nil {
		replyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Session not found"})
		return
	}
	cleanHash := strings.TrimSpace(hash)
	snap := room.snapshot(false)
	var matched *protocol.MessageAttachment
	for i := range snap.Messages {
		for j := range snap.Messages[i].Attachments {
			att := &snap.Messages[i].Attachments[j]
			if att.Hash == cleanHash || (att.ID == cleanHash && att.Hash != "") {
				matched = att
				break
			}
		}
		if matched != nil {
			break
		}
	}
	if matched == nil || room.files == nil {
		replyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Attachment not found"})
		return
	}
	body, size, err := room.files.Get(r.Context(), tenant+"/"+matched.Hash)
	if err != nil || body == nil {
		replyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Attachment not found"})
		return
	}
	defer body.Close()
	kind := matched.Mime
	if _, _, perr := mime.ParseMediaType(kind); perr != nil || kind == "" {
		kind = "application/octet-stream"
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Length", fmt.Sprint(size))
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(strings.ReplaceAll(matched.Name, "\"", "")))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	_, _ = io.Copy(w, body)
}

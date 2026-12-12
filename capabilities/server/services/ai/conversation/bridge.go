package conversation

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	BridgeWeCom    = "wecom"
	BridgeFeishu   = "feishu"
	BridgeDingTalk = "dingtalk"
	BridgeWebhook  = "webhook"

	maxBridgeDeliveriesKept = 40
	maxBridgeRoomsKept      = 512
)

var supportedBridgeProviders = []string{BridgeWeCom, BridgeFeishu, BridgeDingTalk, BridgeWebhook}

var feishuMentionTagRe = regexp.MustCompile(`@_user_\d+`)

type ExternalBridgeConfig struct {
	Provider          string     `json:"provider"`
	Enabled           bool       `json:"enabled"`
	DefaultController string     `json:"defaultController"`
	VerifyToken       string     `json:"verifyToken"`
	OutboundURL       string     `json:"outboundUrl,omitempty"`
	WebhookPath       string     `json:"webhookPath"`
	ActiveRooms       int        `json:"activeRooms"`
	InboundCount      int64      `json:"inboundCount"`
	OutboundCount     int64      `json:"outboundCount"`
	LastInboundAt     *time.Time `json:"lastInboundAt,omitempty"`
	LastOutboundAt    *time.Time `json:"lastOutboundAt,omitempty"`
}

type ExternalBridgeUpdateRequest struct {
	Enabled           *bool   `json:"enabled,omitempty"`
	DefaultController *string `json:"defaultController,omitempty"`
	OutboundURL       *string `json:"outboundUrl,omitempty"`
	RotateToken       bool    `json:"rotateToken,omitempty"`
}

type ExternalBridgeRoom struct {
	ChannelID      string    `json:"channelId"`
	Provider       string    `json:"provider"`
	ExternalRoomID string    `json:"externalRoomId"`
	RoomTitle      string    `json:"roomTitle,omitempty"`
	SenderID       string    `json:"senderId,omitempty"`
	SenderName     string    `json:"senderName"`
	Organization   string    `json:"organization,omitempty"`
	Contact        string    `json:"contact,omitempty"`
	SessionWebhook string    `json:"sessionWebhook,omitempty"`
	ChannelInit    bool      `json:"channelInit,omitempty"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type ExternalBridgeDelivery struct {
	ID             string                       `json:"id"`
	Provider       string                       `json:"provider"`
	ChannelID      string                       `json:"channelId"`
	ExternalRoomID string                       `json:"externalRoomId,omitempty"`
	Role           string                       `json:"role"`
	Speaker        string                       `json:"speaker"`
	Body           string                       `json:"body"`
	Refs           []string                     `json:"refs,omitempty"`
	Attachments    []protocol.MessageAttachment `json:"attachments,omitempty"`
	Status         string                       `json:"status"`
	StatusCode     int                          `json:"statusCode,omitempty"`
	Error          string                       `json:"error,omitempty"`
	At             time.Time                    `json:"at"`
}

type ExternalBridgeOverview struct {
	Tenant     string                   `json:"tenant"`
	Bridges    []ExternalBridgeConfig   `json:"bridges"`
	Rooms      []ExternalBridgeRoom     `json:"rooms,omitempty"`
	Deliveries []ExternalBridgeDelivery `json:"deliveries,omitempty"`
}

type ExternalBridgeInboundInput struct {
	EventID        string   `json:"eventId,omitempty"`
	ExternalRoomID string   `json:"externalRoomId,omitempty"`
	RoomTitle      string   `json:"roomTitle,omitempty"`
	SenderID       string   `json:"senderId,omitempty"`
	SenderName     string   `json:"senderName,omitempty"`
	Organization   string   `json:"organization,omitempty"`
	Contact        string   `json:"contact,omitempty"`
	Body           string   `json:"body,omitempty"`
	Refs           []string `json:"refs,omitempty"`
	SessionWebhook string   `json:"sessionWebhook,omitempty"`
	CloseSession   bool     `json:"closeSession,omitempty"`
}

type ExternalBridgeWebhookAnswer struct {
	OK           bool   `json:"ok"`
	Provider     string `json:"provider"`
	ChannelID    string `json:"channelId"`
	SessionID    string `json:"sessionId"`
	Controller   string `json:"controller"`
	Deduplicated bool   `json:"deduplicated,omitempty"`
	Closed       bool   `json:"closed,omitempty"`
	Summary      string `json:"summary,omitempty"`
}

type persistedBridgeState struct {
	Configs    map[string]ExternalBridgeConfig `json:"configs"`
	Rooms      map[string]ExternalBridgeRoom   `json:"rooms,omitempty"`
	RoomOrder  []string                        `json:"roomOrder,omitempty"`
	Deliveries []ExternalBridgeDelivery        `json:"deliveries,omitempty"`
}

type ExternalBridgeHub struct {
	mu         sync.Mutex
	persistMu  sync.Mutex
	tenant     string
	files      platform.FileStore
	loaded     bool
	configs    map[string]ExternalBridgeConfig
	rooms      map[string]ExternalBridgeRoom
	roomOrder  []string
	deliveries []ExternalBridgeDelivery
}

var externalBridgeHubs struct {
	mu   sync.Mutex
	byID map[string]*ExternalBridgeHub
}

func ExternalBridgeHubFor(tenant string) *ExternalBridgeHub {
	externalBridgeHubs.mu.Lock()
	defer externalBridgeHubs.mu.Unlock()
	if externalBridgeHubs.byID == nil {
		externalBridgeHubs.byID = map[string]*ExternalBridgeHub{}
	}
	h := externalBridgeHubs.byID[tenant]
	if h == nil {
		h = &ExternalBridgeHub{
			tenant:  tenant,
			configs: map[string]ExternalBridgeConfig{},
			rooms:   map[string]ExternalBridgeRoom{},
		}
		externalBridgeHubs.byID[tenant] = h
	}
	return h
}

func bridgeStoreKey(tenant string) string {
	return fmt.Sprintf("conversations/%s/bridges/state.json", url.PathEscape(strings.TrimSpace(tenant)))
}

func newBridgeToken() string {
	b := make([]byte, 18)
	_, _ = rand.Read(b)
	return "eb_" + base64.RawURLEncoding.EncodeToString(b)
}

func NormalizeBridgeProvider(raw string) (string, bool) {
	p := strings.ToLower(strings.TrimSpace(raw))
	if slices.Contains(supportedBridgeProviders, p) {
		return p, true
	}
	return "", false
}

func bridgeChannelPrefix(provider string) string {
	switch provider {
	case BridgeWeCom:
		return "EXT-WECOM-"
	case BridgeFeishu:
		return "EXT-FEISHU-"
	case BridgeDingTalk:
		return "EXT-DINGTALK-"
	default:
		return "EXT-HOOK-"
	}
}

func bridgeDisplayGroup(provider string) string {
	switch provider {
	case BridgeWeCom:
		return "企业微信"
	case BridgeFeishu:
		return "飞书"
	case BridgeDingTalk:
		return "钉钉"
	default:
		return "外部消息"
	}
}

func externalChannelID(provider, externalKey string) string {
	sum := sha256.Sum256([]byte(provider + "\x00" + strings.TrimSpace(externalKey)))
	return bridgeChannelPrefix(provider) + strings.ToUpper(hex.EncodeToString(sum[:4]))
}

func (h *ExternalBridgeHub) setFiles(files platform.FileStore) {
	if files == nil {
		return
	}
	h.mu.Lock()
	wasNil := h.files == nil
	h.files = files
	needLoad := wasNil && !h.loaded
	tenant := h.tenant
	h.mu.Unlock()
	if needLoad {
		h.loadFromStore(files, tenant)
	}
}

func (h *ExternalBridgeHub) loadFromStore(files platform.FileStore, tenant string) {
	if files == nil || tenant == "" {
		return
	}
	rc, _, err := files.Get(context.Background(), bridgeStoreKey(tenant))
	if err != nil || rc == nil {
		h.mu.Lock()
		h.ensureDefaultsLocked()
		h.loaded = true
		h.mu.Unlock()
		return
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, maxPersistedStateBytes))
	var state persistedBridgeState
	if err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &state)
	}
	h.mu.Lock()
	if !h.loaded {
		for k, v := range state.Configs {
			if _, ok := h.configs[k]; !ok {
				h.configs[k] = v
			}
		}
		for k, v := range state.Rooms {
			if _, ok := h.rooms[k]; !ok {
				h.rooms[k] = v
				h.roomOrder = append(h.roomOrder, k)
			}
		}
		if len(h.deliveries) == 0 && len(state.Deliveries) > 0 {
			h.deliveries = slices.Clone(state.Deliveries)
		}
		h.ensureDefaultsLocked()
		h.loaded = true
	}
	h.mu.Unlock()
}

func (h *ExternalBridgeHub) ensureDefaultsLocked() {
	if h.configs == nil {
		h.configs = map[string]ExternalBridgeConfig{}
	}
	if h.rooms == nil {
		h.rooms = map[string]ExternalBridgeRoom{}
	}
	for _, p := range supportedBridgeProviders {
		cfg, exists := h.configs[p]
		if !exists {
			cfg = ExternalBridgeConfig{
				Provider:          p,
				Enabled:           true,
				DefaultController: "ai",
				VerifyToken:       newBridgeToken(),
			}
		}
		if cfg.Provider == "" {
			cfg.Provider = p
		}
		if cfg.DefaultController != "ai" && cfg.DefaultController != "human" {
			cfg.DefaultController = "ai"
		}
		if strings.TrimSpace(cfg.VerifyToken) == "" {
			cfg.VerifyToken = newBridgeToken()
		}
		cfg.WebhookPath = "/v1/im/webhooks/" + p + "?tenant=" + url.QueryEscape(h.tenant)
		h.configs[p] = cfg
	}
}

func (h *ExternalBridgeHub) persist() {
	h.mu.Lock()
	files := h.files
	tenant := h.tenant
	if files == nil || tenant == "" {
		h.mu.Unlock()
		return
	}
	h.ensureDefaultsLocked()
	state := persistedBridgeState{
		Configs:    make(map[string]ExternalBridgeConfig, len(h.configs)),
		Rooms:      make(map[string]ExternalBridgeRoom, len(h.rooms)),
		RoomOrder:  slices.Clone(h.roomOrder),
		Deliveries: slices.Clone(h.deliveries),
	}
	for k, v := range h.configs {
		cp := v
		if v.LastInboundAt != nil {
			t := *v.LastInboundAt
			cp.LastInboundAt = &t
		}
		if v.LastOutboundAt != nil {
			t := *v.LastOutboundAt
			cp.LastOutboundAt = &t
		}
		state.Configs[k] = cp
	}
	for k, v := range h.rooms {
		state.Rooms[k] = v
	}
	h.mu.Unlock()

	raw, err := json.Marshal(state)
	if err != nil {
		return
	}
	h.persistMu.Lock()
	defer h.persistMu.Unlock()
	_ = files.Put(context.Background(), bridgeStoreKey(tenant), raw, "application/json")
}

func (h *ExternalBridgeHub) Overview() ExternalBridgeOverview {
	h.mu.Lock()
	h.ensureDefaultsLocked()
	roomCounts := map[string]int{}
	rooms := make([]ExternalBridgeRoom, 0, min(len(h.roomOrder), 24))
	for i := len(h.roomOrder) - 1; i >= 0; i-- {
		chID := h.roomOrder[i]
		if rm, ok := h.rooms[chID]; ok {
			roomCounts[rm.Provider]++
			if len(rooms) < 24 {
				rooms = append(rooms, rm)
			}
		}
	}
	bridges := make([]ExternalBridgeConfig, 0, len(supportedBridgeProviders))
	for _, p := range supportedBridgeProviders {
		cfg := h.configs[p]
		cfg.ActiveRooms = roomCounts[p]
		cfg.WebhookPath = "/v1/im/webhooks/" + p + "?tenant=" + url.QueryEscape(h.tenant)
		bridges = append(bridges, cfg)
	}
	deliveries := make([]ExternalBridgeDelivery, 0, len(h.deliveries))
	for i := len(h.deliveries) - 1; i >= 0; i-- {
		d := h.deliveries[i]
		d.Refs = slices.Clone(d.Refs)
		d.Attachments = slices.Clone(d.Attachments)
		deliveries = append(deliveries, d)
	}
	h.mu.Unlock()
	return ExternalBridgeOverview{
		Tenant:     h.tenant,
		Bridges:    bridges,
		Rooms:      rooms,
		Deliveries: deliveries,
	}
}

func (h *ExternalBridgeHub) Config(provider string) (ExternalBridgeConfig, bool) {
	p, ok := NormalizeBridgeProvider(provider)
	if !ok {
		return ExternalBridgeConfig{}, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ensureDefaultsLocked()
	cfg := h.configs[p]
	for _, rm := range h.rooms {
		if rm.Provider == p {
			cfg.ActiveRooms++
		}
	}
	cfg.WebhookPath = "/v1/im/webhooks/" + p + "?tenant=" + url.QueryEscape(h.tenant)
	return cfg, true
}

func (h *ExternalBridgeHub) DefaultControllerForChannel(channelID string) string {
	kind, _ := inferChannelBinding(channelID)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ensureDefaultsLocked()
	if cfg, ok := h.configs[kind]; ok && (cfg.DefaultController == "ai" || cfg.DefaultController == "human") {
		return cfg.DefaultController
	}
	return "ai"
}

func (h *ExternalBridgeHub) UpdateConfig(provider string, req ExternalBridgeUpdateRequest) (ExternalBridgeConfig, *platform.Error) {
	p, ok := NormalizeBridgeProvider(provider)
	if !ok {
		return ExternalBridgeConfig{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Unsupported external IM provider")
	}
	if req.OutboundURL != nil {
		cleanURL := strings.TrimSpace(*req.OutboundURL)
		if cleanURL != "" {
			parsed, err := url.Parse(cleanURL)
			if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
				return ExternalBridgeConfig{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Outbound webhook URL must be a valid HTTP or HTTPS URL")
			}
		}
	}
	h.mu.Lock()
	h.ensureDefaultsLocked()
	cfg := h.configs[p]
	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	}
	if req.DefaultController != nil {
		ctrl := strings.ToLower(strings.TrimSpace(*req.DefaultController))
		if ctrl == "ai" || ctrl == "human" {
			cfg.DefaultController = ctrl
		}
	}
	if req.OutboundURL != nil {
		cfg.OutboundURL = strings.TrimSpace(*req.OutboundURL)
	}
	if req.RotateToken {
		cfg.VerifyToken = newBridgeToken()
	}
	h.configs[p] = cfg
	activeRooms := 0
	for _, rm := range h.rooms {
		if rm.Provider == p {
			activeRooms++
		}
	}
	cfg.ActiveRooms = activeRooms
	cfg.WebhookPath = "/v1/im/webhooks/" + p + "?tenant=" + url.QueryEscape(h.tenant)
	h.mu.Unlock()
	h.persist()
	return cfg, nil
}

func (h *ExternalBridgeHub) upsertRoom(provider string, in ExternalBridgeInboundInput, now time.Time) ExternalBridgeRoom {
	extKey := cmp.Or(strings.TrimSpace(in.ExternalRoomID), strings.TrimSpace(in.SenderID), strings.TrimSpace(in.Contact), strings.TrimSpace(in.SenderName), "default")
	chID := externalChannelID(provider, extKey)
	h.mu.Lock()
	h.ensureDefaultsLocked()
	rm, exists := h.rooms[chID]
	if !exists {
		rm = ExternalBridgeRoom{
			ChannelID:      chID,
			Provider:       provider,
			ExternalRoomID: extKey,
		}
		for len(h.roomOrder) >= maxBridgeRoomsKept {
			oldest := h.roomOrder[0]
			h.roomOrder = h.roomOrder[1:]
			delete(h.rooms, oldest)
		}
		h.roomOrder = append(h.roomOrder, chID)
	}
	if v := strings.TrimSpace(in.RoomTitle); v != "" {
		rm.RoomTitle = v
	}
	if v := strings.TrimSpace(in.SenderID); v != "" {
		rm.SenderID = v
	}
	if v := strings.TrimSpace(in.SenderName); v != "" {
		rm.SenderName = v
	} else if rm.SenderName == "" {
		rm.SenderName = cmp.Or(strings.TrimSpace(in.SenderID), "客户")
	}
	if v := strings.TrimSpace(in.Organization); v != "" {
		rm.Organization = v
	}
	if v := strings.TrimSpace(in.Contact); v != "" {
		rm.Contact = v
	}
	if v := strings.TrimSpace(in.SessionWebhook); v != "" {
		rm.SessionWebhook = v
	}
	rm.UpdatedAt = now
	h.rooms[chID] = rm

	h.mu.Unlock()
	h.persist()
	return rm
}

func (h *ExternalBridgeHub) recordInbound(provider string, now time.Time) {
	h.mu.Lock()
	h.ensureDefaultsLocked()
	cfg := h.configs[provider]
	cfg.InboundCount++
	ts := now
	cfg.LastInboundAt = &ts
	h.configs[provider] = cfg
	h.mu.Unlock()
	h.persist()
}

func (h *ExternalBridgeHub) markRoomInitialized(chID string) bool {
	h.mu.Lock()
	rm, ok := h.rooms[chID]
	if !ok || rm.ChannelInit {
		h.mu.Unlock()
		return false
	}
	rm.ChannelInit = true
	h.rooms[chID] = rm
	h.mu.Unlock()
	h.persist()
	return true
}

func formatProviderOutboundBody(provider, speaker, role, body string, refs []string, attachments []protocol.MessageAttachment, room ExternalBridgeRoom) []byte {
	prefix := ""
	if role == "human" && strings.TrimSpace(speaker) != "" {
		prefix = fmt.Sprintf("【客服专员 · %s】\n", strings.TrimSpace(speaker))
	}
	var attLines []string
	for _, att := range attachments {
		if strings.TrimSpace(att.Name) != "" {
			attLines = append(attLines, fmt.Sprintf("📎 %s", strings.TrimSpace(att.Name)))
		}
	}
	coreText := strings.TrimSpace(body)
	if len(attLines) > 0 {
		if coreText != "" {
			coreText += "\n"
		}
		coreText += strings.Join(attLines, "\n")
	}
	fullText := prefix + coreText
	var payload any
	switch provider {
	case BridgeWeCom:
		payload = map[string]any{
			"msgtype": "markdown",
			"chatid":  room.ExternalRoomID,
			"markdown": map[string]any{
				"content": fullText,
			},
		}
	case BridgeFeishu:
		payload = map[string]any{
			"msg_type": "text",
			"chat_id":  room.ExternalRoomID,
			"content": map[string]any{
				"text": fullText,
			},
		}
	case BridgeDingTalk:
		payload = map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]any{
				"title": cmp.Or(room.RoomTitle, "在线客服回复"),
				"text":  fullText,
			},
		}
	default:
		payload = map[string]any{
			"provider":       provider,
			"channelId":      room.ChannelID,
			"externalRoomId": room.ExternalRoomID,
			"role":           role,
			"speaker":        speaker,
			"body":           strings.TrimSpace(body),
			"refs":           refs,
			"attachments":    attachments,
		}
	}
	raw, _ := json.Marshal(payload)
	return raw
}

func guardedBridgeHTTPClient() *http.Client {
	dialer := actions.GuardedDialer(true)
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DialContext: dialer.DialContext,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (h *ExternalBridgeHub) DeliverOutbound(ctx context.Context, channelID, role, speaker, body string, refs []string, now time.Time, atts ...[]protocol.MessageAttachment) {
	var attachments []protocol.MessageAttachment
	if len(atts) > 0 {
		attachments = slices.Clone(atts[0])
	}
	cleanBody := strings.TrimSpace(body)
	if (cleanBody == "" && len(attachments) == 0) || !strings.HasPrefix(channelID, "EXT-") {
		return
	}
	provider, _ := inferChannelBinding(channelID)
	h.mu.Lock()
	h.ensureDefaultsLocked()
	cfg := h.configs[provider]
	room, hasRoom := h.rooms[channelID]
	if !hasRoom {
		room = ExternalBridgeRoom{ChannelID: channelID, Provider: provider, ExternalRoomID: channelID}
	}
	targetURL := cmp.Or(strings.TrimSpace(room.SessionWebhook), strings.TrimSpace(cfg.OutboundURL))
	h.mu.Unlock()

	rec := ExternalBridgeDelivery{
		ID:             randomID("ebd"),
		Provider:       provider,
		ChannelID:      channelID,
		ExternalRoomID: room.ExternalRoomID,
		Role:           role,
		Speaker:        speaker,
		Body:           cleanBody,
		Refs:           slices.Clone(refs),
		Attachments:    attachments,
		Status:         "recorded",
		At:             now,
	}

	if targetURL != "" {
		rawPayload := formatProviderOutboundBody(provider, speaker, role, cleanBody, refs, attachments, room)
		reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetURL, bytes.NewReader(rawPayload))
		if err != nil {
			cancel()
			rec.Status = "failed"
			rec.Error = err.Error()
		} else {
			httpReq.Header.Set("Content-Type", "application/json")
			httpReq.Header.Set("X-Platform-Provider", provider)
			httpReq.Header.Set("X-Platform-Channel", channelID)
			resp, doErr := guardedBridgeHTTPClient().Do(httpReq)
			cancel()
			if doErr != nil {
				rec.Status = "failed"
				rec.Error = doErr.Error()
			} else {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				_ = resp.Body.Close()
				rec.StatusCode = resp.StatusCode
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					rec.Status = "delivered"
				} else {
					rec.Status = "failed"
					rec.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
				}
			}
		}
	}

	h.mu.Lock()
	c := h.configs[provider]
	c.OutboundCount++
	ts := now
	c.LastOutboundAt = &ts
	h.configs[provider] = c
	h.deliveries = append(h.deliveries, rec)
	if len(h.deliveries) > maxBridgeDeliveriesKept {
		h.deliveries = h.deliveries[len(h.deliveries)-maxBridgeDeliveriesKept:]
	}
	h.mu.Unlock()
	h.persist()
}

func extractBridgeToken(r *http.Request, bodyToken string) string {
	for _, candidate := range []string{
		bodyToken,
		r.Header.Get("X-Bridge-Token"),
		strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "),
		r.URL.Query().Get("token"),
		r.URL.Query().Get("verify_token"),
	} {
		if clean := strings.TrimSpace(candidate); clean != "" {
			return clean
		}
	}
	return ""
}

type parsedBridgeWebhook struct {
	Challenge string
	BodyToken string
	Input     ExternalBridgeInboundInput
	Ignore    bool
}

type wecomXMLPacket struct {
	XMLName      xml.Name `xml:"xml"`
	ToUserName   string   `xml:"ToUserName"`
	FromUserName string   `xml:"FromUserName"`
	MsgType      string   `xml:"MsgType"`
	Content      string   `xml:"Content"`
	MsgId        string   `xml:"MsgId"`
	ChatId       string   `xml:"ChatId"`
	SenderName   string   `xml:"SenderName"`
	Token        string   `xml:"Token"`
}

func parseInboundBridgePayload(provider string, raw []byte) (parsedBridgeWebhook, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return parsedBridgeWebhook{}, fmt.Errorf("empty webhook payload")
	}
	if trimmed[0] == '<' {
		var pkt wecomXMLPacket
		if err := xml.Unmarshal(trimmed, &pkt); err != nil {
			return parsedBridgeWebhook{}, err
		}
		if pkt.MsgType != "" && pkt.MsgType != "text" {
			return parsedBridgeWebhook{BodyToken: pkt.Token, Ignore: true}, nil
		}
		body := strings.TrimSpace(pkt.Content)
		return parsedBridgeWebhook{
			BodyToken: strings.TrimSpace(pkt.Token),
			Input: ExternalBridgeInboundInput{
				EventID:        cmp.Or(strings.TrimSpace(pkt.MsgId), randomID("wx")),
				ExternalRoomID: cmp.Or(strings.TrimSpace(pkt.ChatId), strings.TrimSpace(pkt.FromUserName)),
				SenderID:       strings.TrimSpace(pkt.FromUserName),
				SenderName:     cmp.Or(strings.TrimSpace(pkt.SenderName), strings.TrimSpace(pkt.FromUserName)),
				Body:           body,
				CloseSession:   body == "#结束会话" || body == "/close",
			},
		}, nil
	}

	var doc map[string]any
	if err := json.Unmarshal(trimmed, &doc); err != nil {
		return parsedBridgeWebhook{}, err
	}
	str := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	subMap := func(m map[string]any, k string) map[string]any {
		out, _ := m[k].(map[string]any)
		return out
	}

	hdr := subMap(doc, "header")
	bodyToken := cmp.Or(str(doc, "token", "verifyToken"), str(hdr, "token"))
	if typ := str(doc, "type"); typ == "url_verification" || (str(doc, "challenge") != "" && str(doc, "body") == "" && subMap(doc, "event") == nil && subMap(doc, "text") == nil) {
		return parsedBridgeWebhook{
			Challenge: str(doc, "challenge"),
			BodyToken: bodyToken,
		}, nil
	}

	var in ExternalBridgeInboundInput
	_ = json.Unmarshal(trimmed, &in)

	switch provider {
	case BridgeFeishu:
		evt := subMap(doc, "event")
		msg := subMap(evt, "message")
		sender := subMap(evt, "sender")
		senderIDMap := subMap(sender, "sender_id")
		if hdr != nil {
			in.EventID = cmp.Or(in.EventID, str(hdr, "event_id"))
		}
		if msg != nil {
			in.EventID = cmp.Or(in.EventID, str(msg, "message_id"))
			in.ExternalRoomID = cmp.Or(in.ExternalRoomID, str(msg, "chat_id"))
			if rawContent := str(msg, "content"); rawContent != "" && in.Body == "" {
				var cObj map[string]any
				if json.Unmarshal([]byte(rawContent), &cObj) == nil {
					in.Body = strings.TrimSpace(feishuMentionTagRe.ReplaceAllString(str(cObj, "text"), ""))
				} else {
					in.Body = rawContent
				}
			}
		}
		if senderIDMap != nil {
			in.SenderID = cmp.Or(in.SenderID, str(senderIDMap, "open_id", "user_id", "union_id"))
		}
		in.SenderName = cmp.Or(in.SenderName, str(sender, "sender_name", "name"), in.SenderID)

	case BridgeDingTalk:
		txt := subMap(doc, "text")
		in.EventID = cmp.Or(in.EventID, str(doc, "msgId"))
		in.ExternalRoomID = cmp.Or(in.ExternalRoomID, str(doc, "conversationId", "openConversationId"))
		in.RoomTitle = cmp.Or(in.RoomTitle, str(doc, "conversationTitle"))
		in.SenderID = cmp.Or(in.SenderID, str(doc, "senderStaffId", "senderId"))
		in.SenderName = cmp.Or(in.SenderName, str(doc, "senderNick"), in.SenderID)
		in.SessionWebhook = cmp.Or(in.SessionWebhook, str(doc, "sessionWebhook"))
		if txt != nil && in.Body == "" {
			in.Body = str(txt, "content")
		}

	case BridgeWeCom:
		from := subMap(doc, "from")
		txt := subMap(doc, "text")
		in.EventID = cmp.Or(in.EventID, str(doc, "msgid", "msg_id"))
		in.ExternalRoomID = cmp.Or(in.ExternalRoomID, str(doc, "chatid", "external_userid"))
		if from != nil {
			in.SenderID = cmp.Or(in.SenderID, str(from, "userid", "external_userid"))
			in.SenderName = cmp.Or(in.SenderName, str(from, "name", "alias"))
		}
		in.SenderID = cmp.Or(in.SenderID, str(doc, "external_userid", "userid"))
		in.SenderName = cmp.Or(in.SenderName, str(doc, "sender_name"), in.SenderID)
		if txt != nil && in.Body == "" {
			in.Body = str(txt, "content")
		}
		in.Body = cmp.Or(in.Body, str(doc, "content"))
	}

	in.EventID = cmp.Or(strings.TrimSpace(in.EventID), randomID("imev"))
	in.SenderName = cmp.Or(strings.TrimSpace(in.SenderName), strings.TrimSpace(in.SenderID), "外部客户")
	in.ExternalRoomID = cmp.Or(strings.TrimSpace(in.ExternalRoomID), strings.TrimSpace(in.SenderID), in.SenderName)
	trimmedBody := strings.TrimSpace(in.Body)
	if trimmedBody == "#结束会话" || trimmedBody == "/close" {
		in.CloseSession = true
	}
	return parsedBridgeWebhook{
		BodyToken: bodyToken,
		Input:     in,
	}, nil
}

func (e Engine) ensureExternalBridgeChannel(ctx context.Context, operator platform.Member, hub *ExternalBridgeHub, room ExternalBridgeRoom) {
	if !hub.markRoomInitialized(room.ChannelID) || e.Tools.Host == nil {
		return
	}
	now := e.now()
	groupLabel := bridgeDisplayGroup(room.Provider)
	displayTarget := cmp.Or(strings.TrimSpace(room.RoomTitle), strings.TrimSpace(room.SenderName), room.ExternalRoomID)
	var descParts []string
	descParts = append(descParts, groupLabel+"外部会话")
	if room.Organization != "" {
		descParts = append(descParts, room.Organization)
	}
	if room.Contact != "" {
		descParts = append(descParts, room.Contact)
	}
	createSub := &pb.Submission{
		TenantId:       e.Tools.Host.TenantID(),
		PrincipalId:    operator.ID,
		Authority:      protocol.WorkApp,
		IdempotencyKey: "extbridge-create:" + room.ChannelID,
		Target:         &pb.EntityRef{Type: protocol.WorkChannelType, Id: room.ChannelID},
		Schema:         &pb.SchemaRef{Name: protocol.SchemaChannelCreate, Version: 1},
		Payload: platform.Raw(map[string]any{
			"name":        fmt.Sprintf("%s · %s", groupLabel, displayTarget),
			"description": strings.Join(descParts, " · "),
			"kind":        "open",
		}),
	}
	_, _, _ = e.Tools.Host.SubmitModelAction(ctx, operator, createSub, now)

	prefSub := &pb.Submission{
		TenantId:       e.Tools.Host.TenantID(),
		PrincipalId:    operator.ID,
		Authority:      protocol.WorkApp,
		IdempotencyKey: "extbridge-pref:" + room.ChannelID + ":" + operator.ID,
		Target:         &pb.EntityRef{Type: protocol.WorkChannelType, Id: room.ChannelID},
		Schema:         &pb.SchemaRef{Name: protocol.SchemaChannelPreference, Version: 1},
		Payload: platform.Raw(map[string]any{
			"group": groupLabel,
		}),
	}
	_, _, _ = e.Tools.Host.SubmitModelAction(ctx, operator, prefSub, now)
}

func (e Engine) IngestExternalBridgeMessage(
	ctx context.Context,
	tenant string,
	operator platform.Member,
	provider string,
	in ExternalBridgeInboundInput,
) (ExternalBridgeWebhookAnswer, *platform.Error) {
	p, ok := NormalizeBridgeProvider(provider)
	if !ok {
		return ExternalBridgeWebhookAnswer{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Unsupported external IM provider")
	}
	hub := ExternalBridgeHubFor(tenant)
	cfg, _ := hub.Config(p)
	if !cfg.Enabled {
		return ExternalBridgeWebhookAnswer{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "External IM bridge is disabled")
	}
	cleanBody := strings.TrimSpace(in.Body)
	isCloseCmd := cleanBody == "#结束会话" || cleanBody == "/close"
	if isCloseCmd {
		in.CloseSession = true
	}
	if cleanBody == "" && len(in.Refs) == 0 && !in.CloseSession {
		return ExternalBridgeWebhookAnswer{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Inbound message body is required")
	}

	now := e.now()
	room := hub.upsertRoom(p, in, now)
	e.ensureExternalBridgeChannel(ctx, operator, hub, room)

	s := HubFor(tenant).GetOrCreate(room.ChannelID, now)
	if s.Snapshot().Closed && !in.CloseSession {
		s.Reopen(cfg.DefaultController, now)
	}
	hydrateKey := strings.TrimSpace(strings.Join([]string{room.SenderName, room.Organization, room.Contact}, " "))
	if !s.Snapshot().Hydrated && hydrateKey != "" {
		e.HandleInput(ctx, operator, s, ConversationInput{
			Type:             "session.hydrate",
			ChannelKind:      p,
			ChannelID:        room.ChannelID,
			Counterparty:     hydrateKey,
			TargetController: cfg.DefaultController,
		})
	}

	deduplicated := false
	if (!isCloseCmd && cleanBody != "") || len(in.Refs) > 0 {
		evtID := cmp.Or(strings.TrimSpace(in.EventID), randomID("imev"))
		dedupKey := "ext:" + p + ":" + evtID
		sum := sha256.Sum256([]byte(tenant + "/" + room.ChannelID + "/" + dedupKey))
		msgID := "MSG-EXT-" + strings.ToUpper(hex.EncodeToString(sum[:6]))
		deduplicated = s.HasIngested(msgID)
		sub := &pb.Submission{
			TenantId:       tenant,
			PrincipalId:    operator.ID,
			Authority:      protocol.WorkApp,
			IdempotencyKey: "extbridge-msg:" + room.ChannelID + ":" + dedupKey,
			Target:         &pb.EntityRef{Type: protocol.WorkMessageType, Id: msgID},
			Schema:         &pb.SchemaRef{Name: protocol.SchemaMessageIngestExternal, Version: 1},
			Payload: platform.Raw(map[string]any{
				"externalSystem":  p,
				"externalEventId": evtID,
				"channel":         room.ChannelID,
				"senderId":        "visitor:" + room.SenderName,
				"senderName":      room.SenderName,
				"body":            cleanBody,
				"refs":            in.Refs,
			}),
		}
		if e.Tools.Host != nil {
			if _, refusal, _ := e.Tools.Host.SubmitModelAction(ctx, operator, sub, now); refusal != nil {
				return ExternalBridgeWebhookAnswer{}, refusal
			}
		}
	}
	if !deduplicated {
		hub.recordInbound(p, now)
	}

	snap := s.Snapshot()
	if in.CloseSession {
		snap = e.CloseSession(ctx, operator, s)
	}
	return ExternalBridgeWebhookAnswer{
		OK:           true,
		Provider:     p,
		ChannelID:    room.ChannelID,
		SessionID:    room.ChannelID,
		Controller:   snap.Controller,
		Deduplicated: deduplicated,
		Closed:       snap.Closed,
		Summary:      snap.Summary,
	}, nil
}

func ServeExternalBridgeVerify(
	w http.ResponseWriter,
	r *http.Request,
	tenant, provider string,
	replyErr func(http.ResponseWriter, *platform.Error),
	writeOut func(http.ResponseWriter, int, any),
) {
	p, ok := NormalizeBridgeProvider(provider)
	if !ok {
		replyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Provider not found"})
		return
	}
	cfg, _ := ExternalBridgeHubFor(tenant).Config(p)
	if !cfg.Enabled {
		replyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "External IM bridge is disabled"))
		return
	}
	if !tokenMatches(cfg.VerifyToken, extractBridgeToken(r, "")) {
		writeOut(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{"message": "Invalid bridge token"}})
		return
	}
	if echo := r.URL.Query().Get("echostr"); echo != "" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(echo))
		return
	}
	if ch := r.URL.Query().Get("challenge"); ch != "" {
		writeOut(w, http.StatusOK, map[string]string{"challenge": ch})
		return
	}
	writeOut(w, http.StatusOK, map[string]any{"ok": true, "provider": p})
}

func ServeExternalBridgeWebhook(
	w http.ResponseWriter,
	r *http.Request,
	tenant, provider string,
	operator platform.Member,
	engine Engine,
	replyErr func(http.ResponseWriter, *platform.Error),
	writeOut func(http.ResponseWriter, int, any),
) {
	p, ok := NormalizeBridgeProvider(provider)
	if !ok {
		replyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Provider not found"})
		return
	}
	cfg, _ := ExternalBridgeHubFor(tenant).Config(p)
	if !cfg.Enabled {
		replyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "External IM bridge is disabled"))
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		replyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Invalid webhook payload"))
		return
	}
	parsed, err := parseInboundBridgePayload(p, raw)
	if err != nil {
		replyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Malformed webhook payload"))
		return
	}
	if !tokenMatches(cfg.VerifyToken, extractBridgeToken(r, parsed.BodyToken)) {
		writeOut(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{"message": "Invalid bridge token"}})
		return
	}
	if parsed.Challenge != "" {
		writeOut(w, http.StatusOK, map[string]string{"challenge": parsed.Challenge})
		return
	}
	if parsed.Ignore {
		writeOut(w, http.StatusOK, map[string]any{"ok": true, "ignored": true})
		return
	}
	ans, refusal := engine.IngestExternalBridgeMessage(r.Context(), tenant, operator, p, parsed.Input)
	if refusal != nil {
		replyErr(w, refusal)
		return
	}
	writeOut(w, http.StatusOK, ans)
}

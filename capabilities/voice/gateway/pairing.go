package gateway

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	defaultPairingTTL = 5 * time.Minute
	maxPairingTTL     = 15 * time.Minute
)

var (
	ErrPairingNotFound = errors.New("voice pairing: code not found")
	ErrPairingExpired  = errors.New("voice pairing: code expired")
	ErrPairingUsed     = errors.New("voice pairing: code already used")
	ErrDeviceNotFound  = errors.New("voice pairing: device not found")
)

// PairingSession is a short-lived, single-use onboarding token for a phone or gateway.
type PairingSession struct {
	Code      string    `json:"code"`
	Tenant    string    `json:"tenant"`
	Member    string    `json:"member"`
	Realm     string    `json:"realm"`
	Server    string    `json:"server"`
	Transport string    `json:"transport"`
	QRPayload string    `json:"qrPayload"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	Used      bool      `json:"used"`
}

// ClaimSimLine describes one SIM slot / number confirmed by the user on the device.
type ClaimSimLine struct {
	Number               string   `json:"number"`
	SimSlot              string   `json:"simSlot,omitempty"`
	Scope                Scope    `json:"scope"`
	Members              []string `json:"members,omitempty"`
	AllowInboundBusiness bool     `json:"allowInboundBusiness,omitempty"`
}

// ClaimRequest is submitted by the phone client after scanning the pairing QR code.
type ClaimRequest struct {
	DeviceName    string         `json:"deviceName,omitempty"`
	MaxConcurrent int            `json:"maxConcurrent,omitempty"`
	Lines         []ClaimSimLine `json:"lines"`
}

// ClaimedDevice returns the newly provisioned device, lines, and one-time SIP credentials.
// Credentials are never returned again by /status or /v1/voice/my-phone.
type ClaimedDevice struct {
	Device      Device `json:"device"`
	Lines       []Line `json:"lines"`
	Realm       string `json:"realm"`
	Server      string `json:"server"`
	Transport   string `json:"transport"`
	SIPUsername string `json:"sipUsername"`
	SIPPassword string `json:"sipPassword"`
}

// RotatedCredentials is returned once after rotating a device's SIP password.
type RotatedCredentials struct {
	DeviceID    string `json:"deviceId"`
	SIPUsername string `json:"sipUsername"`
	SIPPassword string `json:"sipPassword"`
}

// PairingManager manages single-use QR pairings, credential provisioning, rotation,
// and revocation on top of the gateway and directory.
type PairingManager struct {
	gw        *Gateway
	dir       *Directory
	server    string
	transport string
	now       func() time.Time

	mu       sync.Mutex
	sessions map[string]*PairingSession
	owners   map[string]string // deviceID -> creator/owner member
}

func NewPairingManager(gw *Gateway, dir *Directory, server, transport string) *PairingManager {
	if transport == "" {
		transport = "udp"
	}
	return &PairingManager{
		gw:        gw,
		dir:       dir,
		server:    strings.TrimSpace(server),
		transport: strings.ToLower(strings.TrimSpace(transport)),
		now:       time.Now,
		sessions:  map[string]*PairingSession{},
		owners:    map[string]string{},
	}
}

func (pm *PairingManager) serverAddress() string {
	if pm.server != "" {
		return pm.server
	}
	if pm.gw != nil {
		pm.gw.mu.Lock()
		addr := pm.gw.listenAddr
		pm.gw.mu.Unlock()
		return addr
	}
	return ""
}

func (pm *PairingManager) realm() string {
	if pm.gw == nil {
		return ""
	}
	return pm.gw.cfg.Realm
}

func (pm *PairingManager) CreatePairing(tenant, member string, ttl time.Duration) (PairingSession, error) {
	tenant = strings.TrimSpace(tenant)
	member = strings.TrimSpace(member)
	if member == "" {
		return PairingSession{}, ErrForbidden
	}
	if ttl <= 0 {
		ttl = defaultPairingTTL
	}
	if ttl > maxPairingTTL {
		ttl = maxPairingTTL
	}
	code, err := randomCode(10)
	if err != nil {
		return PairingSession{}, err
	}
	now := pm.now()
	exp := now.Add(ttl)
	srv := pm.serverAddress()
	qrData, _ := json.Marshal(map[string]any{
		"v":         1,
		"code":      code,
		"realm":     pm.realm(),
		"server":    srv,
		"transport": pm.transport,
		"expiresAt": exp.UTC().Format(time.RFC3339),
	})
	sess := &PairingSession{
		Code:      code,
		Tenant:    tenant,
		Member:    member,
		Realm:     pm.realm(),
		Server:    srv,
		Transport: pm.transport,
		QRPayload: string(qrData),
		CreatedAt: now,
		ExpiresAt: exp,
	}
	pm.mu.Lock()
	pm.pruneLocked(now)
	pm.sessions[code] = sess
	pm.mu.Unlock()
	return *sess, nil
}

func (pm *PairingManager) ClaimPairing(code string, req ClaimRequest) (ClaimedDevice, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return ClaimedDevice{}, ErrPairingNotFound
	}
	if len(req.Lines) == 0 {
		return ClaimedDevice{}, errors.New("voice pairing: at least one SIM line must be confirmed")
	}

	pm.mu.Lock()
	defer pm.mu.Unlock()
	now := pm.now()
	sess, ok := pm.sessions[code]
	if !ok {
		return ClaimedDevice{}, ErrPairingNotFound
	}
	if sess.Used {
		return ClaimedDevice{}, ErrPairingUsed
	}
	if !now.Before(sess.ExpiresAt) {
		delete(pm.sessions, code)
		return ClaimedDevice{}, ErrPairingExpired
	}

	suffix, err := randomCode(6)
	if err != nil {
		return ClaimedDevice{}, err
	}
	devID := "dev-" + strings.ToLower(suffix)
	trunk := "vsa-" + strings.ToLower(suffix)
	password, err := randomSecret(24)
	if err != nil {
		return ClaimedDevice{}, err
	}
	maxConc := req.MaxConcurrent
	if maxConc <= 0 {
		maxConc = 1
	}
	dev := Device{
		ID:            devID,
		Tenant:        sess.Tenant,
		Trunk:         trunk,
		MaxConcurrent: maxConc,
	}

	newLines := make([]Line, 0, len(req.Lines))
	for i, l := range req.Lines {
		scope := l.Scope
		if scope == "" {
			scope = ScopePersonal
		}
		line := Line{
			ID:                   fmt.Sprintf("%s-line-%d", devID, i+1),
			Tenant:               sess.Tenant,
			DeviceID:             devID,
			Number:               strings.TrimSpace(l.Number),
			SimSlot:              strings.TrimSpace(l.SimSlot),
			Scope:                scope,
			Enabled:              true,
			AllowInboundBusiness: l.AllowInboundBusiness,
		}
		if scope == ScopePersonal {
			line.Owner = sess.Member
		} else {
			members := dedupeTrim(append([]string{sess.Member}, l.Members...))
			line.Members = members
		}
		newLines = append(newLines, line)
	}

	// Atomically validate and apply to Directory and Gateway.
	devices := append(pm.dir.Devices(), dev)
	lines := append(pm.dir.Lines(), newLines...)
	if err := pm.dir.Set(devices, lines); err != nil {
		return ClaimedDevice{}, err
	}
	if err := pm.applyGatewayTrunks(func(trunks map[string]string, dialing map[string]TrunkDialing) {
		trunks[trunk] = password
	}); err != nil {
		// Roll back directory if gateway update failed.
		_ = pm.dir.Set(devices[:len(devices)-1], lines[:len(lines)-len(newLines)])
		return ClaimedDevice{}, err
	}
	pm.gw.SetTrunkLimits(pm.dir.DeviceLimits())
	sess.Used = true
	pm.owners[devID] = sess.Member

	return ClaimedDevice{
		Device:      dev,
		Lines:       newLines,
		Realm:       pm.realm(),
		Server:      pm.serverAddress(),
		Transport:   pm.transport,
		SIPUsername: trunk,
		SIPPassword: password,
	}, nil
}

func (pm *PairingManager) canManageDeviceLocked(tenant, actor, deviceID string, isAdmin bool) (Device, error) {
	if actor == "" {
		return Device{}, ErrForbidden
	}
	var target Device
	found := false
	for _, dev := range pm.dir.Devices() {
		if dev.ID == deviceID {
			target = dev
			found = true
			break
		}
	}
	if !found {
		return Device{}, ErrDeviceNotFound
	}
	if !sameTenant(tenant, target.Tenant) {
		return Device{}, ErrForbidden
	}
	if isAdmin {
		return target, nil
	}
	if owner := pm.owners[deviceID]; owner != "" && owner == actor {
		return target, nil
	}
	for _, line := range pm.dir.Lines() {
		if line.DeviceID == deviceID && line.Scope == ScopePersonal && line.Owner == actor {
			return target, nil
		}
	}
	return Device{}, ErrForbidden
}

// RotateDevice issues a new high-entropy SIP password and evicts the old registration.
func (pm *PairingManager) RotateDevice(tenant, actor, deviceID string, isAdmin bool) (RotatedCredentials, error) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	dev, err := pm.canManageDeviceLocked(tenant, actor, deviceID, isAdmin)
	if err != nil {
		return RotatedCredentials{}, err
	}
	password, err := randomSecret(24)
	if err != nil {
		return RotatedCredentials{}, err
	}
	if err := pm.applyGatewayTrunks(func(trunks map[string]string, dialing map[string]TrunkDialing) {
		trunks[dev.Trunk] = password
	}); err != nil {
		return RotatedCredentials{}, err
	}
	return RotatedCredentials{DeviceID: dev.ID, SIPUsername: dev.Trunk, SIPPassword: password}, nil
}

// RevokeDevice removes the device and all its lines, revoking SIP credentials immediately.
func (pm *PairingManager) RevokeDevice(tenant, actor, deviceID string, isAdmin bool) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	dev, err := pm.canManageDeviceLocked(tenant, actor, deviceID, isAdmin)
	if err != nil {
		return err
	}
	var keptDevices []Device
	for _, d := range pm.dir.Devices() {
		if d.ID != dev.ID {
			keptDevices = append(keptDevices, d)
		}
	}
	var keptLines []Line
	for _, l := range pm.dir.Lines() {
		if l.DeviceID != dev.ID {
			keptLines = append(keptLines, l)
		}
	}
	if err := pm.dir.Set(keptDevices, keptLines); err != nil {
		return err
	}
	if err := pm.applyGatewayTrunks(func(trunks map[string]string, dialing map[string]TrunkDialing) {
		delete(trunks, dev.Trunk)
		delete(dialing, dev.Trunk)
	}); err != nil {
		return err
	}
	pm.gw.SetTrunkLimits(pm.dir.DeviceLimits())
	delete(pm.owners, dev.ID)
	return nil
}

func (pm *PairingManager) applyGatewayTrunks(edit func(trunks map[string]string, dialing map[string]TrunkDialing)) error {
	pm.gw.mu.Lock()
	trunks := maps.Clone(pm.gw.cfg.Trunks)
	dialing := maps.Clone(pm.gw.cfg.Dialing)
	pm.gw.mu.Unlock()
	if trunks == nil {
		trunks = map[string]string{}
	}
	if dialing == nil {
		dialing = map[string]TrunkDialing{}
	}
	edit(trunks, dialing)
	return pm.gw.SetTrunks(trunks, dialing)
}

func (pm *PairingManager) pruneLocked(now time.Time) {
	for code, sess := range pm.sessions {
		if sess.Used || !now.Before(sess.ExpiresAt) {
			delete(pm.sessions, code)
		}
	}
}

func randomCode(length int) (string, error) {
	raw := make([]byte, length)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	encoded := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
	if len(encoded) > length {
		encoded = encoded[:length]
	}
	return encoded, nil
}

func randomSecret(numBytes int) (string, error) {
	raw := make([]byte, numBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// MyPhoneView is the member-scoped "My Phone" workspace snapshot (zero SIP jargon).
type MyPhoneView struct {
	Configured bool               `json:"configured"`
	Preference OutboundPreference `json:"preference"`
	Devices    []DeviceStatus     `json:"devices"`
	Lines      []LineStatus       `json:"lines"`
}

// MyPhone builds the member-scoped view of personal devices, authorized lines, and default outbound preference.
func MyPhone(g *Gateway, dir *Directory, tenant, member string) MyPhoneView {
	view := MyPhoneView{
		Configured: g != nil && dir != nil,
		Preference: OutboundPreference{Mode: PreferenceAuto},
		Devices:    []DeviceStatus{},
		Lines:      []LineStatus{},
	}
	if g == nil || dir == nil || member == "" {
		return view
	}
	view.Preference = dir.MemberPreference(tenant, member)
	snap := g.Status(dir)
	visibleDevices := map[string]bool{}
	for _, line := range snap.Lines {
		if !sameTenant(tenant, line.Tenant) {
			continue
		}
		if (line.Scope == ScopePersonal && line.Owner == member) ||
			(line.Scope == ScopeShared && slices.Contains(line.Members, member)) {
			view.Lines = append(view.Lines, line)
			visibleDevices[line.DeviceID] = true
		}
	}
	for _, dev := range snap.Devices {
		if sameTenant(tenant, dev.Tenant) && visibleDevices[dev.ID] {
			view.Devices = append(view.Devices, dev)
		}
	}
	return view
}

// ControlHandler exposes /healthz, /status, and authenticated /v1/voice/... endpoints
// for pairing, rotation, revocation, and the member "My Phone" workbench.
func ControlHandler(g *Gateway, dir *Directory, pm *PairingManager, controlToken string) http.Handler {
	return ControlHandlerWithIntelligence(g, dir, pm, nil, controlToken)
}

// ControlHandlerWithIntelligence exposes /healthz, /status, /v1/voice/my-phone,
// pairing/device management, missed-call inbox callbacks, and post-call intelligence.
func ControlHandlerWithIntelligence(g *Gateway, dir *Directory, pm *PairingManager, intel *IntelligenceStore, controlToken string) http.Handler {
	base := StatusHandler(g, dir)
	mux := http.NewServeMux()
	mux.Handle("/healthz", base)
	mux.Handle("/status", base)

	authorized := func(r *http.Request) bool {
		if controlToken == "" {
			return true
		}
		const prefix = "Bearer "
		auth := r.Header.Get("Authorization")
		return strings.HasPrefix(auth, prefix) && strings.TrimSpace(strings.TrimPrefix(auth, prefix)) == controlToken
	}

	writeJSON := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}

	writeErr := func(w http.ResponseWriter, err error) {
		code := http.StatusBadRequest
		switch {
		case errors.Is(err, ErrForbidden):
			code = http.StatusForbidden
		case errors.Is(err, ErrPairingNotFound), errors.Is(err, ErrDeviceNotFound), errors.Is(err, ErrLineNotFound):
			code = http.StatusNotFound
		case errors.Is(err, ErrPairingExpired), errors.Is(err, ErrPairingUsed):
			code = http.StatusGone
		}
		writeJSON(w, code, map[string]string{"error": err.Error()})
	}

	mux.HandleFunc("/v1/voice/my-phone", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		tenant := r.URL.Query().Get("tenant")
		member := r.URL.Query().Get("member")
		writeJSON(w, http.StatusOK, MyPhone(g, dir, tenant, member))
	})

	mux.HandleFunc("/v1/voice/my-phone/preference", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPut {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			Tenant string         `json:"tenant"`
			Member string         `json:"member"`
			Mode   PreferenceMode `json:"mode"`
			LineID string         `json:"lineId,omitempty"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		pref := OutboundPreference{Mode: body.Mode, LineID: body.LineID}
		if err := dir.SetMemberPreference(body.Tenant, body.Member, pref); err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, MyPhone(g, dir, body.Tenant, body.Member))
	})

	mux.HandleFunc("/v1/voice/pairings", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			Tenant     string `json:"tenant"`
			Member     string `json:"member"`
			TTLSeconds int    `json:"ttlSeconds,omitempty"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		sess, err := pm.CreatePairing(body.Tenant, body.Member, time.Duration(body.TTLSeconds)*time.Second)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, sess)
	})

	// Phone client claims a short-lived pairing code (code itself is the single-use bearer secret).
	mux.HandleFunc("/v1/voice/pairings/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/v1/voice/pairings/")
		code, suffix, ok := strings.Cut(rest, "/")
		if !ok || suffix != "claim" || code == "" {
			http.NotFound(w, r)
			return
		}
		var req ClaimRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			writeErr(w, err)
			return
		}
		claimed, err := pm.ClaimPairing(code, req)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, claimed)
	})

	mux.HandleFunc("/v1/voice/devices/", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/v1/voice/devices/")
		deviceID, action, hasAction := strings.Cut(rest, "/")
		if deviceID == "" {
			http.NotFound(w, r)
			return
		}
		tenant := r.URL.Query().Get("tenant")
		member := r.URL.Query().Get("member")
		isAdmin := r.URL.Query().Get("admin") == "1" || r.URL.Query().Get("admin") == "true"

		if r.Method == http.MethodDelete && !hasAction {
			if err := pm.RevokeDevice(tenant, member, deviceID, isAdmin); err != nil {
				writeErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"status": "revoked", "deviceId": deviceID})
			return
		}
		if r.Method == http.MethodPost && action == "rotate" {
			rotated, err := pm.RotateDevice(tenant, member, deviceID, isAdmin)
			if err != nil {
				writeErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, rotated)
			return
		}
		http.NotFound(w, r)
	})

	mux.HandleFunc("/v1/voice/missed", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		tenant := r.URL.Query().Get("tenant")
		member := r.URL.Query().Get("member")
		writeJSON(w, http.StatusOK, map[string]any{"items": intel.ListMissed(tenant, member)})
	})

	mux.HandleFunc("/v1/voice/missed/", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/v1/voice/missed/")
		id, action, ok := strings.Cut(rest, "/")
		if !ok || action != "dismiss" || id == "" {
			http.NotFound(w, r)
			return
		}
		tenant := r.URL.Query().Get("tenant")
		member := r.URL.Query().Get("member")
		if err := intel.DismissMissed(tenant, member, id); err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "dismissed", "id": id})
	})

	mux.HandleFunc("/v1/voice/calls/", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/v1/voice/calls/")
		callID, action, ok := strings.Cut(rest, "/")
		if !ok || callID == "" {
			http.NotFound(w, r)
			return
		}
		if action == "captions" {
			var hub *CaptionHub
			if intel != nil {
				hub = intel.Captions
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Connection", "keep-alive")
			w.Header().Set("X-Accel-Buffering", "no")
			flusher, _ := w.(http.Flusher)
			hist, ch, unsub := hub.Subscribe(callID)
			defer unsub()
			writeEvt := func(evt CaptionEvent) bool {
				raw, err := json.Marshal(evt)
				if err != nil {
					return true
				}
				if _, err := fmt.Fprintf(w, "event: caption\ndata: %s\n\n", raw); err != nil {
					return false
				}
				if flusher != nil {
					flusher.Flush()
				}
				return true
			}
			for _, evt := range hist {
				if !writeEvt(evt) {
					return
				}
			}
			if flusher != nil {
				_, _ = fmt.Fprint(w, ": ready\n\n")
				flusher.Flush()
			}
			keepalive := time.NewTicker(15 * time.Second)
			defer keepalive.Stop()
			for {
				select {
				case <-r.Context().Done():
					return
				case evt, open := <-ch:
					if !open || !writeEvt(evt) {
						return
					}
				case <-keepalive.C:
					if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
						return
					}
					if flusher != nil {
						flusher.Flush()
					}
				}
			}
		}
		if action != "intelligence" {
			http.NotFound(w, r)
			return
		}
		item, found := intel.GetIntelligence(callID)
		if !found {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "call intelligence not found"})
			return
		}
		writeJSON(w, http.StatusOK, item)
	})

	return mux
}

package control

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
)

// Pair codes exist only for the handoff. Workspace devices authenticate with
// tenant-scoped device credentials (dev_*) whose lifetime and rotation are
// governed by build.device.tokenGeneration rather than any employee's session.
type FieldPairs struct {
	mu      sync.Mutex
	pending map[string]offer
}
type offer struct {
	tenant, credential string
	expires            time.Time
}

type deviceGrant struct {
	Tenant     string `json:"tenant"`
	DeviceID   string `json:"deviceId"`
	Generation int    `json:"generation"`
	PairedBy   string `json:"pairedBy,omitempty"`
}

func NewFieldPairs() *FieldPairs { return &FieldPairs{pending: make(map[string]offer)} }

func fieldCipher() (cipher.AEAD, error) {
	tokenKeyMu.RLock()
	defer tokenKeyMu.RUnlock()
	if len(tokenKey) == 0 {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Token signing key unavailable")
	}
	k := sha256.Sum256(append([]byte("meridian-link-v1:"), tokenKey...))
	block, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (p *FieldPairs) Start(s protocol.IdentitySessions, tenant string, m platform.Member, id, binding string, now time.Time) (string, *platform.Error) {
	denied := platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Device pairing requires a dedicated field token")
	if m.Scopes != nil || m.IsAI() || binding == "" {
		return "", denied
	}
	key, err := fieldCipher()
	if err != nil {
		return "", denied
	}
	secret, ok := s.Minted(id, m.ID, now)
	if !ok {
		return "", denied
	}
	owner, ok := s.MemberByToken(secret, now)
	base := []string{"field.measurement.capture", "field.binding:" + binding}
	valid := slices.Equal(owner.Scopes, base) || slices.Equal(owner.Scopes, append(base, "field.incident.create", "field.incident.recoverlink"))
	if endpoint, paired := strings.CutPrefix(binding, "endpoint:"); paired {
		valid = endpoint != "" && slices.Equal(owner.Scopes, []string{"field.execution.take", "field.endpoint:" + endpoint, "field.execution.rejectjob", "field.execution.result", "field.execution.scan"})
	}
	if !ok || owner.ID != m.ID || !valid {
		return "", denied
	}
	value := key.Seal(nil, nil, []byte(secret), []byte(tenant))
	code := rand.Text()[:12]
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, item := range p.pending {
		if !now.Before(item.expires) {
			delete(p.pending, k)
		}
	}
	p.pending[code] = offer{tenant, "field_" + base64.RawURLEncoding.EncodeToString(value), now.Add(3 * time.Minute)}
	return code, nil
}

func (p *FieldPairs) StartDevice(tenant, deviceID string, generation int, pairedBy string, now time.Time) (string, *platform.Error) {
	denied := platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Token signing key unavailable")
	if tenant == "" || deviceID == "" || generation < 1 {
		return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Device pairing requires a registered workspace device")
	}
	key, err := fieldCipher()
	if err != nil {
		return "", denied
	}
	raw, mErr := json.Marshal(deviceGrant{
		Tenant:     tenant,
		DeviceID:   deviceID,
		Generation: generation,
		PairedBy:   pairedBy,
	})
	if mErr != nil {
		return "", denied
	}
	sealed := key.Seal(nil, nil, raw, []byte(tenant))
	code := rand.Text()[:12]
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, item := range p.pending {
		if !now.Before(item.expires) {
			delete(p.pending, k)
		}
	}
	p.pending[code] = offer{tenant, "dev_" + base64.RawURLEncoding.EncodeToString(sealed), now.Add(3 * time.Minute)}
	return code, nil
}

func DevicePrincipal(tenant, bearer string) (string, int, bool) {
	key, err := fieldCipher()
	raw, ok := strings.CutPrefix(strings.TrimSpace(bearer), "dev_")
	if err != nil || !ok || tenant == "" {
		return "", 0, false
	}
	encrypted, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || len(encrypted) < key.Overhead() {
		return "", 0, false
	}
	plain, err := key.Open(nil, nil, encrypted, []byte(tenant))
	if err != nil {
		return "", 0, false
	}
	var grant deviceGrant
	if json.Unmarshal(plain, &grant) != nil || grant.Tenant != tenant || grant.DeviceID == "" || grant.Generation < 1 {
		return "", 0, false
	}
	return grant.DeviceID, grant.Generation, true
}

func SignDeviceProof(tenant, deviceID, value, unit string, seq int64, at time.Time) string {
	tokenKeyMu.RLock()
	baseKey := slices.Clone(tokenKey)
	tokenKeyMu.RUnlock()
	sum := sha256.Sum256(append(baseKey, []byte(tenant+"|"+deviceID+"|"+value+"|"+unit+"|"+at.UTC().Format(time.RFC3339Nano))...))
	return "devproof_" + base64.RawURLEncoding.EncodeToString(sum[:16])
}

func (p *FieldPairs) Take(tenant, code string, now time.Time) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	item, ok := p.pending[code]
	if !ok || item.tenant != tenant {
		return ""
	}
	delete(p.pending, code)
	if !now.Before(item.expires) {
		return ""
	}
	return item.credential
}

func (p *FieldPairs) Claim(now func() time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var body struct{ Tenant, Code string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body) != nil {
			w.WriteHeader(400)
			return
		}
		credential := p.Take(body.Tenant, strings.ToUpper(strings.ReplaceAll(body.Code, "-", "")), now())
		if credential == "" {
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"credential": credential})
	}
}

func FieldMember(s protocol.IdentitySessions, tenant, bearer string, now time.Time) (platform.Member, bool) {
	key, err := fieldCipher()
	raw, ok := strings.CutPrefix(bearer, "field_")
	if err != nil || !ok {
		return platform.Member{}, false
	}
	encrypted, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || len(encrypted) < key.Overhead() {
		return platform.Member{}, false
	}
	secret, err := key.Open(nil, nil, encrypted, []byte(tenant))
	if err != nil {
		return platform.Member{}, false
	}
	m, ok := s.MemberByToken(string(secret), now)
	return m, ok && m.Active()
}

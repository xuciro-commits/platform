package control

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
)

var ErrIdempotencyConflict = errors.New("Idempotency key already used with different workspace parameters")

type WorkspaceProvisionReceipt struct {
	Key       string                         `json:"key"`
	Subject   string                         `json:"subject"`
	Digest    string                         `json:"digest"`
	Status    string                         `json:"status"`
	Answer    protocol.CreateWorkspaceAnswer `json:"answer"`
	UpdatedAt time.Time                      `json:"updatedAt"`
}

type WorkspaceProvisioner struct {
	mu       sync.Mutex
	path     string
	receipts map[string]WorkspaceProvisionReceipt
}

func NewWorkspaceProvisioner(path string) *WorkspaceProvisioner {
	p := &WorkspaceProvisioner{
		path:     path,
		receipts: map[string]WorkspaceProvisionReceipt{},
	}
	if path != "" {
		if raw, err := os.ReadFile(path); err == nil && len(raw) > 0 {
			var saved map[string]WorkspaceProvisionReceipt
			if json.Unmarshal(raw, &saved) == nil && saved != nil {
				p.receipts = saved
			}
		}
	}
	return p
}

func (p *WorkspaceProvisioner) persistLocked() error {
	if p.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(p.receipts, "", "  ")
	if err != nil {
		return err
	}
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p.path)
}

var nonSlugChars = regexp.MustCompile(`[^a-z0-9-]+`)

func DeriveWorkspaceID(name, explicitID, key string) (string, error) {
	if id := strings.TrimSpace(explicitID); id != "" {
		if !ValidTenantID(id) {
			return "", fmt.Errorf("Workspace URL must use 2 to 32 lowercase letters, digits and hyphens, starting with a letter")
		}
		return id, nil
	}
	slug := strings.Trim(nonSlugChars.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-"), "-")
	for strings.Contains(slug, "--") {
		slug = strings.ReplaceAll(slug, "--", "-")
	}
	if len(slug) > 0 && (slug[0] < 'a' || slug[0] > 'z') {
		slug = "ws-" + slug
	}
	if len(slug) > 32 {
		slug = strings.TrimRight(slug[:32], "-")
	}
	if ValidTenantID(slug) {
		return slug, nil
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(name) + "\x00" + key))
	return "ws-" + hex.EncodeToString(sum[:5]), nil
}

func NormalizeWorkspaceLocale(language, timezone string) (string, string, error) {
	lang := strings.TrimSpace(language)
	switch lang {
	case "", "en", "en-US":
		lang = "en"
	case "zh", "zh-CN", "zh-Hans":
		lang = "zh-CN"
	default:
		return "", "", fmt.Errorf("Unsupported workspace language %q", lang)
	}
	tz := cmp.Or(strings.TrimSpace(timezone), "UTC")
	if _, err := time.LoadLocation(tz); err != nil {
		return "", "", fmt.Errorf("Invalid workspace timezone %q", tz)
	}
	return lang, tz, nil
}

func workspaceRequestDigest(id string, req protocol.CreateWorkspaceRequest, lang, tz string) string {
	canonical, _ := json.Marshal([]string{
		id,
		strings.TrimSpace(req.Name),
		lang,
		tz,
		strings.TrimSpace(req.PackageID),
		strings.TrimSpace(req.PackageVersion),
		strings.TrimSpace(req.PackageURL),
		strings.ToLower(strings.TrimSpace(req.PackageSha256)),
	})
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

func (p *WorkspaceProvisioner) Execute(
	subject string,
	req protocol.CreateWorkspaceRequest,
	now time.Time,
	alreadyHosted func(id string) bool,
	run func(id, name, lang, tz string) (protocol.CreateWorkspaceAnswer, error),
) (answer protocol.CreateWorkspaceAnswer, replayed bool, err error) {
	idemKey := strings.TrimSpace(req.IdempotencyKey)
	if idemKey == "" {
		return answer, false, fmt.Errorf("An idempotency key is required to create a workspace")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return answer, false, fmt.Errorf("Enter a workspace name")
	}
	id, err := DeriveWorkspaceID(name, req.ID, subject+":"+idemKey)
	if err != nil {
		return answer, false, err
	}
	lang, tz, err := NormalizeWorkspaceLocale(req.Language, req.Timezone)
	if err != nil {
		return answer, false, err
	}
	digest := workspaceRequestDigest(id, req, lang, tz)
	compositeKey := subject + "\x00" + idemKey

	p.mu.Lock()
	if existing, ok := p.receipts[compositeKey]; ok && existing.Status == "completed" {
		p.mu.Unlock()
		if existing.Digest != digest {
			return answer, false, ErrIdempotencyConflict
		}
		return existing.Answer, true, nil
	}
	if existing, ok := p.receipts[compositeKey]; ok && existing.Digest != digest {
		p.mu.Unlock()
		return answer, false, ErrIdempotencyConflict
	}
	if alreadyHosted(id) {
		p.mu.Unlock()
		return answer, false, fmt.Errorf("Workspace %s already exists", id)
	}
	p.receipts[compositeKey] = WorkspaceProvisionReceipt{
		Key:       idemKey,
		Subject:   subject,
		Digest:    digest,
		Status:    "provisioning",
		UpdatedAt: now.UTC(),
	}
	_ = p.persistLocked()
	p.mu.Unlock()

	created, runErr := run(id, name, lang, tz)
	p.mu.Lock()
	defer p.mu.Unlock()
	if runErr != nil {
		delete(p.receipts, compositeKey)
		_ = p.persistLocked()
		return answer, false, runErr
	}
	p.receipts[compositeKey] = WorkspaceProvisionReceipt{
		Key:       idemKey,
		Subject:   subject,
		Digest:    digest,
		Status:    "completed",
		Answer:    created,
		UpdatedAt: now.UTC(),
	}
	if err := p.persistLocked(); err != nil {
		return answer, false, err
	}
	return created, false, nil
}

type AppRoleCandidate struct {
	Role    string
	Actions int
}

func BestAppRole(roles []string, sizes []int) string {
	n := min(len(roles), len(sizes))
	candidates := make([]AppRoleCandidate, n)
	for i := range n {
		candidates[i] = AppRoleCandidate{Role: roles[i], Actions: sizes[i]}
	}
	filtered := slices.DeleteFunc(candidates, func(c AppRoleCandidate) bool {
		return c.Role == "" || c.Role == platform.AnyMember || c.Role == "builder"
	})
	if len(filtered) == 0 {
		return ""
	}
	slices.SortFunc(filtered, func(a, b AppRoleCandidate) int {
		if a.Actions != b.Actions {
			return b.Actions - a.Actions
		}
		return strings.Compare(a.Role, b.Role)
	})
	return filtered[0].Role
}

func ServeCreateWorkspace(w http.ResponseWriter, r *http.Request, subject string, create func(context.Context, protocol.CreateWorkspaceRequest, string) (protocol.CreateWorkspaceAnswer, bool, error)) {
	w.Header().Set("Content-Type", "application/json")
	if create == nil {
		w.WriteHeader(http.StatusNotImplemented)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "This host does not create workspaces"})
		return
	}
	var req protocol.CreateWorkspaceRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	ans, replayed, err := create(r.Context(), req, subject)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, ErrIdempotencyConflict) || strings.Contains(err.Error(), "already exists") {
			status = http.StatusConflict
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	if replayed {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	_ = json.NewEncoder(w).Encode(ans)
}

func WorkspaceManifest(d IdentityOwner, specs *Specs, id string, now time.Time) protocol.WorkspaceArchiveManifest {
	var spec protocol.TenantSpec
	if specs != nil {
		spec, _ = specs.Get(id)
	}
	if spec.ID == "" {
		spec = protocol.TenantSpec{ID: id, Name: d.TenantRecord().Name, Seats: d.InitialSeats()}
	}
	return protocol.WorkspaceArchiveManifest{Name: cmp.Or(d.TenantRecord().Name, spec.Name, id), Spec: spec, ExportedAt: now}
}

func MayImportWorkspace(hostAdmin, selfService bool, owner IdentityOwner, subject string) bool {
	m, ok := owner.MemberBySubject(subject)
	return hostAdmin || (selfService && ok && m.Active() && m.Holds(PlatformApp, Admin))
}

var ErrWorkspaceForbidden = errors.New("You must be an active administrator of the workspace to import it")

func ServeWorkspaceExport[T any](w http.ResponseWriter, r *http.Request, tenant string, live T, m platform.Member, export func(context.Context, T, platform.Member) ([]byte, error)) {
	if export == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "This host does not export workspaces"})
		return
	}
	raw, err := export(r.Context(), live, m)
	if err != nil {
		status, message := http.StatusConflict, err.Error()
		var refusal *platform.Error
		if errors.As(err, &refusal) {
			message = cmp.Or(refusal.Message, message)
			if refusal.Code == pb.ErrorCode_ERROR_CODE_POLICY_DENIED {
				status = http.StatusForbidden
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", tenant+".workspace.gz"))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func ServeWorkspaceImport(w http.ResponseWriter, r *http.Request, subject string, importFn func(context.Context, []byte, string) (protocol.ImportWorkspaceAnswer, error)) {
	w.Header().Set("Content-Type", "application/json")
	if importFn == nil {
		w.WriteHeader(http.StatusNotImplemented)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "This host does not import workspaces"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, (128<<20)+1))
	if err != nil || len(raw) == 0 || len(raw) > 128<<20 {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Provide a workspace archive under 128 MiB"})
		return
	}
	ans, err := importFn(r.Context(), raw, subject)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, ErrWorkspaceForbidden) {
			status = http.StatusForbidden
		} else if strings.Contains(err.Error(), "already exists") || strings.Contains(err.Error(), "empty tenant") {
			status = http.StatusConflict
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(ans)
}

func MayRestoreWorkspace(hostAdmin bool, owner IdentityOwner, subject string) bool {
	if hostAdmin {
		return true
	}
	if owner == nil {
		return false
	}
	m, ok := owner.MemberBySubject(subject)
	return ok && m.Active() && m.Holds(PlatformApp, Admin)
}

func ServeWorkspaceDelete(w http.ResponseWriter, r *http.Request, tenant string, m platform.Member, now time.Time, apply func(LifecycleRequest, string, time.Time) error, window func() (*time.Time, *time.Time)) {
	w.Header().Set("Content-Type", "application/json")
	if m.IsAI() {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "A person deletes the workspace"})
		return
	}
	var body protocol.WorkspaceDeleteRequest
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&body)
	}
	reason := strings.TrimSpace(body.Reason)
	if reason == "" {
		reason = "Workspace deleted by administrator"
	}
	if err := apply(LifecycleRequest{Action: "delete", Reason: reason}, "member:"+m.ID, now); err != nil {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	deletedAt, graceUntil := window()
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(protocol.WorkspaceLifecycleAnswer{Tenant: tenant, Lifecycle: "deleted", DeletedAt: deletedAt, GraceUntil: graceUntil})
}

func RestoreWorkspace(id string, deleted, hostAdmin, secondFactor bool, owner IdentityOwner, subject string, now time.Time, apply func(LifecycleRequest, string, time.Time) error) (protocol.MeTenant, int, string) {
	if !deleted || owner == nil {
		return protocol.MeTenant{}, http.StatusNotFound, "Workspace not found"
	}
	if owner.SecondFactorRequired() && !secondFactor {
		return protocol.MeTenant{}, http.StatusForbidden, "Second-factor authentication is required to restore this workspace"
	}
	if !MayRestoreWorkspace(hostAdmin, owner, subject) {
		return protocol.MeTenant{}, http.StatusForbidden, "Only a workspace administrator or host operator can restore a deleted workspace"
	}
	if err := apply(LifecycleRequest{Action: "restore", Reason: "Workspace restored during grace period"}, subject, now); err != nil {
		return protocol.MeTenant{}, http.StatusConflict, err.Error()
	}
	return protocol.MeTenant{ID: id, Name: owner.TenantRecord().Name}, http.StatusOK, ""
}

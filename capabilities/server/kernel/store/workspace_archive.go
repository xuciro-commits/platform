package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"platformserver/kernel/protocol"
)

const (
	WorkspaceArchiveFormat   = "platform.workspace-archive.v1"
	MaxWorkspaceArchiveBytes = 128 << 20
)

type WorkspaceArchiveEnvelope struct {
	Format         string            `json:"format"`
	ManifestSHA256 string            `json:"manifestSha256"`
	Manifest       json.RawMessage   `json:"manifest"`
	Entries        []Entry           `json:"entries"`
	Artifacts      map[string][]byte `json:"artifacts,omitempty"`
}

type canonicalHistoryItem struct {
	Seq       int             `json:"seq"`
	Epoch     int             `json:"epoch"`
	App       string          `json:"app"`
	Kind      string          `json:"kind"`
	At        string          `json:"at"`
	Versions  map[string]int  `json:"versions,omitempty"`
	Principal json.RawMessage `json:"principal"`
	Body      json.RawMessage `json:"body"`
}

func HistoryDigest(entries []Entry) (string, error) {
	items := make([]canonicalHistoryItem, len(entries))
	for i, e := range entries {
		items[i] = canonicalHistoryItem{
			Seq:       i + 1,
			Epoch:     e.Epoch,
			App:       e.App,
			Kind:      e.Kind,
			At:        e.At.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"),
			Versions:  e.Versions,
			Principal: e.Principal,
			Body:      e.Body,
		}
	}
	return protocol.CanonicalDigest(items)
}

func isHexSHA256(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func validWorkspaceArtifactKey(tenant, key string) bool {
	prefix := "packages/" + tenant + "/"
	return strings.HasPrefix(key, prefix) && len(key) > len(prefix) && !strings.Contains(key, "..") && !strings.Contains(key, "\\")
}

func validateWorkspaceArtifacts(tenant string, refs []protocol.WorkspaceArtifactRef, blobs map[string][]byte) error {
	if len(refs) != len(blobs) {
		return fmt.Errorf("workspace archive artifact count %d differs from manifest %d", len(blobs), len(refs))
	}
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		if !validWorkspaceArtifactKey(tenant, ref.Key) || seen[ref.Key] {
			return fmt.Errorf("workspace archive artifact key %q is invalid or repeated", ref.Key)
		}
		seen[ref.Key] = true
		raw, ok := blobs[ref.Key]
		if !ok || len(raw) != ref.Size {
			return fmt.Errorf("workspace archive artifact %s is missing or size differs", ref.Key)
		}
		sum := sha256.Sum256(raw)
		if !strings.EqualFold(ref.SHA256, hex.EncodeToString(sum[:])) {
			return fmt.Errorf("workspace archive artifact sha256 checksum mismatch for %s", ref.Key)
		}
	}
	return nil
}

func EncodeWorkspaceArchive(manifest protocol.WorkspaceArchiveManifest, identify Identify, entries []Entry, artifacts map[string][]byte) ([]byte, error) {
	normalized := make([]Entry, len(entries))
	for i, e := range entries {
		e.At = e.At.UTC()
		normalized[i] = e
	}
	if _, err := validateTenantBackup(manifest.Tenant, identify, TenantBackupPayload{
		Format:  TenantBackupFormat,
		Epoch:   FormatEpoch,
		Tenant:  manifest.Tenant,
		Entries: normalized,
	}); err != nil {
		return nil, err
	}
	entriesSum, err := HistoryDigest(normalized)
	if err != nil {
		return nil, err
	}
	if artifacts == nil {
		artifacts = map[string][]byte{}
	}
	if manifest.Artifacts == nil {
		manifest.Artifacts = []protocol.WorkspaceArtifactRef{}
	}
	if err := validateWorkspaceArtifacts(manifest.Tenant, manifest.Artifacts, artifacts); err != nil {
		return nil, err
	}
	manifest.Format = WorkspaceArchiveFormat
	manifest.Epoch = FormatEpoch
	manifest.ExportedAt = manifest.ExportedAt.UTC()
	manifest.EntryCount = len(normalized)
	manifest.EntriesSHA256 = entriesSum
	manifest.CredentialsExcluded = true
	if manifest.HistoryDigest == "" {
		manifest.HistoryDigest = entriesSum
	} else if !strings.EqualFold(manifest.HistoryDigest, entriesSum) {
		return nil, fmt.Errorf("workspace archive history digest differs from entries")
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(manifestBytes)
	cloned := make(map[string][]byte, len(artifacts))
	for _, k := range slices.Sorted(maps.Keys(artifacts)) {
		cloned[k] = bytes.Clone(artifacts[k])
	}
	envBytes, err := json.Marshal(WorkspaceArchiveEnvelope{
		Format:         WorkspaceArchiveFormat,
		ManifestSHA256: hex.EncodeToString(sum[:]),
		Manifest:       manifestBytes,
		Entries:        normalized,
		Artifacts:      cloned,
	})
	if err != nil {
		return nil, err
	}
	return packSnapshot(envBytes)
}

func DecodeWorkspaceArchive(raw []byte, identify Identify) (protocol.WorkspaceArchiveManifest, []Entry, map[string][]byte, error) {
	var empty protocol.WorkspaceArchiveManifest
	if len(raw) == 0 || len(raw) > MaxWorkspaceArchiveBytes {
		return empty, nil, nil, fmt.Errorf("workspace archive must be non-empty and under 128 MiB")
	}
	unpacked := raw
	if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return empty, nil, nil, fmt.Errorf("workspace archive gzip header: %w", err)
		}
		data, readErr := io.ReadAll(io.LimitReader(gz, MaxWorkspaceArchiveBytes+1))
		closeErr := gz.Close()
		if readErr != nil {
			return empty, nil, nil, fmt.Errorf("workspace archive gzip stream: %w", readErr)
		}
		if closeErr != nil {
			return empty, nil, nil, fmt.Errorf("workspace archive gzip trailer: %w", closeErr)
		}
		if len(data) > MaxWorkspaceArchiveBytes {
			return empty, nil, nil, fmt.Errorf("workspace archive exceeds 128 MiB")
		}
		unpacked = data
	}
	var env WorkspaceArchiveEnvelope
	if err := json.Unmarshal(unpacked, &env); err != nil {
		return empty, nil, nil, fmt.Errorf("workspace archive envelope: %w", err)
	}
	if env.Format != WorkspaceArchiveFormat {
		return empty, nil, nil, fmt.Errorf("workspace archive format %q differs from %s", env.Format, WorkspaceArchiveFormat)
	}
	if len(env.Manifest) == 0 {
		return empty, nil, nil, fmt.Errorf("workspace archive manifest is empty")
	}
	sum := sha256.Sum256(env.Manifest)
	if !strings.EqualFold(env.ManifestSHA256, hex.EncodeToString(sum[:])) {
		return empty, nil, nil, fmt.Errorf("workspace archive manifest sha256 checksum mismatch")
	}
	var manifest protocol.WorkspaceArchiveManifest
	if err := json.Unmarshal(env.Manifest, &manifest); err != nil {
		return empty, nil, nil, fmt.Errorf("workspace archive manifest: %w", err)
	}
	if manifest.Format != WorkspaceArchiveFormat {
		return empty, nil, nil, fmt.Errorf("workspace archive manifest format %q differs from %s", manifest.Format, WorkspaceArchiveFormat)
	}
	if manifest.Epoch < FrozenEpoch || manifest.Epoch > FormatEpoch {
		return empty, nil, nil, fmt.Errorf("workspace archive format epoch %d is outside the epochs %d..%d this host reads", manifest.Epoch, FrozenEpoch, FormatEpoch)
	}
	if !manifest.CredentialsExcluded {
		return empty, nil, nil, fmt.Errorf("workspace archive must exclude credentials")
	}
	if !isHexSHA256(manifest.RecordsDigest) || !isHexSHA256(manifest.HistoryDigest) || !isHexSHA256(manifest.BalancesDigest) {
		return empty, nil, nil, fmt.Errorf("workspace archive manifest lacks valid records, history or balances sha256 digest")
	}
	if manifest.EntryCount != len(env.Entries) {
		return empty, nil, nil, fmt.Errorf("workspace archive entry count %d differs from manifest %d", len(env.Entries), manifest.EntryCount)
	}
	if _, err := validateTenantBackup(manifest.Tenant, identify, TenantBackupPayload{
		Format:  TenantBackupFormat,
		Epoch:   manifest.Epoch,
		Tenant:  manifest.Tenant,
		Entries: env.Entries,
	}); err != nil {
		return empty, nil, nil, err
	}
	entriesSum, err := HistoryDigest(env.Entries)
	if err != nil {
		return empty, nil, nil, err
	}
	if !strings.EqualFold(entriesSum, manifest.EntriesSHA256) || !strings.EqualFold(entriesSum, manifest.HistoryDigest) {
		return empty, nil, nil, fmt.Errorf("workspace archive history sha256 digest mismatch")
	}
	blobs := env.Artifacts
	if blobs == nil {
		blobs = map[string][]byte{}
	}
	if err := validateWorkspaceArtifacts(manifest.Tenant, manifest.Artifacts, blobs); err != nil {
		return empty, nil, nil, err
	}
	normalized := make([]Entry, len(env.Entries))
	for i, e := range env.Entries {
		if e.Epoch < FormatEpoch {
			upgraded, upErr := Upgrade(e)
			if upErr != nil {
				return empty, nil, nil, fmt.Errorf("entry %d: %w", i+1, upErr)
			}
			e = upgraded
		}
		e.At = e.At.UTC()
		normalized[i] = e
	}
	return manifest, normalized, blobs, nil
}

func WorkspaceImporter(j Journals, identify Identify) func(context.Context, string, []Entry) error {
	return func(ctx context.Context, tenant string, entries []Entry) error {
		return ImportWorkspaceEntries(ctx, j, tenant, identify, entries)
	}
}

func ImportWorkspaceEntries(ctx context.Context, j Journals, tenant string, identify Identify, entries []Entry) error {
	if j == nil {
		return fmt.Errorf("durable journal is required to import workspaces")
	}
	raw, err := EncodeTenantBackup(tenant, identify, entries, nil)
	if err != nil {
		return err
	}
	_, err = ImportBackup(ctx, j, tenant, raw)
	return err
}

type WorkspaceImportHooks struct {
	ValidID        func(string) bool
	AlreadyHosted  func(string) bool
	StageSpec      func(protocol.TenantSpec) error
	UnstageSpec    func(string)
	CommitSpec     func(string) error
	TrialReplay    func(ctx context.Context, spec protocol.TenantSpec, entries []Entry, blobs map[string][]byte) (recDigest, balDigest string, authorized bool, err error)
	PersistAndOpen func(ctx context.Context, spec protocol.TenantSpec, entries []Entry, blobs map[string][]byte) (name, recDigest, balDigest string, err error)
}

func RunWorkspaceImport(ctx context.Context, raw []byte, identify Identify, forbiddenErr error, h WorkspaceImportHooks) (protocol.ImportWorkspaceAnswer, error) {
	manifest, entries, blobs, err := DecodeWorkspaceArchive(raw, identify)
	if err != nil {
		return protocol.ImportWorkspaceAnswer{}, err
	}
	if !h.ValidID(manifest.Tenant) {
		return protocol.ImportWorkspaceAnswer{}, fmt.Errorf("invalid workspace identifier %q", manifest.Tenant)
	}
	if h.AlreadyHosted(manifest.Tenant) {
		return protocol.ImportWorkspaceAnswer{}, fmt.Errorf("Workspace %s already exists", manifest.Tenant)
	}
	spec := manifest.Spec
	spec.ID = manifest.Tenant
	if spec.Name == "" {
		spec.Name = manifest.Name
		if spec.Name == "" {
			spec.Name = manifest.Tenant
		}
	}
	if err := h.StageSpec(spec); err != nil {
		return protocol.ImportWorkspaceAnswer{}, fmt.Errorf("Workspace %s already exists", manifest.Tenant)
	}
	committed := false
	defer func() {
		if !committed {
			h.UnstageSpec(spec.ID)
		}
	}()
	gotRec, gotBal, authorized, err := h.TrialReplay(ctx, spec, entries, blobs)
	if err != nil {
		return protocol.ImportWorkspaceAnswer{}, err
	}
	if !authorized {
		return protocol.ImportWorkspaceAnswer{}, forbiddenErr
	}
	gotHist, err := HistoryDigest(entries)
	if err != nil {
		return protocol.ImportWorkspaceAnswer{}, err
	}
	if manifest.Epoch == FormatEpoch {
		if !strings.EqualFold(gotRec, manifest.RecordsDigest) {
			return protocol.ImportWorkspaceAnswer{}, fmt.Errorf("workspace archive records digest mismatch")
		}
		if !strings.EqualFold(gotHist, manifest.HistoryDigest) {
			return protocol.ImportWorkspaceAnswer{}, fmt.Errorf("workspace archive history digest mismatch")
		}
		if !strings.EqualFold(gotBal, manifest.BalancesDigest) {
			return protocol.ImportWorkspaceAnswer{}, fmt.Errorf("workspace archive balances digest mismatch")
		}
	}
	liveName, liveRec, liveBal, err := h.PersistAndOpen(ctx, spec, entries, blobs)
	if err != nil {
		return protocol.ImportWorkspaceAnswer{}, err
	}
	if !strings.EqualFold(liveRec, gotRec) || !strings.EqualFold(liveBal, gotBal) {
		return protocol.ImportWorkspaceAnswer{}, fmt.Errorf("restored workspace digest verification failed")
	}
	if err := h.CommitSpec(spec.ID); err != nil {
		return protocol.ImportWorkspaceAnswer{}, err
	}
	committed = true
	if liveName == "" {
		liveName = spec.Name
	}
	return protocol.ImportWorkspaceAnswer{
		ID: spec.ID, Name: liveName, Entries: len(entries), Artifacts: len(manifest.Artifacts),
		RecordsDigest: liveRec, HistoryDigest: gotHist, BalancesDigest: liveBal, CredentialsExcluded: true,
	}, nil
}

type WorkspaceExportSnapshot struct {
	Manifest       protocol.WorkspaceArchiveManifest
	Entries        []Entry
	RecordsDigest  string
	BalancesDigest string
	PackageState   protocol.PackageState
}

func RunWorkspaceExport(ctx context.Context, identify Identify, tenant string, snap WorkspaceExportSnapshot, artifacts func(context.Context, protocol.PackageState) ([]protocol.WorkspaceArtifactRef, map[string][]byte, error)) ([]byte, error) {
	if len(snap.Entries) == 0 {
		return nil, fmt.Errorf("workspace %s has no accepted journal entries", tenant)
	}
	refs, blobs, err := artifacts(ctx, snap.PackageState)
	if err != nil {
		return nil, err
	}
	m := snap.Manifest
	m.Tenant, m.Artifacts, m.RecordsDigest, m.BalancesDigest = tenant, refs, snap.RecordsDigest, snap.BalancesDigest
	if m.Name == "" {
		m.Name = tenant
	}
	return EncodeWorkspaceArchive(m, identify, snap.Entries, blobs)
}

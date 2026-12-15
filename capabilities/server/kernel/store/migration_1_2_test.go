package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"platformserver/kernel/protocol"
)

func testMigrationIdentify(raw []byte) (Identity, error) {
	var body struct {
		Tenant      string `json:"tenant"`
		App         string `json:"app"`
		Kind        string `json:"kind"`
		Key         string `json:"key"`
		RequestHash string `json:"requestHash"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return Identity{}, err
	}
	scope := "submission"
	if body.Kind == "host-result" {
		scope = "host"
	}
	return Identity{
		Tenant: body.Tenant,
		App:    body.App,
		Scope:  scope,
		Key:    body.Key,
		Hash:   body.RequestHash,
	}, nil
}

func TestMigration1To2UpgradesEpoch1EntriesBackupsArchivesAndPostgresRuntime(t *testing.T) {
	if FrozenEpoch != 1 || FormatEpoch < 2 {
		t.Fatalf("expected FrozenEpoch=1 and FormatEpoch>=2, got frozen=%d format=%d", FrozenEpoch, FormatEpoch)
	}

	at := time.Date(2026, 11, 15, 10, 30, 0, 0, time.FixedZone("CST", 8*3600))
	epoch1Body1 := json.RawMessage(`{"tenant":"t-mig","app":"sales","kind":"record","key":"idem-1","requestHash":"hash-1","row":{"id":"ORD-1","value":{"bigseq":9007199254740993,"price":1234.50,"tax":0.1325,"sensor":1.25e-2,"neg":-0.0}}}`)
	epoch1Body2 := json.RawMessage(`{"tenant":"t-mig","app":"sales","kind":"record-batch","key":"idem-2","requestHash":"hash-2","rows":[{"id":"ORD-2","value":{"bigseq":-9007199254740995,"highprec":12345678901234567890.123456789012345678,"wallet":{"amount":9007199254740993,"currency":"CNY"}}}]}`)

	e1 := Entry{
		App:       "sales",
		Kind:      "accepted-result",
		Principal: json.RawMessage(`{"id":"u1"}`),
		Body:      epoch1Body1,
		At:        at,
		Versions:  map[string]int{"sales": 1},
		Epoch:     1,
	}
	e2 := Entry{
		App:       "sales",
		Kind:      "accepted-result",
		Principal: json.RawMessage(`{"id":"u1"}`),
		Body:      epoch1Body2,
		At:        at.Add(time.Second),
		Epoch:     1,
	}

	// 1. Direct deterministic upgrade from Epoch 1 to FormatEpoch (2).
	u1, err := Upgrade(e1)
	if err != nil {
		t.Fatalf("Upgrade(e1): %v", err)
	}
	u1Again, err := Upgrade(e1)
	if err != nil {
		t.Fatalf("Upgrade(e1) repeat: %v", err)
	}
	if u1.Epoch != FormatEpoch || !bytes.Equal(u1.Body, e1.Body) || u1.At.Location() != time.UTC || !bytes.Equal(u1.Body, u1Again.Body) {
		t.Fatalf("unexpected upgraded entry: %+v", u1)
	}
	if !bytes.Contains(u1.Body, []byte("9007199254740993")) {
		t.Fatalf("upgraded entry lost >2^53 integer precision: %s", u1.Body)
	}

	// Reject malformed / non-finite numbers or invalid kind in Epoch 1 entries.
	for _, bad := range []Entry{
		{App: "sales", Kind: "wrong-kind", Principal: json.RawMessage(`{}`), Body: json.RawMessage(`{}`), Epoch: 1},
		{App: "sales", Kind: "accepted-result", Principal: json.RawMessage(`{}`), Body: json.RawMessage(`{"x":NaN}`), Epoch: 1},
		{App: "sales", Kind: "accepted-result", Principal: json.RawMessage(`{}`), Body: json.RawMessage(`{"x":Infinity}`), Epoch: 1},
		{App: "sales", Kind: "accepted-result", Principal: json.RawMessage(`{}`), Body: json.RawMessage(`{"x":01}`), Epoch: 1},
	} {
		if _, err := Upgrade(bad); err == nil {
			t.Fatalf("expected corrupt epoch 1 entry %s to be rejected", bad.Body)
		}
	}

	// 2. Cross-epoch TenantBackup (Epoch 1 backup with Epoch 1 portable snapshot -> FormatEpoch 2 File & Postgres).
	epoch1SnapState := json.RawMessage(`{"checkpoint":{"epoch":1,"tenant":"t-mig","position":2},"records":{}}`)
	epoch1BackupPayload := TenantBackupPayload{
		Format:   TenantBackupFormat,
		Epoch:    1,
		Tenant:   "t-mig",
		Entries:  []Entry{e1, e2},
		Snapshot: &TenantBackupSnapshot{Seq: 2, Code: "epoch1-snap-code", State: epoch1SnapState},
	}
	payloadBytes, err := json.Marshal(epoch1BackupPayload)
	if err != nil {
		t.Fatal(err)
	}
	payloadSum := sha256.Sum256(payloadBytes)
	envBytes, err := json.Marshal(TenantBackupEnvelope{
		Format:  TenantBackupFormat,
		SHA256:  hex.EncodeToString(payloadSum[:]),
		Payload: payloadBytes,
	})
	if err != nil {
		t.Fatal(err)
	}
	var gzBuf bytes.Buffer
	gzw := gzip.NewWriter(&gzBuf)
	if _, err := gzw.Write(envBytes); err != nil {
		t.Fatal(err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatal(err)
	}
	epoch1BackupRaw := gzBuf.Bytes()

	fileJournal, err := OpenFile(t.TempDir(), testMigrationIdentify)
	if err != nil {
		t.Fatal(err)
	}
	defer fileJournal.Close()
	nImported, err := ImportBackup(t.Context(), fileJournal, "t-mig", epoch1BackupRaw)
	if err != nil || nImported != 2 {
		t.Fatalf("ImportBackup(file, epoch=1): n=%d err=%v", nImported, err)
	}
	if _, _, hasSnap, err := fileJournal.Snapshot(t.Context(), "t-mig", "epoch1-snap-code"); err != nil || hasSnap {
		t.Fatalf("expected stale epoch 1 snapshot to be omitted on epoch %d import: has=%v err=%v", FormatEpoch, hasSnap, err)
	}
	loadedFileEntries, err := fileJournal.Entries(t.Context(), "t-mig", 0)
	if err != nil || len(loadedFileEntries) != 2 {
		t.Fatalf("fileJournal.Entries: len=%d err=%v", len(loadedFileEntries), err)
	}
	for i, le := range loadedFileEntries {
		up, err := Upgrade(le)
		if err != nil || up.Epoch != FormatEpoch {
			t.Fatalf("Upgrade(loadedFileEntries[%d]): up=%+v err=%v", i, up, err)
		}
	}

	// 3. Cross-epoch WorkspaceArchive (Epoch 1 archive -> FormatEpoch 2 DecodeWorkspaceArchive & RunWorkspaceImport).
	epoch1Entries := []Entry{e1, e2}
	epoch1HistDigest, err := HistoryDigest(epoch1Entries)
	if err != nil {
		t.Fatal(err)
	}
	recSum := sha256.Sum256([]byte("epoch1-records"))
	balSum := sha256.Sum256([]byte("epoch1-balances"))
	epoch1Manifest := protocol.WorkspaceArchiveManifest{
		Format:              WorkspaceArchiveFormat,
		Epoch:               1,
		Tenant:              "t-mig",
		Name:                "Epoch 1 Workspace",
		ExportedAt:          at.UTC(),
		EntryCount:          2,
		EntriesSHA256:       epoch1HistDigest,
		RecordsDigest:       hex.EncodeToString(recSum[:]),
		HistoryDigest:       epoch1HistDigest,
		BalancesDigest:      hex.EncodeToString(balSum[:]),
		CredentialsExcluded: true,
		Artifacts:           []protocol.WorkspaceArtifactRef{},
	}
	packArchive := func(m protocol.WorkspaceArchiveManifest, entries []Entry) []byte {
		t.Helper()
		mBytes, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		mSum := sha256.Sum256(mBytes)
		aEnv, err := json.Marshal(WorkspaceArchiveEnvelope{
			Format:         WorkspaceArchiveFormat,
			ManifestSHA256: hex.EncodeToString(mSum[:]),
			Manifest:       mBytes,
			Entries:        entries,
			Artifacts:      map[string][]byte{},
		})
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		zw := gzip.NewWriter(&b)
		_, _ = zw.Write(aEnv)
		_ = zw.Close()
		return b.Bytes()
	}

	tamperedEpoch1 := epoch1Manifest
	tamperedEpoch1.HistoryDigest = strings.Repeat("f", 64)
	if _, _, _, err := DecodeWorkspaceArchive(packArchive(tamperedEpoch1, epoch1Entries), testMigrationIdentify); err == nil || !strings.Contains(err.Error(), "digest") {
		t.Fatalf("expected tampered epoch 1 archive history digest to fail: %v", err)
	}

	validEpoch1Archive := packArchive(epoch1Manifest, epoch1Entries)
	epoch2RecSum := sha256.Sum256([]byte("epoch2-canonical-records"))
	epoch2RecDigest := hex.EncodeToString(epoch2RecSum[:])
	epoch2BalDigest := epoch1Manifest.BalancesDigest
	ans, err := RunWorkspaceImport(t.Context(), validEpoch1Archive, testMigrationIdentify, fmt.Errorf("forbidden"), WorkspaceImportHooks{
		ValidID:       func(id string) bool { return id == "t-mig" },
		AlreadyHosted: func(string) bool { return false },
		StageSpec:     func(protocol.TenantSpec) error { return nil },
		UnstageSpec:   func(string) {},
		CommitSpec:    func(string) error { return nil },
		TrialReplay: func(_ context.Context, _ protocol.TenantSpec, entries []Entry, _ map[string][]byte) (string, string, bool, error) {
			for i, entry := range entries {
				if entry.Epoch != FormatEpoch {
					return "", "", false, fmt.Errorf("trial entry %d not upgraded to epoch %d (got %d)", i, FormatEpoch, entry.Epoch)
				}
			}
			return epoch2RecDigest, epoch2BalDigest, true, nil
		},
		PersistAndOpen: func(_ context.Context, spec protocol.TenantSpec, entries []Entry, _ map[string][]byte) (string, string, string, error) {
			for i, entry := range entries {
				if entry.Epoch != FormatEpoch {
					return "", "", "", fmt.Errorf("persisted entry %d not upgraded to epoch %d (got %d)", i, FormatEpoch, entry.Epoch)
				}
			}
			return spec.Name, epoch2RecDigest, epoch2BalDigest, nil
		},
	})
	if err != nil {
		t.Fatalf("RunWorkspaceImport(epoch 1 -> %d): %v", FormatEpoch, err)
	}
	if ans.Entries != 2 || ans.RecordsDigest != epoch2RecDigest || ans.HistoryDigest == epoch1HistDigest {
		t.Fatalf("unexpected cross-epoch ImportWorkspaceAnswer: %+v", ans)
	}

	// 4. PostgreSQL runtime_tenants cross-epoch state rebuild verification.
	dbURL := os.Getenv("PLATFORM_BENCH_DATABASE")
	if dbURL == "" {
		dbURL = os.Getenv("PLATFORM_TEST_DATABASE")
	}
	if dbURL == "" {
		return
	}
	ctx := t.Context()
	pg, err := OpenPostgres(ctx, dbURL, testMigrationIdentify)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()

	tenantPG := fmt.Sprintf("t-mig-pg-%d", time.Now().UnixNano())
	pgBackupPayload := epoch1BackupPayload
	pgBackupPayload.Tenant = tenantPG
	pgBackupPayload.Snapshot = &TenantBackupSnapshot{
		Seq:   2,
		Code:  "epoch1-pg-snap",
		State: json.RawMessage(fmt.Sprintf(`{"checkpoint":{"epoch":1,"tenant":%q,"position":2},"records":{}}`, tenantPG)),
	}
	pgE1, pgE2 := e1, e2
	pgE1.Body = bytes.ReplaceAll(e1.Body, []byte(`"t-mig"`), []byte(fmt.Sprintf("%q", tenantPG)))
	pgE2.Body = bytes.ReplaceAll(e2.Body, []byte(`"t-mig"`), []byte(fmt.Sprintf("%q", tenantPG)))
	pgBackupPayload.Entries = []Entry{pgE1, pgE2}
	pgPayloadBytes, _ := json.Marshal(pgBackupPayload)
	pgSum := sha256.Sum256(pgPayloadBytes)
	pgEnvBytes, _ := json.Marshal(TenantBackupEnvelope{Format: TenantBackupFormat, SHA256: hex.EncodeToString(pgSum[:]), Payload: pgPayloadBytes})
	var pgGz bytes.Buffer
	pgZw := gzip.NewWriter(&pgGz)
	_, _ = pgZw.Write(pgEnvBytes)
	_ = pgZw.Close()

	if n, err := ImportBackup(ctx, pg, tenantPG, pgGz.Bytes()); err != nil || n != 2 {
		t.Fatalf("ImportBackup(postgres, epoch=1): n=%d err=%v", n, err)
	}
	if _, _, hasSnap, err := pg.Snapshot(ctx, tenantPG, "epoch1-pg-snap"); err != nil || hasSnap {
		t.Fatalf("expected stale epoch 1 snapshot omitted in postgres: has=%v err=%v", hasSnap, err)
	}

	if _, err := pg.pool.Exec(ctx, `insert into runtime_tenants (tenant, seq, format, epoch) values ($1, 2, 3, 1)`, tenantPG); err != nil {
		t.Fatalf("seed epoch 1 runtime_tenants: %v", err)
	}
	if _, err := pg.pool.Exec(ctx, `insert into runtime_records (tenant, type, id, image, query, history_count, seq, history_head) values ($1, 'sales.legacy', 'STALE-1', '{}', '{}'::jsonb, 1, 1, 'h1')`, tenantPG); err != nil {
		t.Fatalf("seed stale epoch 1 runtime_records: %v", err)
	}

	if pos, active, err := pg.StatePosition(ctx, tenantPG); err != nil || active || pos != 0 {
		t.Fatalf("StatePosition on stale epoch 1 runtime_tenants = (%d, %v, %v), want (0, false, nil)", pos, active, err)
	}

	freshImg := json.RawMessage(`{"type":"sales.order","id":"ORD-1","value":{"id":"ORD-1","bigseq":9007199254740993}}`)
	freshHist := json.RawMessage(`{"change":"c1","schema":"sales.order.create","by":"u1","at":"2026-11-15T02:30:00Z","fields":[]}`)
	if err := pg.InitializeState(ctx, tenantPG, 2, StateDelta{
		Records: []StateRecord{{
			Type:        "sales.order",
			ID:          "ORD-1",
			Image:       freshImg,
			History:     []json.RawMessage{freshHist},
			HistoryBase: 0,
		}},
	}); err != nil {
		t.Fatalf("InitializeState across epoch 1->%d failed: %v", FormatEpoch, err)
	}
	if pos, active, err := pg.StatePosition(ctx, tenantPG); err != nil || !active || pos != 2 {
		t.Fatalf("StatePosition after epoch %d InitializeState = (%d, %v, %v), want (2, true, nil)", FormatEpoch, pos, active, err)
	}
	var staleCount int
	if err := pg.pool.QueryRow(ctx, `select count(*) from runtime_records where tenant=$1 and type='sales.legacy'`, tenantPG).Scan(&staleCount); err != nil || staleCount != 0 {
		t.Fatalf("expected stale epoch 1 runtime_records purged, count=%d err=%v", staleCount, err)
	}
}

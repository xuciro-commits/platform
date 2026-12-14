package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	stdruntime "runtime"
	"slices"
	"strings"
	"testing"
	"time"

	runtimekernel "platformserver/kernel"
	"platformserver/kernel/protocol"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
	build "platformserver/services/resources/authoring"
	controlowner "platformserver/services/security/control"
)

func memberBenchSeats(count int) ([]protocol.Seat, map[string]string) {
	seats := make([]protocol.Seat, 0, count+1)
	tokens := make(map[string]string, count+1)
	seats = append(seats, protocol.Seat{
		Subjects: []string{"loadadmin"},
		Member: platform.Member{
			ID:     "loadadmin",
			Roles:  map[string]string{controlowner.PlatformApp: controlowner.Admin, build.ID: build.Builder},
			Grants: []platform.Grant{{App: controlowner.PlatformApp, Role: controlowner.Admin}, {App: build.ID, Role: build.Builder}, {App: build.ID, Role: build.User}},
		},
	})
	tokens["loadadmin"] = "loadadmin"
	for i := 1; i <= count; i++ {
		id := fmt.Sprintf("load%05d", i)
		seats = append(seats, protocol.Seat{
			Subjects: []string{"user:" + id + "@example.test"},
			Member:   platform.Member{ID: id, Roles: map[string]string{build.ID: build.User}},
		})
		tokens[id] = "user:" + id + "@example.test"
	}
	return seats, tokens
}

func TestControlMemberAddScalesWithoutStateAmplification(t *testing.T) {
	if persistence.FormatEpoch < persistence.FrozenEpoch {
		t.Fatalf("format epoch %d below frozen floor %d", persistence.FormatEpoch, persistence.FrozenEpoch)
	}
	measure := func(initial int) (allocsPerOp float64, durPerOp time.Duration, stateBytes int) {
		t.Helper()
		tenantID := fmt.Sprintf("member-scale-%d", initial)
		seats, _ := memberBenchSeats(initial)
		live := newInvariantTenantSetup(t, tenantID, nil, seats...)
		admin, ok := live.Member("loadadmin")
		if !ok {
			t.Fatal("missing loadadmin")
		}
		seq := 0
		step := func() {
			id := fmt.Sprintf("added-%05d", seq)
			seq++
			sub := live.submission(controlowner.SchemaAdd, controlowner.MemberType, id, map[string]any{
				"subject": fmt.Sprintf("user:%s@example.test", id),
			})
			sub.PrincipalId, sub.Authority = admin.ID, controlowner.PlatformApp
			if _, refusal := live.Submit(admin, sub, invariantClock); refusal != nil {
				t.Fatalf("member.add %s refused: %v", id, refusal)
			}
		}
		for range 5 {
			step()
		}
		stdruntime.GC()
		var beforeMem, afterMem stdruntime.MemStats
		const runs = 20
		stdruntime.ReadMemStats(&beforeMem)
		started := time.Now()
		for range runs {
			step()
		}
		elapsed := time.Since(started)
		stdruntime.ReadMemStats(&afterMem)
		console := live.App(controlowner.PlatformApp).(*controlowner.Console)
		raw, err := console.AcceptedState()
		if err != nil {
			t.Fatal(err)
		}
		digest, err := console.AcceptedStateDigest(raw)
		if err != nil {
			t.Fatal(err)
		}
		wantDigest, err := protocol.CanonicalDigest(raw)
		if err != nil || digest != wantDigest {
			t.Fatalf("accepted state digest mismatch: got %s want %s (err=%v)", digest, wantDigest, err)
		}
		// Verify non-directory Console mutations also emit compact deltas without O(N) directory re-serialization.
		roleSub := live.submission(protocol.SchemaRoleSave, protocol.RoleType, "ops_auditor", map[string]any{
			"app": build.ID, "title": "Ops Auditor", "actions": []string{"build.app.create"},
		})
		roleSub.PrincipalId, roleSub.Authority = admin.ID, controlowner.PlatformApp
		if _, refusal := live.Submit(admin, roleSub, invariantClock); refusal != nil {
			t.Fatalf("role.save refused: %v", refusal)
		}
		if lastLen := len(live.entries[len(live.entries)-1].Body); lastLen > 16384 {
			t.Fatalf("non-directory Console mutation serialized full directory: entry=%dB (want <= 16384B)", lastLen)
		}
		raw, err = console.AcceptedState()
		if err != nil {
			t.Fatal(err)
		}
		digest, err = console.AcceptedStateDigest(raw)
		if err != nil {
			t.Fatal(err)
		}
		wantDigest, err = protocol.CanonicalDigest(raw)
		if err != nil || digest != wantDigest {
			t.Fatalf("post-role accepted state digest mismatch: got %s want %s (err=%v)", digest, wantDigest, err)
		}
		controlowner.ClearVerifiedConsoleCacheForTest()
		replayed := live.restore(t, live.entries, seats...)
		replayedConsole := replayed.App(controlowner.PlatformApp).(*controlowner.Console)
		replayedRaw, err := replayedConsole.AcceptedState()
		if err != nil {
			t.Fatal(err)
		}
		replayedDigest, err := protocol.CanonicalDigest(replayedRaw)
		if err != nil || replayedDigest != digest {
			t.Fatalf("replayed state digest mismatch: got %s want %s (err=%v)", replayedDigest, digest, err)
		}
		// Verify tampered delta digests are deterministically rejected.
		tamperedAfter := json.RawMessage(fmt.Sprintf(`{"after":"%s","before":"%s","delta":1,"tenant":%q}`, strings.Repeat("0", 64), digest, tenantID))
		if err := replayedConsole.ApplyAcceptedState(tamperedAfter); err == nil {
			t.Fatal("expected tampered console delta post-state digest to be rejected")
		}
		if fn, ok, err := controlowner.ResolveAcceptedStateDelta(controlowner.PlatformApp, tamperedAfter); err != nil || !ok {
			t.Fatalf("ResolveAcceptedStateDelta failed: ok=%v err=%v", ok, err)
		} else if _, err := fn(replayedRaw); err == nil {
			t.Fatal("expected ResolveAcceptedStateDelta to reject tampered post-state digest")
		}
		return float64(afterMem.Mallocs-beforeMem.Mallocs) / runs, elapsed / runs, len(raw)
	}

	allocs1k, dur1k, bytes1k := measure(1000)
	allocs10k, dur10k, bytes10k := measure(10000)
	allocRatio := allocs10k / allocs1k
	durRatio := float64(dur10k) / float64(max(dur1k, time.Microsecond))
	t.Logf("member.add 1k: %.1f allocs/op, %v/op (%dB state) | 10k: %.1f allocs/op, %v/op (%dB state) | ratios: allocs=%.2fx time=%.2fx",
		allocs1k, dur1k, bytes1k, allocs10k, dur10k, bytes10k, allocRatio, durRatio)
	if allocRatio > 1.5 {
		t.Fatalf("member.add allocations scaled with directory size: 1k=%.1f 10k=%.1f ratio=%.2fx (want <= 1.5x)", allocs1k, allocs10k, allocRatio)
	}
}

func TestPostgresMemberAdd5000Latency(t *testing.T) {
	dbURL := os.Getenv("PLATFORM_BENCH_DATABASE")
	if dbURL == "" {
		t.Skip("requires PLATFORM_BENCH_DATABASE")
	}
	if persistence.FormatEpoch < persistence.FrozenEpoch {
		t.Fatalf("format epoch %d below frozen floor %d", persistence.FormatEpoch, persistence.FrozenEpoch)
	}
	ctx := t.Context()
	tenantID := fmt.Sprintf("member5k-%d", time.Now().UnixNano())
	seats, tokens := memberBenchSeats(5000)
	live := newInvariantTenantSetup(t, tenantID, nil, seats...)
	journal, err := OpenJournal(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	if _, err := journal.Entries(ctx, live.ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := live.MigrateRuntimeState(ctx, journal.Journals, nil, live.runtimeOwners()); err != nil {
		t.Fatal(err)
	}
	live.AttachJournal(context.Background(), journal.Journals)
	h := NewHost(Tokens(tokens), live.Tenant)
	handler := h.Handler()

	submitHTTP := func(i int) time.Duration {
		id := fmt.Sprintf("bench%d", i)
		body := map[string]any{
			"tenantId":         tenantID,
			"principalId":      "loadadmin",
			"authority":        controlowner.PlatformApp,
			"target":           map[string]any{"type": controlowner.MemberType, "id": id},
			"schema":           map[string]any{"name": controlowner.SchemaAdd, "version": 1},
			"expectedRevision": 0,
			"idempotencyKey":   fmt.Sprintf("bench-add-%d", i),
			"payload":          platform.Raw(map[string]any{"subject": fmt.Sprintf("user:loadbench%d@example.test", i)}),
		}
		raw, _ := json.Marshal(body)
		started := time.Now()
		req := httptest.NewRequest(http.MethodPost, "/v1/submissions", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer loadadmin")
		req.Header.Set(TenantHeader, tenantID)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		elapsed := time.Since(started)
		if rec.Code != http.StatusOK {
			t.Fatalf("POST /v1/submissions #%d status=%d body=%s", i, rec.Code, rec.Body.String())
		}
		var ans SubmissionAnswer
		if err := json.Unmarshal(rec.Body.Bytes(), &ans); err != nil || ans.Record == nil || ans.Error != nil {
			t.Fatalf("POST /v1/submissions #%d failed: err=%v body=%s", i, err, rec.Body.String())
		}
		return elapsed
	}

	for i := range 5 {
		submitHTTP(i)
	}
	snapState, snapSeq, snapPinned, releaseSnap, err := live.snapshots().SnapshotRuntimePinned(&live.Sequence, ctx, journal.Journals)
	if err != nil {
		t.Fatal(err)
	}
	snapKey, err := live.snapshotStorageKey("bench", snapState)
	if err != nil {
		releaseSnap()
		t.Fatal(err)
	}
	if err := runtimekernel.SaveCheckpoint(persistence.WithSnapshot(ctx, snapPinned), journal.Journals, live.ID, snapSeq, snapKey, snapState); err != nil {
		releaseSnap()
		t.Fatal(err)
	}
	releaseSnap()

	const requests = 50
	durs := make([]float64, 0, requests)
	started := time.Now()
	for i := 5; i < 5+requests; i++ {
		durs = append(durs, float64(submitHTTP(i).Microseconds())/1000.0)
	}
	elapsed := time.Since(started).Seconds()
	slices.Sort(durs)
	at := func(q float64) float64 { return durs[min(len(durs)-1, int(float64(len(durs))*q))] }
	p50, p95, p99 := at(0.5), at(0.95), at(0.99)
	rps := float64(requests) / elapsed
	stateRaw, err := live.App(controlowner.PlatformApp).(*controlowner.Console).AcceptedState()
	if err != nil {
		t.Fatal(err)
	}
	entries, err := journal.Entries(ctx, live.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("5000 members + %d serial member.add: %.2f ops/s, P50=%.2fms P95=%.2fms P99=%.2fms, entry=%dB, state=%dB (headroom=%dB)",
		requests, rps, p50, p95, p99, len(entries[len(entries)-1].Body), len(stateRaw), platform.AcceptedResultMaxBytes-len(stateRaw))

	// Cold snapshot + 50-entry delta tail verification & SQL table equivalence check.
	controlowner.ClearVerifiedConsoleCacheForTest()
	recovered := newInvariantTenantSetup(t, tenantID, nil, seats...)
	if err := recovered.restoreRuntimeSnapshot(ctx, journal.Journals, snapState, snapSeq, int64(len(entries)), time.Now()); err != nil {
		t.Fatalf("cold runtime snapshot + delta tail recovery failed: %v", err)
	}
	recoveredRaw, err := recovered.App(controlowner.PlatformApp).(*controlowner.Console).AcceptedState()
	if err != nil || !bytes.Equal(recoveredRaw, stateRaw) {
		t.Fatalf("cold snapshot-recovered state mismatch: err=%v len=%d want=%d", err, len(recoveredRaw), len(stateRaw))
	}

	// Cold full-journal replay from seq=0.
	controlowner.ClearVerifiedConsoleCacheForTest()
	replayed := live.restore(t, entries, seats...)
	replayedRaw, err := replayed.App(controlowner.PlatformApp).(*controlowner.Console).AcceptedState()
	if err != nil || !bytes.Equal(replayedRaw, stateRaw) {
		t.Fatalf("cold journal replay state mismatch: err=%v len=%d want=%d", err, len(replayedRaw), len(stateRaw))
	}
	if len(stateRaw) >= platform.AcceptedResultMaxBytes/2 {
		t.Fatalf("console state %dB leaves insufficient headroom below %dB", len(stateRaw), platform.AcceptedResultMaxBytes)
	}
	if p50 > 60.0 || rps < 50.0 {
		t.Fatalf("member.add at 5000 members missed P2 target: P50=%.2fms (want <=60ms), throughput=%.2f ops/s (want >=50 ops/s)", p50, rps)
	}
}

func TestPostgresMemberAddScales1kTo10k(t *testing.T) {
	dbURL := os.Getenv("PLATFORM_BENCH_DATABASE")
	if dbURL == "" {
		t.Skip("requires PLATFORM_BENCH_DATABASE")
	}
	ctx := t.Context()
	journal, err := OpenJournal(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()

	measure := func(size int) (p50ms float64, allocs float64, headerBytes int) {
		tenantID := fmt.Sprintf("member-scale-%d-%d", size, time.Now().UnixNano())
		seats, tokens := memberBenchSeats(size)
		live := newInvariantTenantSetup(t, tenantID, nil, seats...)
		if _, err := journal.Entries(ctx, live.ID, 0); err != nil {
			t.Fatal(err)
		}
		if err := live.MigrateRuntimeState(ctx, journal.Journals, nil, live.runtimeOwners()); err != nil {
			t.Fatal(err)
		}
		live.AttachJournal(context.Background(), journal.Journals)
		handler := NewHost(Tokens(tokens), live.Tenant).Handler()

		submit := func(i int) time.Duration {
			body, _ := json.Marshal(map[string]any{
				"tenantId":         tenantID,
				"principalId":      "loadadmin",
				"authority":        controlowner.PlatformApp,
				"target":           map[string]any{"type": controlowner.MemberType, "id": fmt.Sprintf("scale%d", i)},
				"schema":           map[string]any{"name": controlowner.SchemaAdd, "version": 1},
				"expectedRevision": 0,
				"idempotencyKey":   fmt.Sprintf("scale-add-%d-%d", size, i),
				"payload":          platform.Raw(map[string]any{"subject": fmt.Sprintf("user:scale%d-%d@example.test", size, i)}),
			})
			started := time.Now()
			req := httptest.NewRequest(http.MethodPost, "/v1/submissions", bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer loadadmin")
			req.Header.Set(TenantHeader, tenantID)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			elapsed := time.Since(started)
			if rec.Code != http.StatusOK {
				t.Fatalf("size=%d #%d status=%d body=%s", size, i, rec.Code, rec.Body.String())
			}
			var ans SubmissionAnswer
			if err := json.Unmarshal(rec.Body.Bytes(), &ans); err != nil || ans.Record == nil || ans.Error != nil {
				t.Fatalf("size=%d #%d failed: err=%v body=%s", size, i, err, rec.Body.String())
			}
			return elapsed
		}

		next := 0
		for range 5 {
			submit(next)
			next++
		}
		const n = 20
		durs := make([]float64, 0, n)
		var totalAllocs float64
		for range n {
			var d time.Duration
			a := testing.AllocsPerRun(1, func() {
				idx := next
				next++
				d = submit(idx)
			})
			totalAllocs += a
			durs = append(durs, float64(d.Microseconds())/1000.0)
		}
		slices.Sort(durs)
		rawHeader, err := journal.StateValue(ctx, live.ID, "app-state", controlowner.PlatformApp, -1)
		if err != nil {
			t.Fatal(err)
		}
		return durs[len(durs)/2], totalAllocs / float64(n), len(rawHeader)
	}

	p50_1k, allocs_1k, hdr1k := measure(1000)
	p50_10k, allocs_10k, hdr10k := measure(10000)
	timeRatio := p50_10k / p50_1k
	allocRatio := allocs_10k / allocs_1k
	t.Logf("PG member.add 1k: P50=%.2fms allocs=%.0f header=%dB | 10k: P50=%.2fms allocs=%.0f header=%dB | ratios: time=%.2fx allocs=%.2fx",
		p50_1k, allocs_1k, hdr1k, p50_10k, allocs_10k, hdr10k, timeRatio, allocRatio)
	if hdr10k > 4096 {
		t.Fatalf("projected header grew to %dB at 10k members (want <= 4096B)", hdr10k)
	}
	if timeRatio > 1.5 || allocRatio > 1.5 {
		t.Fatalf("PG member.add 10k/1k scaling exceeded 1.5x: time=%.2fx allocs=%.2fx", timeRatio, allocRatio)
	}
}

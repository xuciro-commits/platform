package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"platformserver/kernel/protocol"
	"platformserver/services/actions"
	"platformserver/services/objects"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
	automation "platformserver/services/automate/runtime"
	build "platformserver/services/resources/authoring"
	"platformserver/services/resources/monitoring"
)

type readImageSQLState struct {
	sqlShapedState
	position   atomic.Int64
	mismatches chan int64
}

func (s *readImageSQLState) BeginStateRead(ctx context.Context, tenant string, applied int64) (persistence.StateReadView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	position := s.position.Load()
	if position != applied {
		select {
		case s.mismatches <- applied:
		default:
		}
		return nil, &persistence.StatePositionError{Tenant: tenant, Position: position, Applied: applied}
	}
	return readImageSQLView{sqlShapedView: sqlShapedView{reads: &sqlShapedReads{}}, position: position}, nil
}

type readImageSQLView struct {
	sqlShapedView
	position int64
}

func (v readImageSQLView) Position() int64 { return v.position }

func TestInvariantK13LaneWaitersLeaveAndDiagnosticsDoNotWait(t *testing.T) {
	live := newInvariantTenantWithApps(t, "invariant-lane-wait", []platform.Service{automation.New("invariant-lane-wait", actions.NewAuthority, PublicationResolver())})
	if err := live.Lane.Hold(context.Background(), "invariant-holder"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	answered := make(chan *platform.Error, 1)
	go func() {
		_, refusal := lockedRecordRead(live.Tenant, ctx, func(t *Tenant) (struct{}, *platform.Error) { return struct{}{}, nil })
		answered <- refusal
	}()
	deadline := time.Now().Add(2 * time.Second)
	for live.Lane.State().Waiters != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	lane := live.laneHealth(time.Now(), true)
	if lane.Holder != "invariant-holder" || lane.Waiters != 1 {
		t.Fatalf("lane health while held: %+v; want the holder and one waiter", lane)
	}
	if queues, _ := live.queueHealth(time.Now()); queues == nil {
		t.Fatal("queue health waited for or failed under a held lane")
	}
	cancel()
	select {
	case refusal := <-answered:
		if refusal == nil {
			t.Fatal("a cancelled read was answered as if it had read")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a cancelled read stayed queued behind the lane")
	}
	if waiters := live.Lane.State().Waiters; waiters != 0 {
		t.Fatalf("cancelled waiter still counted: %d", waiters)
	}
	live.Lane.Unlock()
	if _, refusal := lockedRecordRead(live.Tenant, context.Background(), func(t *Tenant) (struct{}, *platform.Error) { return struct{}{}, nil }); refusal != nil {
		t.Fatalf("read after release: %v", refusal)
	}
}

func TestInvariantK13BackgroundRoundReleasesLaneBetweenTasks(t *testing.T) {
	live := newInvariantTenantWithApps(t, "invariant-lane-round", []platform.Service{automation.New("invariant-lane-round", actions.NewAuthority, PublicationResolver())})
	live.accept(t, "build.object.create", build.ObjectType, "OBJECT", invariantObject("alpha", "Alpha"))
	live.accept(t, "build.object.publish", build.ObjectType, "OBJECT", map[string]any{})
	live.accept(t, "build.process.create", protocol.ProcessType, "PROCESS", map[string]any{
		"name": "scheduled", "title": "Scheduled", "kind": "automation", "every": "1m",
		"steps": []protocol.ProcessStep{{Name: "create", Kind: "action", Act: "invariantproject.alpha.create",
			Target: &platform.Binding{Source: "input", Path: []string{"period"}},
			Inputs: map[string]platform.Binding{"note": {Source: "literal", Value: json.RawMessage(`"scheduled"`)}},
		}},
	})
	live.accept(t, protocol.SchemaProcess, protocol.ProcessType, "PROCESS", map[string]any{})
	var mu sync.Mutex
	holds := map[string]int{}
	live.Lane.Observe(func(holder string, _, _ time.Duration) {
		mu.Lock()
		holds[holder]++
		mu.Unlock()
	})
	live.Work(invariantClock)
	if got := live.Projection.Type(protocol.FlowInstanceType).Rows().Len(); got != 1 {
		t.Fatalf("scheduled instances: got %d; want 1", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if holds["work"] < 2 {
		t.Fatalf("background work held the lane %d times; want one hold per task and job: %v", holds["work"], holds)
	}
}

func TestInvariantK13ReadScopesKeepOneStateAndOwnContext(t *testing.T) {
	live := newInvariantTenant(t, "invariant-read-scopes")
	live.accept(t, "build.object.create", build.ObjectType, "OBJECT", invariantObject("alpha", "Alpha"))
	live.accept(t, "build.object.publish", build.ObjectType, "OBJECT", map[string]any{})
	live.accept(t, "invariantproject.alpha.create", "invariantproject.alpha", "A1", map[string]any{"note": "before"})
	member := live.member(t)
	leftContext, cancel := context.WithCancel(t.Context())
	defer cancel()
	live.Lane.Lock()
	image := live.readImage.Load()
	left, leftError := image.state.forkReadState(leftContext)
	right, rightError := image.state.forkReadState(t.Context())
	live.Lane.Unlock()
	if leftError != nil || rightError != nil {
		t.Fatalf("prepare independent scopes: %v, %v", leftError, rightError)
	}
	var readers sync.WaitGroup
	started := make(chan struct{})
	for _, scope := range []*Tenant{left, right} {
		readers.Go(func() {
			<-started
			for range 32 {
				_ = scope.Catalog(member)
				_ = scope.Definitions(member)
				for _, entity := range scope.Entities(member) {
					if entity.Type == "invariantproject.alpha" && entity.Title != "Alpha" {
						t.Errorf("read scope mixed metadata from a later publication: %s", entity.Title)
						return
					}
				}
				view, refusal := scope.RecordOf(scope.readContext(), member, "invariantproject.alpha", "A1", invariantClock)
				if refusal != nil {
					t.Errorf("read retained scope: %v", refusal)
					return
				}
				var record map[string]any
				if json.Unmarshal(platform.Raw(view.Record), &record) != nil || record["note"] != "before" {
					t.Errorf("read scope mixed current and retained state: %v", view.Record)
					return
				}
			}
		})
	}
	close(started)
	live.accept(t, "invariantproject.alpha.edit", "invariantproject.alpha", "A1", map[string]any{"note": "after"})
	live.accept(t, "build.object.edit", build.ObjectType, "OBJECT", map[string]any{"title": "Changed alpha"})
	live.accept(t, "build.object.publish", build.ObjectType, "OBJECT", map[string]any{})
	readers.Wait()
	cancel()
	if _, refusal := left.RecordOf(leftContext, member, "invariantproject.alpha", "A1", invariantClock); refusal == nil {
		t.Fatal("cancelled scope continued reading")
	}
	if _, refusal := right.RecordOf(t.Context(), member, "invariantproject.alpha", "A1", invariantClock); refusal != nil || right.readContext().Err() != nil {
		t.Fatalf("one scope's cancellation affected another: %v", refusal)
	}
	view, refusal := live.RecordOf(t.Context(), member, "invariantproject.alpha", "A1", invariantClock)
	var record map[string]any
	if refusal != nil || json.Unmarshal(platform.Raw(view.Record), &record) != nil || record["note"] != "after" {
		t.Fatalf("current tenant lost its accepted change: %v, %v", view.Record, refusal)
	}
}

func TestInvariantK13PublishedReadsDoNotWaitForBackgroundLane(t *testing.T) {
	live := newInvariantTenant(t, "invariant-published-read")
	live.accept(t, "build.object.create", build.ObjectType, "OBJECT", invariantObject("alpha", "Alpha"))
	live.accept(t, "build.object.publish", build.ObjectType, "OBJECT", map[string]any{})
	live.accept(t, "invariantproject.alpha.create", "invariantproject.alpha", "A1", map[string]any{"note": "before"})
	member := live.member(t)
	image := live.readImage.Load()
	if image == nil {
		t.Fatal("an applied result did not publish a read image")
	}
	if err := live.Lane.Hold(t.Context(), "background"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	view, refusal := live.RecordOf(ctx, member, "invariantproject.alpha", "A1", invariantClock)
	cancel()
	lane := live.Lane.State()
	live.Lane.Unlock()
	if refusal != nil || lane.Holder != "background" || lane.Waiters != 0 {
		t.Fatalf("read waited behind background work: %v, %+v", refusal, lane)
	}
	var record map[string]any
	if json.Unmarshal(platform.Raw(view.Record), &record) != nil || record["note"] != "before" {
		t.Fatalf("published read returned another state: %v", view.Record)
	}
	version := live.liveVersion("/v1/records/build.alpha/A1")
	_, wake := live.Changes()
	live.Lane.Lock()
	submission := live.submission("invariantproject.alpha.edit", "invariantproject.alpha", "A1", map[string]any{"note": "after"})
	_, updateRefusal := live.Tenant.accept(live.App(build.ID), member, submission, invariantClock, acceptOptions{})
	if updateRefusal != nil {
		live.Lane.Unlock()
		t.Fatalf("accept the next state: %v", updateRefusal)
	}
	if live.liveVersion("/v1/records/build.alpha/A1") != version {
		t.Error("live read invalidation advanced before image publication")
	}
	select {
	case <-wake:
		t.Error("live readers were notified before image publication")
	default:
	}
	live.Lane.Unlock()
	select {
	case <-wake:
	case <-time.After(time.Second):
		t.Fatal("published changes did not wake live readers")
	}
	retained, refusal, err := readImageState(live.Tenant, image.state, t.Context(), func(scope *Tenant) (objects.RecordView, *platform.Error) {
		return scope.recordOf(member, "invariantproject.alpha", "A1", invariantClock)
	}, false)
	if err != nil || refusal != nil || json.Unmarshal(platform.Raw(retained.Record), &record) != nil || record["note"] != "before" {
		t.Fatalf("publication changed an older reader's state: %v, %v, %v", retained.Record, refusal, err)
	}
	current, refusal := live.RecordOf(t.Context(), member, "invariantproject.alpha", "A1", invariantClock)
	if refusal != nil || json.Unmarshal(platform.Raw(current.Record), &record) != nil || record["note"] != "after" {
		t.Fatalf("latest publication missed an accepted update: %v, %v", current.Record, refusal)
	}
}

func TestInvariantK13SQLReadsRetryWithoutMixingPositions(t *testing.T) {
	live := newInvariantTenant(t, "invariant-image-sql-position")
	state := &readImageSQLState{mismatches: make(chan int64, 8)}
	state.position.Store(1)
	live.Lane.Lock()
	live.Projection.Current().Configure(state, live.ID, 1, state.position.Load)
	live.Sequences.Set(map[string]int{"position": 1})
	live.enableCurrentReadScopes()
	live.Lane.Unlock()
	live.Lane.Lock()
	state.position.Store(2)
	type result struct {
		position int64
		sequence int
		refusal  *platform.Error
	}
	answered := make(chan result, 1)
	go func() {
		value, refusal := coordinatedRecordRead(live.Tenant, t.Context(), func(scope *Tenant) (result, *platform.Error) {
			return result{position: scope.Projection.Current().Applied(), sequence: scope.Sequences.Clone()["position"]}, nil
		})
		value.refusal = refusal
		answered <- value
	}()
	select {
	case applied := <-state.mismatches:
		if applied != 1 {
			t.Errorf("first read used position %d, want 1", applied)
		}
	case <-time.After(time.Second):
		live.Lane.Unlock()
		t.Fatal("the reader waited on the lane instead of checking its image position")
	}
	live.Sequences.Set(map[string]int{"position": 2})
	live.acceptedResultApplied()
	live.Lane.Unlock()
	select {
	case value := <-answered:
		if value.refusal != nil || value.position != 2 || value.sequence != 2 || live.quarantined() {
			t.Fatalf("read mixed two positions or quarantined a normal publication delay: %+v", value)
		}
	case <-time.After(time.Second):
		t.Fatal("the read did not resume when a consistent image was published")
	}
	state.position.Store(1)
	executed := false
	_, refusal := coordinatedRecordRead(live.Tenant, t.Context(), func(scope *Tenant) (struct{}, *platform.Error) {
		executed = true
		return struct{}{}, nil
	})
	if refusal == nil || executed || !live.quarantined() {
		t.Fatal("SQL behind the applied image was served as a consistent read")
	}
}

func TestInvariantK13ConcurrentSubmissionsKeepOneSerialHistory(t *testing.T) {
	live := newInvariantTenant(t, "invariant-concurrent-submit")
	live.accept(t, "build.object.create", build.ObjectType, "OBJECT", invariantObject("alpha", "Alpha"))
	live.accept(t, "build.object.publish", build.ObjectType, "OBJECT", map[string]any{})
	live.accept(t, "invariantproject.alpha.create", "invariantproject.alpha", "A1", map[string]any{"note": "before"})
	member := live.member(t)
	submissions := []*pb.Submission{
		live.submission("invariantproject.alpha.edit", "invariantproject.alpha", "A1", map[string]any{"note": "first"}),
		live.submission("invariantproject.alpha.edit", "invariantproject.alpha", "A1", map[string]any{"note": "second"}),
	}
	for _, submission := range submissions {
		revision := uint32(1)
		submission.ExpectedRevision = &revision
	}
	type answer struct {
		index   int
		record  *pb.ChangeRecord
		refusal *platform.Error
	}
	answered := make(chan answer, len(submissions))
	live.Lane.Lock()
	for index, submission := range submissions {
		go func() {
			record, refusal := live.Submit(member, submission, invariantClock)
			answered <- answer{index: index, record: record, refusal: refusal}
		}()
	}
	deadline := time.Now().Add(10 * time.Second)
	for live.Lane.State().Waiters != 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	waiters := live.Lane.State().Waiters
	live.Lane.Unlock()
	if waiters != 2 {
		t.Fatal("both decisions did not reach commit while the lane was held")
	}
	accepted, refused, note := 0, 0, ""
	for range submissions {
		var result answer
		select {
		case result = <-answered:
		case <-time.After(10 * time.Second):
			t.Fatal("concurrent submissions did not finish")
		}
		repeated, refusal := live.Submit(member, submissions[result.index], invariantClock)
		if result.refusal == nil {
			accepted++
			if refusal != nil || !proto.Equal(result.record, repeated) {
				t.Fatalf("accepted retry differs: %v", refusal)
			}
			var payload map[string]string
			_ = json.Unmarshal(result.record.GetSubmission().GetPayload(), &payload)
			note = payload["note"]
		} else {
			refused++
			if result.refusal.Code != pb.ErrorCode_ERROR_CODE_CONFLICT || refusal == nil || refusal.Code != result.refusal.Code {
				t.Fatalf("stale write or retry was not refused consistently: %v, %v", result.refusal, refusal)
			}
		}
	}
	view, refusal := live.RecordOf(t.Context(), member, "invariantproject.alpha", "A1", invariantClock)
	var record struct {
		Revision uint32
		Note     string
	}
	if accepted != 1 || refused != 1 || refusal != nil || json.Unmarshal(platform.Raw(view.Record), &record) != nil || record.Revision != 2 || record.Note != note {
		t.Fatalf("concurrent writes are not one serial history: accepted=%d refused=%d record=%+v refusal=%v", accepted, refused, record, refusal)
	}
	restored := live.restore(t, live.entries)
	if differing := differingTypes(live.recordImage(t), restored.recordImage(t)); len(differing) != 0 {
		t.Fatalf("concurrent accepted history replays differently: %v", differing)
	}
}

func TestInvariantK13ConcurrentNamingCreatesAreUniqueAndContinuous(t *testing.T) {
	live := newInvariantTenant(t, "invariant-concurrent-naming")
	named := invariantObject("ticket", "Ticket")
	named["naming"] = "TKT-{year}-{n:5}"
	live.accept(t, "build.object.create", build.ObjectType, "NAMED", named)
	live.accept(t, "build.object.publish", build.ObjectType, "NAMED", map[string]any{})
	live.accept(t, "build.object.create", build.ObjectType, "PLAIN", invariantObject("plain", "Plain"))
	live.accept(t, "build.object.publish", build.ObjectType, "PLAIN", map[string]any{})
	member := live.member(t)
	if _, refusal := live.Submit(member, live.submission("invariantproject.plain.create", "invariantproject.plain", "", map[string]any{"note": "no-naming"}), invariantClock); refusal == nil || refusal.Code != pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT {
		t.Fatalf("empty id without naming was not refused: %v", refusal)
	}
	const count = 5
	submissions := make([]*pb.Submission, count)
	for i := range count {
		submissions[i] = live.submission("invariantproject.ticket.create", "invariantproject.ticket", "", map[string]any{"note": "n"})
	}
	type answer struct {
		index   int
		record  *pb.ChangeRecord
		refusal *platform.Error
	}
	answered := make(chan answer, count)
	live.Lane.Lock()
	for index, submission := range submissions {
		go func() {
			record, refusal := live.Submit(member, submission, invariantClock)
			answered <- answer{index: index, record: record, refusal: refusal}
		}()
	}
	deadline := time.Now().Add(10 * time.Second)
	for live.Lane.State().Waiters != count && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	live.Lane.Unlock()
	ids := make([]string, 0, count)
	for range count {
		var result answer
		select {
		case result = <-answered:
		case <-time.After(10 * time.Second):
			t.Fatal("concurrent naming creates did not finish")
		}
		if result.refusal != nil {
			t.Fatalf("concurrent naming create %d failed: %v", result.index, result.refusal)
		}
		got := result.record.GetSubmission().GetTarget().GetId()
		ids = append(ids, got)
		repeated, refusal := live.Submit(member, submissions[result.index], invariantClock)
		if refusal != nil || !proto.Equal(result.record, repeated) {
			t.Fatalf("idempotent retry of naming create %d differed: %v", result.index, refusal)
		}
	}
	want := []string{"TKT-2026-00001", "TKT-2026-00002", "TKT-2026-00003", "TKT-2026-00004", "TKT-2026-00005"}
	seen := map[string]bool{}
	for _, id := range ids {
		seen[id] = true
	}
	for _, expected := range want {
		if !seen[expected] {
			t.Fatalf("allocated ids %v do not form continuous sequence %v", ids, want)
		}
	}
	restored := live.restore(t, live.entries)
	if differing := differingTypes(live.recordImage(t), restored.recordImage(t)); len(differing) != 0 {
		t.Fatalf("naming creates replay differently: %v", differing)
	}
}

func TestInvariantK13DisjointEditsHaveSerialAcceptedBytes(t *testing.T) {
	live := newInvariantTenant(t, "disjoint-edits")
	const typ = "invariantproject.item"
	obj := map[string]any{
		"name": "item", "title": "Item",
		"fields": []map[string]any{
			{"name": "note", "title": "Note", "type": "text"},
			{"name": "code", "title": "Code", "type": "text"},
		},
		"constraints": []platform.Constraint{{Name: "code_unique", Kind: "unique", Fields: []string{"code"}, Message: "Code must be unique"}},
	}
	live.accept(t, "build.object.create", build.ObjectType, "ITEM", obj)
	live.accept(t, "build.object.publish", build.ObjectType, "ITEM", nil)

	const disjointCount = 16
	requests := make(map[string]*pb.Submission, disjointCount)
	submitted := make(map[string]time.Time, disjointCount)
	for i := range disjointCount {
		id := fmt.Sprintf("I%02d", i)
		live.accept(t, typ+".create", typ, id, map[string]any{"note": "before", "code": "C-" + id})
		sub := live.submission(typ+".edit", typ, id, map[string]any{"note": "after-" + id, "code": "C-" + id})
		requests[sub.IdempotencyKey] = sub
		submitted[sub.IdempotencyKey] = invariantClock.Add(time.Duration(i+1) * time.Millisecond)
	}
	serial := live.restore(t, live.entries)
	initial := len(live.entries)
	member := live.member(t)

	retriesBefore, fallbacksBefore := monitoring.SubmissionCounters()
	finished := make(chan *platform.Error, len(requests))
	live.Lane.Lock()
	for key, sub := range requests {
		go func() {
			_, refusal := live.Submit(member, sub, submitted[key])
			finished <- refusal
		}()
	}
	deadline := time.Now().Add(10 * time.Second)
	for live.Lane.State().Waiters < int64(len(requests)) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	waiters := live.Lane.State().Waiters
	live.Lane.Unlock()
	for range requests {
		if refusal := <-finished; refusal != nil {
			t.Fatal(refusal)
		}
	}
	retriesAfter, fallbacksAfter := monitoring.SubmissionCounters()
	if waiters != int64(disjointCount) || len(live.entries)-initial != disjointCount {
		t.Fatalf("all %d disjoint edits must prepare from the same image and commit once: waiters=%d entries=%d", disjointCount, waiters, len(live.entries)-initial)
	}
	if fallbacksAfter != fallbacksBefore || retriesAfter != retriesBefore {
		t.Fatalf("disjoint concurrent writes must not retry or fall back to lane: retries=%d fallbacks=%d", retriesAfter-retriesBefore, fallbacksAfter-fallbacksBefore)
	}
	for _, entry := range live.entries[initial:] {
		identity, err := acceptedIdentity(entry.Body)
		if err != nil {
			t.Fatal(err)
		}
		sub := requests[identity.Key]
		if sub == nil {
			t.Fatalf("unexpected or duplicate accepted key %s", identity.Key)
		}
		delete(requests, identity.Key)
		if _, refusal := serial.Submit(member, sub, submitted[identity.Key]); refusal != nil {
			t.Fatal(refusal)
		}
		if !bytes.Equal(entry.Body, serial.entries[len(serial.entries)-1].Body) {
			t.Fatalf("concurrent accepted bytes diverged from serial execution at %s", identity.Key)
		}
	}

	// Conflicting concurrent writes (same record + duplicate unique key) must be caught by read-set conflict detection.
	reasonsBefore := monitoring.SubmissionConflictReasons()
	conflictBase := len(live.entries)
	conflictReqs := map[string]*pb.Submission{}
	rev2 := uint32(2)
	sameA := live.submission(typ+".edit", typ, "I00", map[string]any{"note": "race-1", "code": "C-I00"})
	sameA.ExpectedRevision = &rev2
	sameB := live.submission(typ+".edit", typ, "I00", map[string]any{"note": "race-2", "code": "C-I00"})
	sameB.ExpectedRevision = &rev2
	uniqA := live.submission(typ+".create", typ, "U1", map[string]any{"note": "u1", "code": "DUP-KEY"})
	uniqB := live.submission(typ+".create", typ, "U2", map[string]any{"note": "u2", "code": "DUP-KEY"})
	for _, sub := range []*pb.Submission{sameA, sameB, uniqA, uniqB} {
		conflictReqs[sub.IdempotencyKey] = sub
	}
	conflictDone := make(chan *platform.Error, 4)
	live.Lane.Lock()
	for _, sub := range []*pb.Submission{sameA, sameB, uniqA, uniqB} {
		go func() {
			_, refusal := live.Submit(member, sub, invariantClock)
			conflictDone <- refusal
		}()
	}
	deadline = time.Now().Add(10 * time.Second)
	for live.Lane.State().Waiters < 4 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	live.Lane.Unlock()
	okCount, refusedCount := 0, 0
	for range 4 {
		if refusal := <-conflictDone; refusal == nil {
			okCount++
		} else {
			refusedCount++
		}
	}
	if okCount != 2 || refusedCount != 2 {
		t.Fatalf("expected 2 winners and 2 refused conflicting writes, got ok=%d refused=%d", okCount, refusedCount)
	}
	reasonsAfter := monitoring.SubmissionConflictReasons()
	countReason := func(reason string) uint64 {
		return (reasonsAfter[[2]string{"retried", reason}] - reasonsBefore[[2]string{"retried", reason}]) +
			(reasonsAfter[[2]string{"fallback", reason}] - reasonsBefore[[2]string{"fallback", reason}])
	}
	if countReason("record_conflict") == 0 || countReason("unique_conflict") == 0 {
		t.Fatalf("expected per-reason conflict counters for record_conflict and unique_conflict, got before=%v after=%v", reasonsBefore, reasonsAfter)
	}
	for _, entry := range live.entries[conflictBase:] {
		identity, err := acceptedIdentity(entry.Body)
		if err != nil {
			t.Fatal(err)
		}
		sub := conflictReqs[identity.Key]
		if sub == nil {
			t.Fatalf("unexpected accepted conflict entry %s", identity.Key)
		}
		_, _ = serial.Submit(member, sub, invariantClock)
		if !bytes.Equal(entry.Body, serial.entries[len(serial.entries)-1].Body) {
			t.Fatalf("conflicting batch accepted bytes diverged from serial execution at %s", identity.Key)
		}
	}
}

package acceptedformat

import (
	"crypto/sha256"
	"maps"
	"slices"
	"sync"

	"google.golang.org/protobuf/proto"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

const (
	verifiedShards    = 16
	verifiedShardSize = 32
)

type verifiedBatchEntry struct {
	sum     [32]byte
	rawLen  int
	batch   Batch
	receipt *pb.ChangeRecord
}

type verifiedBatchShard struct {
	mu    sync.RWMutex
	next  int
	slots [verifiedShardSize]verifiedBatchEntry
}

type verifiedRecordEntry struct {
	sum     [32]byte
	rawLen  int
	record  Record
	receipt *pb.ChangeRecord
}

type verifiedRecordShard struct {
	mu    sync.RWMutex
	next  int
	slots [verifiedShardSize]verifiedRecordEntry
}

var (
	batchCache  [verifiedShards]verifiedBatchShard
	recordCache [verifiedShards]verifiedRecordShard
)

func cloneCachedBatch(b Batch) Batch {
	b.Claims = slices.Clone(b.Claims)
	b.Unique = slices.Clone(b.Unique)
	b.Business = slices.Clone(b.Business)
	b.Authorizations = slices.Clone(b.Authorizations)
	b.Receipt = slices.Clone(b.Receipt)
	b.Submission = slices.Clone(b.Submission)
	b.Rows = slices.Clone(b.Rows)
	b.Decisions = slices.Clone(b.Decisions)
	b.Sequences = maps.Clone(b.Sequences)
	b.SequenceBases = maps.Clone(b.SequenceBases)
	b.Intents = slices.Clone(b.Intents)
	b.Observations = slices.Clone(b.Observations)
	b.States = slices.Clone(b.States)
	b.Operations = slices.Clone(b.Operations)
	b.DirectRows = slices.Clone(b.DirectRows)
	b.Iterations = slices.Clone(b.Iterations)
	b.Definitions = slices.Clone(b.Definitions)
	return b
}

func cloneCachedRecord(r Record) Record {
	r.Claims = slices.Clone(r.Claims)
	r.Unique = slices.Clone(r.Unique)
	r.Authorizations = slices.Clone(r.Authorizations)
	r.Receipt = slices.Clone(r.Receipt)
	r.Row.Value = slices.Clone(r.Row.Value)
	r.Row.History = slices.Clone(r.Row.History)
	r.Event.Names = slices.Clone(r.Event.Names)
	r.Event.Changed = slices.Clone(r.Event.Changed)
	r.Event.Subscribers = slices.Clone(r.Event.Subscribers)
	r.Event.Stopped = slices.Clone(r.Event.Stopped)
	r.Event.Effects = slices.Clone(r.Event.Effects)
	return r
}

func lookupVerifiedBatch(raw []byte) ([32]byte, Batch, *pb.ChangeRecord, bool) {
	if len(raw) == 0 || len(raw) > platform.AcceptedResultMaxBytes {
		return [32]byte{}, Batch{}, nil, false
	}
	sum := sha256.Sum256(raw)
	shard := &batchCache[sum[0]%verifiedShards]
	shard.mu.RLock()
	for i := range shard.slots {
		e := &shard.slots[i]
		if e.rawLen == len(raw) && e.sum == sum && e.receipt != nil {
			b := cloneCachedBatch(e.batch)
			r := proto.Clone(e.receipt).(*pb.ChangeRecord)
			shard.mu.RUnlock()
			return sum, b, r, true
		}
	}
	shard.mu.RUnlock()
	return sum, Batch{}, nil, false
}

func rememberVerifiedBatch(sum [32]byte, rawLen int, b Batch, r *pb.ChangeRecord) {
	if rawLen == 0 || r == nil {
		return
	}
	shard := &batchCache[sum[0]%verifiedShards]
	storedBatch := cloneCachedBatch(b)
	storedReceipt := proto.Clone(r).(*pb.ChangeRecord)
	shard.mu.Lock()
	shard.slots[shard.next] = verifiedBatchEntry{sum: sum, rawLen: rawLen, batch: storedBatch, receipt: storedReceipt}
	shard.next = (shard.next + 1) % verifiedShardSize
	shard.mu.Unlock()
}

func lookupVerifiedRecord(raw []byte) ([32]byte, Record, *pb.ChangeRecord, bool) {
	if len(raw) == 0 || len(raw) > platform.AcceptedResultMaxBytes {
		return [32]byte{}, Record{}, nil, false
	}
	sum := sha256.Sum256(raw)
	shard := &recordCache[sum[0]%verifiedShards]
	shard.mu.RLock()
	for i := range shard.slots {
		e := &shard.slots[i]
		if e.rawLen == len(raw) && e.sum == sum && e.receipt != nil {
			rec := cloneCachedRecord(e.record)
			r := proto.Clone(e.receipt).(*pb.ChangeRecord)
			shard.mu.RUnlock()
			return sum, rec, r, true
		}
	}
	shard.mu.RUnlock()
	return sum, Record{}, nil, false
}

func rememberVerifiedRecord(sum [32]byte, rawLen int, rec Record, r *pb.ChangeRecord) {
	if rawLen == 0 || r == nil {
		return
	}
	shard := &recordCache[sum[0]%verifiedShards]
	storedRecord := cloneCachedRecord(rec)
	storedReceipt := proto.Clone(r).(*pb.ChangeRecord)
	shard.mu.Lock()
	shard.slots[shard.next] = verifiedRecordEntry{sum: sum, rawLen: rawLen, record: storedRecord, receipt: storedReceipt}
	shard.next = (shard.next + 1) % verifiedShardSize
	shard.mu.Unlock()
}

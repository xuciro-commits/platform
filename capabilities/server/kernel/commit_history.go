package kernel

import (
	"bytes"
	"slices"
	"strings"
	"sync"

	"platformserver/kernel/acceptedformat"
	"platformserver/kernel/records"
	persistence "platformserver/kernel/store"
)

const commitHistoryCapacity = 1024

type CommitDelta struct {
	Barrier string
	Writes  []string
	Types   []string
	Uniques [][3]string
	Keys    []string
}

type commitSlot struct {
	epoch uint64
	delta CommitDelta
}

type CommitHistory struct {
	mu      sync.Mutex
	pending *CommitDelta
	ring    [commitHistoryCapacity]commitSlot
}

func (h *CommitHistory) Stage(delta CommitDelta) {
	h.mu.Lock()
	h.pending = &delta
	h.mu.Unlock()
}

// Discard drops a delta staged outside a commit, such as by replay, so that the next
// commit records only what it staged itself.
func (h *CommitHistory) Discard() {
	h.mu.Lock()
	h.pending = nil
	h.mu.Unlock()
}

// RecordApplied records the staged delta as the commit at epoch and returns it; a
// commit that staged nothing records a barrier.
func (h *CommitHistory) RecordApplied(epoch uint64) CommitDelta {
	h.mu.Lock()
	delta := CommitDelta{Barrier: "state"}
	if h.pending != nil {
		delta = *h.pending
		h.pending = nil
	}
	h.ring[epoch%commitHistoryCapacity] = commitSlot{epoch: epoch, delta: delta}
	h.mu.Unlock()
	return delta
}

// Touches reports whether the commit may have changed rows of typ.
func (d CommitDelta) Touches(typ string) bool {
	return d.Barrier != "" || slices.Contains(d.Types, typ)
}

func (h *CommitHistory) Conflict(afterEpoch, currentEpoch uint64, reads records.ReadSetSnapshot, checkKey string) string {
	if afterEpoch == currentEpoch {
		return ""
	}
	if currentEpoch < afterEpoch || currentEpoch-afterEpoch > commitHistoryCapacity {
		return "state"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ep := afterEpoch + 1; ep <= currentEpoch; ep++ {
		slot := h.ring[ep%commitHistoryCapacity]
		if slot.epoch != ep {
			return "state"
		}
		d := slot.delta
		if d.Barrier != "" {
			return d.Barrier
		}
		if checkKey != "" && slices.Contains(d.Keys, checkKey) {
			return "idempotency"
		}
		for _, ref := range d.Writes {
			if reads.HasRow(ref) {
				return "record_conflict"
			}
		}
		for _, typ := range d.Types {
			if reads.HasType(typ) {
				return "scan_conflict"
			}
		}
		for _, u := range d.Uniques {
			if reads.HasUnique(u) {
				return "unique_conflict"
			}
		}
	}
	return ""
}

func collectDraftCommitDelta(draft *records.Store, beforeStore *records.Store, replacements []persistence.StateUnique, keys []string) CommitDelta {
	typeSet := map[string]struct{}{}
	var writes []string
	for ref := range draft.Writes() {
		writes = append(writes, ref)
		if typ, _, ok := strings.Cut(ref, "/"); ok {
			typeSet[typ] = struct{}{}
		}
	}
	for _, typ := range draft.LocalTypes() {
		typeSet[typ] = struct{}{}
	}
	var uniques [][3]string
	if len(replacements) > 0 {
		seen := map[[3]string]struct{}{}
		add := func(typ, rule, key string) {
			if key == "" {
				return
			}
			u := [3]string{typ, rule, key}
			if _, ok := seen[u]; !ok {
				seen[u] = struct{}{}
				uniques = append(uniques, u)
			}
		}
		for _, item := range replacements {
			for rule, key := range item.Keys {
				add(item.Type, rule, key)
			}
		}
		if beforeStore != nil {
			beforeStore.Lock()
			for _, item := range replacements {
				for rule, key := range beforeStore.UniqueKeys(item.Type, item.ID) {
					add(item.Type, rule, key)
				}
			}
			beforeStore.Unlock()
		}
	}
	types := make([]string, 0, len(typeSet))
	for typ := range typeSet {
		types = append(types, typ)
	}
	return CommitDelta{Writes: writes, Types: types, Uniques: uniques, Keys: keys}
}

func batchCommitBarrier(result acceptedformat.Batch, definitionType string) string {
	if len(result.Definitions) > 0 ||
		slices.ContainsFunc(result.Rows, func(r acceptedformat.BatchRow) bool { return r.Type == definitionType }) ||
		slices.ContainsFunc(result.Decisions, func(d acceptedformat.Decision) bool { return d.Publication != nil }) {
		return "definitions"
	}
	if result.Control != nil || len(result.States) > 0 || len(result.Operations) > 0 || result.Notices != nil || len(result.Intents) > 0 {
		return "state"
	}
	for _, obs := range result.Observations {
		if string(bytes.TrimSpace(obs.Body)) != "[]" {
			return "state"
		}
	}
	return ""
}

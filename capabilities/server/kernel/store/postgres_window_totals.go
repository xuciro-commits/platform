package store

import (
	"bytes"
	"encoding/json"
	"sync"
)

const windowTotalLimit = 4096

type windowTotalKey struct {
	tenant, typ string
	archived    bool
}

type windowTotal struct {
	position int64
	total    int
}

type windowTotals struct {
	mu     sync.Mutex
	counts map[windowTotalKey]windowTotal
}

func imageArchived(raw []byte) bool {
	if !bytes.Contains(raw, []byte(`"archived"`)) {
		return false
	}
	var doc struct {
		Value map[string]json.RawMessage `json:"value"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return false
	}
	v, ok := doc.Value["archived"]
	return ok && bytes.Equal(bytes.TrimSpace(v), []byte("true"))
}

func (w *windowTotals) at(key windowTotalKey, position int64) (int, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	known, ok := w.counts[key]
	return known.total, ok && known.position == position
}

func (w *windowTotals) remember(key windowTotalKey, position int64, total int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	known, ok := w.counts[key]
	if ok && known.position > position {
		return
	}
	if w.counts == nil {
		w.counts = map[windowTotalKey]windowTotal{}
	}
	if !ok && len(w.counts) >= windowTotalLimit {
		for evicted := range w.counts {
			delete(w.counts, evicted)
			break
		}
	}
	w.counts[key] = windowTotal{position: position, total: total}
}

func (w *windowTotals) advance(tenant string, position int64, replacements int, priors, written map[[2]string]StateCurrent) {
	if replacements > 0 {
		w.forget(tenant)
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.counts) == 0 {
		return
	}
	var allDiff, visDiff map[string]int
	for key, after := range written {
		before := priors[key]
		bEx, aEx := len(before.Image) > 0, len(after.Image) > 0
		bVis := bEx && !imageArchived(before.Image)
		aVis := aEx && !imageArchived(after.Image)
		if bEx != aEx {
			if allDiff == nil {
				allDiff = map[string]int{}
			}
			if aEx {
				allDiff[key[0]]++
			} else {
				allDiff[key[0]]--
			}
		}
		if bVis != aVis {
			if visDiff == nil {
				visDiff = map[string]int{}
			}
			if aVis {
				visDiff[key[0]]++
			} else {
				visDiff[key[0]]--
			}
		}
	}
	prev := position - 1
	for k, v := range w.counts {
		if k.tenant != tenant || v.position != prev {
			continue
		}
		delta := 0
		if k.archived {
			delta = allDiff[k.typ]
		} else {
			delta = visDiff[k.typ]
		}
		w.counts[k] = windowTotal{position: position, total: max(0, v.total+delta)}
	}
}

func (w *windowTotals) forget(tenant string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for k := range w.counts {
		if k.tenant == tenant {
			delete(w.counts, k)
		}
	}
}

package store

import "sync"

const windowTotalLimit = 4096

type windowTotalKey struct {
	tenant, typ string
	archived    bool
}

type windowTotal struct {
	position int64
	total    int
}

// windowTotals keeps each list's row count at the latest position a read view
// counted it. SQL state at a tenant position is a function of the append-only
// journal prefix, so a count taken in a view at that position stays true for it.
type windowTotals struct {
	mu     sync.Mutex
	counts map[windowTotalKey]windowTotal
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

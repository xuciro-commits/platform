package kernel

import (
	"context"
	"platformserver/kernel/protocol"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
	"slices"
)

type ImportBatch struct {
	Rows    []protocol.ImportRow
	Items   []persistence.AcceptedAppend
	Uploads []string
}
type ImportStream[G any] struct {
	Sequence      *Sequence
	Bindings      func() uint64
	Unavailable   func() bool
	MissingUpload func(string) bool
	Prepare       func([]G, func(ImageVersion, ImportBatch) bool)
	Commit        func(G, ImportBatch) *platform.Error
	Single        func(G) (ImportBatch, *platform.Error)
}

// A single private view prepares rows in file order. The unbuffered handoff
// lets it prepare one group during the previous commit, never two commits at once.
// Any intervening tenant change invalidates the remaining speculative work.
func (h ImportStream[G]) Run(groups []G) ([]protocol.ImportRow, *platform.Error) {
	rows := []protocol.ImportRow{}
	for len(groups) > 0 {
		if len(groups) > 1 {
			count, err := h.window(groups[:min(16, len(groups))], &rows)
			if err != nil {
				return nil, err
			}
			groups = groups[count:]
			if count > 0 {
				continue
			}
		}
		result, err := h.Single(groups[0])
		if err != nil {
			return nil, err
		}
		rows = append(rows, result.Rows...)
		groups = groups[1:]
	}
	return rows, nil
}

func (h ImportStream[G]) window(groups []G, rows *[]protocol.ImportRow) (int, *platform.Error) {
	type ready struct {
		batch   ImportBatch
		version ImageVersion
	}
	handoff := make(chan ready)
	proceed := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan struct{})
	defer func() { close(stop); <-done }()
	go func() {
		defer close(done)
		defer close(handoff)
		h.Prepare(groups, func(base ImageVersion, value ImportBatch) bool {
			select {
			case handoff <- ready{value, base}:
				select {
				case <-proceed:
					return true
				case <-stop:
					return false
				}
			case <-stop:
				return false
			}
		})
	}()
	var expected ImageVersion
	i := 0
	for next := range handoff {
		if i == 0 {
			expected = next.version
		}
		lane := &h.Sequence.Lane
		if err := lane.HoldForCommit(context.Background(), "import"); err != nil {
			return i, CommitRefusal(err)
		}
		committed, err := func() (bool, *platform.Error) {
			defer lane.Unlock()
			if h.Unavailable() || expected.Conflict(h.version(), false) != "" || slices.ContainsFunc(next.batch.Uploads, h.MissingUpload) {
				return false, nil
			}
			proceed <- struct{}{}
			if err := h.Commit(groups[i], next.batch); err != nil {
				return false, err
			}
			expected = h.version()
			return true, nil
		}()
		if !committed {
			return i, err
		}
		*rows = append(*rows, next.batch.Rows...)
		i++
	}
	return i, nil
}

func (h ImportStream[G]) version() ImageVersion {
	h.Sequence.Projection.Lock()
	defer h.Sequence.Projection.Unlock()
	return h.Sequence.ImageVersionLocked(h.Bindings())
}

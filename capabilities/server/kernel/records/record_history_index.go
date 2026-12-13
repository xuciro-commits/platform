package records

import (
	"platformserver/kernel/values"
	"slices"
	"strconv"
)

type Index[V any] = values.Index[V]
type Entry[V any] = values.Entry[V]

func From[V any](entries []Entry[V]) (Index[V], error) { return values.From(entries) }

const changesKept = 10000

type RecentChanges struct {
	Entries Index[[]string]
	order   Index[string]
	next    int
}

func (r *RecentChanges) Remember(change, ref string) {
	if r.Entries.Get(change) == nil {
		slot := strconv.Itoa(r.next)
		if oldest := r.order.Get(slot); oldest != "" {
			r.Entries.Remove(oldest)
		}
		r.order.Set(slot, change)
		r.next = (r.next + 1) % changesKept
	}
	if refs := r.Entries.Get(change); !slices.Contains(refs, ref) {
		r.Entries.Set(change, append(slices.Clone(refs), ref))
	}
}

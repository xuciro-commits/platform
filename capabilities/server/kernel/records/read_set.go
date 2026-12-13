package records

import (
	"maps"
	"slices"
	"strings"
	"sync"
)

type ReadSet struct {
	mu      sync.Mutex
	rows    map[string]struct{}
	types   map[string]struct{}
	uniques map[[3]string]struct{}
}

func NewReadSet() *ReadSet {
	return &ReadSet{
		rows:    map[string]struct{}{},
		types:   map[string]struct{}{},
		uniques: map[[3]string]struct{}{},
	}
}

func (r *ReadSet) ReadRow(typ, id string) {
	if r == nil || typ == "" || id == "" {
		return
	}
	ref := typ + "/" + id
	r.mu.Lock()
	r.rows[ref] = struct{}{}
	r.mu.Unlock()
}

func (r *ReadSet) ReadRows(typ string, ids []string) {
	if r == nil || typ == "" || len(ids) == 0 {
		return
	}
	r.mu.Lock()
	for _, id := range ids {
		if id != "" {
			r.rows[typ+"/"+id] = struct{}{}
		}
	}
	r.mu.Unlock()
}

func (r *ReadSet) ScanType(typ string) {
	if r == nil || typ == "" {
		return
	}
	r.mu.Lock()
	r.types[typ] = struct{}{}
	r.mu.Unlock()
}

func (r *ReadSet) ReadUnique(typ, rule, key string) {
	if r == nil || typ == "" || rule == "" || key == "" {
		return
	}
	r.mu.Lock()
	r.uniques[[3]string{typ, rule, key}] = struct{}{}
	r.mu.Unlock()
}

type ReadSetSnapshot struct {
	rows    map[string]struct{}
	types   map[string]struct{}
	uniques map[[3]string]struct{}
}

func (r *ReadSet) Snapshot() ReadSetSnapshot {
	if r == nil {
		return ReadSetSnapshot{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return ReadSetSnapshot{
		rows:    maps.Clone(r.rows),
		types:   maps.Clone(r.types),
		uniques: maps.Clone(r.uniques),
	}
}

func (s ReadSetSnapshot) HasRow(ref string) bool {
	_, ok := s.rows[ref]
	return ok
}

func (s ReadSetSnapshot) HasType(typ string) bool {
	_, ok := s.types[typ]
	return ok
}

func (s ReadSetSnapshot) HasUnique(u [3]string) bool {
	_, ok := s.uniques[u]
	return ok
}

func (s ReadSetSnapshot) Rows() []string {
	return slices.Sorted(maps.Keys(s.rows))
}

func (s ReadSetSnapshot) Types() []string {
	return slices.Sorted(maps.Keys(s.types))
}

func storeReads(s *Store) *ReadSet {
	if s == nil {
		return nil
	}
	return s.reads
}

func (s *Store) EnableReadTracking() *ReadSet {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := NewReadSet()
	s.reads = r
	for typ, et := range s.types {
		et.rows = et.rows.WithReads(typ, r)
	}
	return r
}

func (s *Store) ReadSet() *ReadSet {
	if s == nil {
		return nil
	}
	return s.reads
}

func (s *Store) RecordScan(typ string) {
	if s != nil {
		s.reads.ScanType(typ)
	}
}

func (s *Store) RecordRowRead(typ, id string) {
	if s != nil {
		s.reads.ReadRow(typ, id)
	}
}

func (s *Store) RecordUniqueRead(typ, rule, key string) {
	if s != nil {
		s.reads.ReadUnique(typ, rule, key)
	}
}

func (s *Store) RebaseOnto(live *Store, priors map[string]*Row) {
	if !s.NeedsCrossRowValidation() {
		s.mu.Lock()
		if s.parent != nil {
			s.parent.mu.Lock()
			for ref, prior := range priors {
				typ, id, ok := strings.Cut(ref, "/")
				if !ok {
					continue
				}
				if et := s.parent.types[typ]; et != nil {
					if prior == nil {
						et.rows.Remove(id)
					} else {
						et.rows.Set(id, prior)
					}
					et.rows = et.rows.WithReads(typ, nil)
				}
				if det := s.types[typ]; det != nil {
					det.rows = det.rows.WithReads(typ, nil)
				}
			}
			s.parent.reads = nil
			s.reads = nil
			s.parent.mu.Unlock()
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	base := live.ForkRecords()
	base.mu.Lock()
	for ref, prior := range priors {
		typ, id, ok := strings.Cut(ref, "/")
		if !ok {
			continue
		}
		et := base.types[typ]
		if et == nil {
			continue
		}
		if prior == nil {
			et.rows.Remove(id)
		} else {
			et.rows.Set(id, prior)
		}
	}
	baseGen := base.generation
	base.mu.Unlock()
	s.parent = base
	s.baseGeneration = baseGen
	s.reads = nil
	s.current = base.current.Fork(func(typ string) EntityInfo { return s.types[typ].Info() })
	for typ, et := range s.types {
		et.rows = et.rows.WithReads(typ, nil)
		if et.rows.Sourced() {
			et.rows = et.rows.Rebind(s.current.Source(typ, nil))
		}
	}
}

func (s *Store) LocalTypes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(maps.Keys(s.local))
}

func (s *Store) NeedsCrossRowValidation() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.uniqueLinks) > 0 || len(s.archiveLinks) > 0 {
		return true
	}
	for _, et := range s.types {
		for _, rule := range et.info.Constraints {
			if rule.Kind == "unique" && rule.Scope != "" && rule.Scope != "tenant" {
				return true
			}
		}
	}
	return false
}

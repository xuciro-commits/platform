package records

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"maps"
	persistence "platformserver/kernel/store"
	"platformserver/platform"

	"reflect"

	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

type Store struct {
	current *CurrentScope
	rules   platform.RuleEngine

	mu       sync.Mutex
	countsMu sync.Mutex

	rowCounts      map[string]cachedRowCount
	liveVersions   map[string]uint64
	uniqueLinks    map[string]platform.LinkType
	archiveLinks   map[string]platform.LinkType
	types          map[string]*Type
	byGo           map[reflect.Type]*Type
	parent         *Store
	generation     uint64
	baseGeneration uint64
	mutation       uint64
	writes         map[string]bool
	local          map[string]bool
	contents       map[string]uint64
	sealed         bool
	touched        func(typ, id string)
	dirty          Index[bool]
	recentChanges  RecentChanges
	reads          *ReadSet
}

type Type struct {
	ledgerPlan         ledgerPlan
	ledgerImage        ledgerProjection
	ledgerReady        bool
	store              *Store
	indexes            DerivedIndexes
	info               *platform.RecordTypeInfo
	rows               Rows
	fullImage          bool
	knowledge          bool
	retainedProjection bool
	narrowed           bool
	formats            *FormatSet
	authMeta           *atomic.Pointer[TypeAuthMeta]
}

func NewStore() *Store {
	s := &Store{rules: platform.NativeRules{}, types: map[string]*Type{}, byGo: map[reflect.Type]*Type{}}
	s.current = NewCurrentScope(func(typ string) platform.RecordTypeInfo { return s.types[typ].Info() })
	return s
}

func (s *Store) ForkRecords() *Store {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ForkRecordsLocked()
}

func (s *Store) ForkReadOnly() *Store {
	draft := &Store{rules: s.rules, liveVersions: s.liveVersions, contents: s.contents, uniqueLinks: s.uniqueLinks, archiveLinks: s.archiveLinks, parent: s, generation: s.generation, baseGeneration: s.generation, mutation: s.mutation, types: make(map[string]*Type, len(s.types)), byGo: make(map[reflect.Type]*Type, len(s.byGo)), recentChanges: s.recentChanges, reads: s.reads}
	draft.current = s.current.Fork(func(typ string) platform.RecordTypeInfo { return s.types[typ].Info() })
	for typ, et := range s.types {
		copied := &Type{store: draft, ledgerPlan: et.ledgerPlan, ledgerImage: et.ledgerImage, ledgerReady: et.ledgerReady, indexes: et.indexes, info: et.info, knowledge: et.knowledge, rows: et.rows.WithReads(typ, s.reads), fullImage: et.fullImage, retainedProjection: et.retainedProjection, narrowed: et.narrowed, formats: et.formats, authMeta: et.authMeta}
		if copied.rows.Sourced() {
			copied.rows = copied.rows.Rebind(draft.current.Source(typ, nil))
		}
		draft.types[typ] = copied
		draft.byGo[et.info.Go] = copied
	}
	return draft
}

func (s *Store) ForkRecordsLocked() *Store {
	s.PrepareUniqueIndexes()
	draft := &Store{rules: s.rules, liveVersions: maps.Clone(s.liveVersions), contents: maps.Clone(s.contents), uniqueLinks: maps.Clone(s.uniqueLinks), archiveLinks: maps.Clone(s.archiveLinks), parent: s, generation: s.generation, baseGeneration: s.generation, mutation: s.mutation, types: make(map[string]*Type, len(s.types)),
		byGo: make(map[reflect.Type]*Type, len(s.byGo)), writes: map[string]bool{},
		dirty: s.dirty, recentChanges: s.recentChanges, reads: s.reads}
	draft.current = s.current.Fork(func(typ string) platform.RecordTypeInfo { return draft.types[typ].Info() })
	copies := make([]Type, len(s.types))
	metadata := make([]atomic.Pointer[TypeAuthMeta], len(s.types))
	for typ, et := range s.types {
		i := len(draft.types)
		authMeta := &metadata[i]
		if et.authMeta != nil {
			authMeta.Store(et.authMeta.Load())
		}
		copied := &copies[i]
		*copied = Type{store: draft, ledgerPlan: et.ledgerPlan, ledgerImage: et.ledgerImage, ledgerReady: et.ledgerReady, indexes: et.indexes.Fork(), info: et.info, knowledge: et.knowledge, rows: et.rows.WithReads(typ, s.reads), fullImage: s.parent != nil && et.fullImage, retainedProjection: et.retainedProjection, narrowed: et.narrowed, formats: et.formats, authMeta: authMeta}
		if copied.rows.Sourced() {
			copied.rows = copied.rows.Rebind(draft.current.Source(typ, nil))
		}
		draft.types[typ] = copied
		draft.byGo[et.info.Go] = copied
	}
	return draft
}

func (s *Store) PromoteRecords(draft *Store) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if draft == nil || draft.parent != s {
		return fmt.Errorf("record draft belongs to another store")
	}
	draft.mu.Lock()
	defer draft.mu.Unlock()
	if draft.sealed || s.generation != draft.baseGeneration {
		return fmt.Errorf("record draft is stale or already promoted")
	}
	if err := draft.ValidateChangedLinkConstraintsLocked(); err != nil {
		return err
	}
	s.uniqueLinks = draft.uniqueLinks
	s.archiveLinks = draft.archiveLinks
	s.types, s.byGo = draft.types, draft.byGo
	for _, et := range s.types {
		et.store = s
		et.rows = et.rows.WithReads(et.info.Type, s.reads)
		if et.rows.Sourced() {
			et.rows = et.rows.Rebind(s.current.Source(et.info.Type, nil))
		}
	}
	if s.parent == nil {
		for _, et := range s.types {
			et.fullImage = false
		}
	}
	s.current.SelectRelease(draft.current.Release())
	s.dirty, s.recentChanges = draft.dirty, draft.recentChanges
	s.generation++
	draft.sealed = true
	refs := make([]string, 0, len(draft.writes))
	for ref := range draft.writes {
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	for _, ref := range refs {
		typ, _, _ := strings.Cut(ref, "/")
		s.LiveTouched(typ)
		if s.parent == nil && s.current.Backend() != nil {
			_, id, _ := strings.Cut(ref, "/")
			et := s.types[typ]
			s.AttachHistory(et, id, et.rows.Get(id), s.current.Backend(), s.current.Tenant())
		}
		if s.touched != nil {
			typ, id, _ := strings.Cut(ref, "/")
			s.touched(typ, id)
		}
	}
	for typ := range draft.local {
		if et := s.types[typ]; et != nil && et.info.ReadOnlyProjection() {
			s.LiveTouched(typ)
		}
		s.changed(typ)
	}
	for ref := range draft.writes {
		typ, _, _ := strings.Cut(ref, "/")
		s.changed(typ)
	}
	return nil
}

func (s *Store) EntityInfo(name string) (platform.RecordTypeInfo, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.EntityInfoUnlocked(name)
}

func (s *Store) EntityInfoUnlocked(name string) (platform.RecordTypeInfo, bool) {
	et := s.types[name]
	if et == nil {
		return platform.RecordTypeInfo{}, false
	}
	return et.Info(), true
}

func (s *Store) TypeNames() map[string]bool {
	out := map[string]bool{}
	for _, et := range s.SortedTypes() {
		out[et.Info().Type] = true
	}
	return out
}

func (s *Store) SortedTypes() []*Type {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Type, 0, len(s.types))
	for _, et := range s.types {
		out = append(out, et)
	}
	slices.SortFunc(out, func(a, b *Type) int { return strings.Compare(a.info.Type, b.info.Type) })
	return out
}

func (s *Store) LiveTouched(typ string) {
	if s.liveVersions == nil {
		s.liveVersions = map[string]uint64{}
	}
	s.liveVersions[typ]++
}

// changed notes that typ's rows changed. The root counts the change; a draft
// remembers it, because sibling drafts would otherwise share one count.
func (s *Store) changed(typ string) {
	s.mutation++
	if s.parent == nil {
		if s.contents == nil {
			s.contents = map[string]uint64{}
		}
		s.contents[typ]++
		return
	}
	if s.local == nil {
		s.local = map[string]bool{}
	}
	s.local[typ] = true
}

// Fingerprint names the contents of types: the root store, the release and how
// often each changed there. It is false when this store or a draft it descends from
// changed one of them.
func (s *Store) Fingerprint(types ...string) (*Store, string, bool) {
	cursor := s
	for cursor.parent != nil {
		for _, typ := range types {
			if cursor.local[typ] {
				return nil, "", false
			}
		}
		cursor = cursor.parent
	}
	var key strings.Builder
	key.WriteString(s.current.Release())
	for _, typ := range types {
		fmt.Fprintf(&key, "/%d", s.contents[typ])
		s.reads.ScanType(typ)
	}
	return cursor, key.String(), true
}

func (et *Type) SetRows(rows Index[*Row]) {
	et.rows, et.fullImage = MemoryRows(rows).WithReads(et.info.Type, storeReads(et.store)), true
	et.ledgerReady = false
	et.indexes.Reset()
	if et.store != nil {
		et.store.changed(et.info.Type)
		for _, other := range et.store.types {
			other.indexes.ResetUnique()
		}
	}
}

func (et *Type) SetRow(id string, value *Row) error {
	if et.info.BalanceOf != "" {
		return fmt.Errorf("ledger balance is read-only")
	}
	if et.info.InFlight != "" {
		return fmt.Errorf("projection is read-only")
	}
	if et.info.Ledger != nil {
		prior := et.rows.Get(id)
		if prior == nil {
			if Header(value.Value).Archived {
				return fmt.Errorf("ledger facts are immutable")
			}
			if err := et.ensureLedger(); err != nil {
				return err
			}
			f, err := ledgerRecord(value.Value)
			if err != nil {
				return err
			}
			next, err := et.ledgerImage.apply(et.ledgerPlan.replayPlan(), f)
			if err != nil {
				return err
			}
			et.ledgerImage = next
			if err := et.updateLedgerBalanceRows(f); err != nil {
				return err
			}
		} else if !reflect.DeepEqual(prior.Value.Interface(), value.Value.Interface()) {
			return fmt.Errorf("ledger facts are immutable")
		}
	}
	et.indexes.ReplaceReferences(et.Info(), et.rows, id, value)
	et.rows.Set(id, value)
	if et.store != nil {
		et.store.changed(et.info.Type)
		et.store.RefreshUniqueIndexes(et.info.Type, id)
	}
	return nil
}

func (et *Type) IndexImage() IndexImage {
	return IndexImage{Info: et.Info(), Rows: et.rows.WithReads(et.info.Type, storeReads(et.store)), Indexes: &et.indexes, RetainedProjection: et.retainedProjection, Reads: storeReads(et.store), Current: func() *CurrentScope { return et.store.current }}
}

func (s *Store) IndexImage(typ string) (IndexImage, bool) {
	et := s.types[typ]
	if et == nil {
		return IndexImage{}, false
	}
	return et.IndexImage(), true
}

func (et *Type) ReferenceIndex(field platform.FieldInfo) References {
	return et.indexes.References(et.IndexImage(), field)
}

func (et *Type) ReferenceBucket(field platform.FieldInfo, target string) Bucket {
	return et.indexes.ReferenceBucket(et.IndexImage(), field, target)
}

func (et *Type) UniqueIndex(s *Store, rule platform.Constraint) UniqueIndex {
	return et.indexes.Unique(et.IndexImage(), s.IndexImage, rule)
}

func (s *Store) RefreshUniqueIndexes(changedType, changedID string) {
	for _, et := range s.types {
		et.indexes.RefreshUnique(et.IndexImage(), s.IndexImage, changedType, changedID)
	}
}

func (s *Store) UniqueKeys(typ, id string) map[string]string {
	keys := map[string]string{}
	et := s.types[typ]
	if et == nil {
		return keys
	}
	r := et.rows.Get(id)
	if r == nil {
		return keys
	}
	for _, rule := range et.info.Constraints {
		if rule.Kind != "unique" {
			continue
		}
		key, err := UniqueKey(s.IndexImage, et.Info(), rule, r.Value)
		if err == nil && key != "" {
			keys[rule.Name] = key
		}
	}
	return keys
}

func (s *Store) UniqueChanges() map[string]map[string]string {
	var affected Index[bool]
	for ref := range s.writes {
		affected.Set(ref, true)
		typ, id, _ := strings.Cut(ref, "/")
		for _, et := range s.types {
			for _, rule := range et.info.Constraints {
				if rule.Kind != "unique" {
					continue
				}
				for child := range ScopeDependents(s.IndexImage, et.Info(), rule, typ, id).All() {
					affected.Set(et.info.Type+"/"+child, true)
				}
			}
		}
	}
	for typ, et := range s.types {
		if !et.fullImage || et.info.ReadOnlyProjection() {
			continue
		}
		for id := range et.rows.All() {
			affected.Set(typ+"/"+id, true)
		}
	}
	changes := map[string]map[string]string{}
	for ref := range affected.All() {
		typ, id, _ := strings.Cut(ref, "/")
		changes[ref] = s.UniqueKeys(typ, id)
	}
	return changes
}

func (s *Store) PrepareUniqueIndexes() {
	if s.current.Backend() != nil {
		return
	}
	for _, et := range s.types {
		for _, rule := range et.info.Constraints {
			if rule.Kind == "unique" {
				et.UniqueIndex(s, rule)
			}
		}
	}
}

// UseCurrentRows rebinds every type to the current SQL rows. Only the types touched
// counts as changed contents; nil touches every type.
func (s *Store) UseCurrentRows(touched func(string) bool) {
	for typ, et := range s.types {
		if et.info.ReadOnlyProjection() {
			continue
		}
		et.rows = SourceRows(s.current.Source(typ, nil)).WithReads(typ, s.reads)
		et.indexes.Reset()
		et.fullImage = false
		if touched == nil || touched(typ) {
			s.changed(typ)
		}
	}
}

func (s *Store) AttachHistory(et *Type, id string, r *Row, store persistence.RuntimeState, tenant string) {
	count := r.HistoryLength()
	copy := *r
	copy.History = nil
	copy.HistoryParent = nil
	copy.HistoryCount = count
	typ := et.info.Type
	copy.LoadHistory = func(after int) []RecordChange {
		list, err := store.StateHistory(context.Background(), tenant, typ, id, after, count)
		if err != nil {
			panic(fmt.Errorf("record history %s/%s: %w", typ, id, err))
		}
		out := make([]RecordChange, len(list))
		for i, raw := range list {
			if err := json.Unmarshal(raw, &out[i]); err != nil {
				panic(err)
			}
		}
		return out
	}
	if err := et.SetRow(id, &copy); err != nil {
		panic(err)
	}
}

func DecodeRowImage(info platform.RecordTypeInfo, raw json.RawMessage, projection *Projection, release, format string) (json.RawMessage, error) {
	decode, err := DecodeFormattedImage(info, raw, projection, release, format)
	if err == nil {
		return decode, nil
	}
	pruned, pruneErr := PruneImage(info, raw)
	if pruneErr != nil {
		return nil, err
	}
	return DecodeFormattedImage(info, pruned, projection, release, format)
}

func (s *Store) Install(info platform.RecordTypeInfo) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if other := s.byGo[info.Go]; other != nil && other.info.Type != info.Type {
		return fmt.Errorf("%s: another type is already this Go type", info.Type)
	}
	formats, err := CompileFormats(info, s.rules)
	if err != nil {
		return fmt.Errorf("%s: %w", info.Type, err)
	}
	et := &Type{store: s, info: &info, rows: Rows{}.WithReads(info.Type, s.reads), knowledge: KnowledgeBearing(info), formats: formats, authMeta: &atomic.Pointer[TypeAuthMeta]{}}
	if before := s.types[info.Type]; before != nil {
		if (before.info.Ledger != nil) != (info.Ledger != nil) && before.rows.Len() > 0 {
			return fmt.Errorf("cannot change ledger identity after facts exist")
		}
		if before.info.BalanceOf != info.BalanceOf || before.info.InFlight != info.InFlight {
			return fmt.Errorf("cannot replace a balance with an ordinary type")
		}
		if before.info.App != info.App {
			return fmt.Errorf("%s is declared by %s", info.Type, before.info.App)
		}
		if before.info.Versioning != nil && !reflect.DeepEqual(before.info.Versioning, info.Versioning) || len(before.info.VersionPins) > 0 && !reflect.DeepEqual(before.info.VersionPins, info.VersionPins) {
			return fmt.Errorf("published business versioning and pin bindings are retained")
		}
		rows := before.rows
		if info.BalanceOf != "" {
			rows = Rows{}
		}
		if rows.Sourced() && s.current.Backend() != nil && !before.retainedProjection {
			rows = rows.Rebind(s.current.Source(info.Type, &info))
		}
		entries := make([]Entry[*Row], 0, rows.Stored())
		for id, r := range rows.All() {
			raw, err := r.Image()
			if err != nil {
				return err
			}
			v := reflect.New(info.Go).Elem()
			decode, err := DecodeRowImage(info, raw, r.Projection, s.current.Release(), r.Format)
			if err != nil {
				return err
			}
			if err := json.Unmarshal(decode, v.Addr().Interface()); err != nil {
				return err
			}
			platform.ApplyFieldAliases(info, v)
			EmptyLists(v)
			installed := &Row{Value: v, Format: r.Format, HistoryParent: r.HistoryParent, HistoryHead: r.HistoryHead, History: r.History, LoadHistory: r.LoadHistory, HistoryCount: r.HistoryCount, Projection: r.Projection, Extraction: r.Extraction}
			installed.RetainOriginal(raw)
			entries = append(entries, Entry[*Row]{Key: id, Value: installed})
		}
		index, err := From(entries)
		if err != nil {
			return err
		}
		et.SetRows(index)
		delete(s.byGo, before.info.Go)
	} else if !info.ReadOnlyProjection() && s.current.Backend() != nil && s.current.View() != nil {
		et.rows = SourceRows(s.current.Source(info.Type, nil)).WithReads(info.Type, s.reads)
	}
	s.types[info.Type], s.byGo[info.Go] = et, et
	if info.BalanceOf != "" {
		if err := s.rebuildLedgerBalanceLocked(et); err != nil {
			return err
		}
	}
	s.changed(info.Type)
	s.generation++
	return nil
}

func (s *Store) Lock()                              { s.mu.Lock() }
func (s *Store) Unlock()                            { s.mu.Unlock() }
func (s *Store) Current() *CurrentScope             { return s.current }
func (s *Store) SetRules(rules platform.RuleEngine) { s.rules = rules }
func (s *Store) Type(name string) *Type             { return s.types[name] }
func (s *Store) GoType(shape reflect.Type) *Type    { return s.byGo[shape] }
func (s *Store) TypeCount() int                     { return len(s.types) }
func (s *Store) Types() iter.Seq2[string, *Type]    { return maps.All(s.types) }
func (s *Store) Parent() *Store                     { return s.parent }
func (s *Store) Generation() uint64                 { return s.generation }
func (s *Store) Mutation() uint64                   { return s.mutation }
func (s *Store) Writes() iter.Seq[string]           { return maps.Keys(s.writes) }
func (s *Store) Written(ref string) bool            { return s.writes[ref] }
func (s *Store) WriteCount() int                    { return len(s.writes) }
func (s *Store) TrackWrite(ref string)              { s.writes[ref] = true }
func (s *Store) TakeDirty() Index[bool]             { dirty := s.dirty; s.dirty = Index[bool]{}; return dirty }
func (s *Store) MarkDirty(ref string)               { s.dirty.Set(ref, true) }
func (s *Store) RememberChange(change, ref string)  { s.recentChanges.Remember(change, ref) }
func (s *Store) Changed(change string) []string {
	return slices.Clone(s.recentChanges.Entries.Get(change))
}
func (s *Store) LiveVersion(typ string) uint64 { return s.liveVersions[typ] }
func (s *Store) LiveVersions() map[string]uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.liveVersions)
}
func (s *Store) SetTouched(touched func(string, string)) { s.touched = touched }
func (s *Store) InheritDecision(base *Store) {
	s.parent, s.baseGeneration, s.writes = base.parent, base.baseGeneration, maps.Clone(base.writes)
	s.local = maps.Clone(base.local)
	s.mutation++
}
func (s *Store) Restored()                     { s.generation++; s.mutation++ }
func (et *Type) Info() platform.RecordTypeInfo { return *et.info }
func (et *Type) Rows() Rows {
	rows := et.rows.WithReads(et.info.Type, storeReads(et.store))
	if !et.narrowed {
		rows = rows.WithStore(et.store)
	}
	return rows
}
func (et *Type) Knowledge() bool          { return et.knowledge }
func (et *Type) RetainedProjection() bool { return et.retainedProjection }
func NewTypeView(info platform.RecordTypeInfo, rows Rows, retained bool) *Type {
	return &Type{info: &info, rows: rows, retainedProjection: retained}
}

func (s *Store) ReplaceReadType(info platform.RecordTypeInfo, rows Rows, retained bool) *Type {
	knowledge := KnowledgeBearing(info)
	if old := s.types[info.Type]; old != nil {
		knowledge = old.knowledge
		delete(s.byGo, old.info.Go)
	}
	formats, _ := CompileFormats(info, s.rules)
	et := &Type{store: s, info: &info, rows: rows.WithReads(info.Type, s.reads), knowledge: knowledge, retainedProjection: retained, narrowed: true, formats: formats, authMeta: &atomic.Pointer[TypeAuthMeta]{}}
	s.types[info.Type], s.byGo[info.Go] = et, et
	s.mutation++
	return et
}

func (s *Store) WriteSnapshot() map[string]bool   { return maps.Clone(s.writes) }
func (s *Store) UseWrites(writes map[string]bool) { s.writes = writes; s.mutation++ }
func (s *Store) ExtendDecision(base *Store) {
	s.parent, s.baseGeneration = base.parent, base.baseGeneration
	maps.Copy(s.writes, base.writes)
	s.mutation++
}
func (s *Store) Anchor(parent *Store) error {
	writes, local := map[string]bool{}, map[string]bool{}
	cursor := s
	var generation uint64
	for cursor != parent {
		if cursor == nil || cursor.parent == nil || cursor.sealed {
			return fmt.Errorf("release record view is not an unpromoted descendant")
		}
		predecessor := cursor.parent
		if predecessor.generation != cursor.baseGeneration {
			return fmt.Errorf("release record predecessor changed")
		}
		maps.Copy(writes, cursor.writes)
		maps.Copy(local, cursor.local)
		generation = cursor.baseGeneration
		cursor = predecessor
	}
	s.parent, s.baseGeneration, s.writes, s.local = parent, generation, writes, local
	s.mutation++
	return nil
}

type StoredState struct {
	HistoryHead string          `json:"historyHead,omitempty"`
	Value       json.RawMessage `json:"value"`
	Format      string          `json:"format,omitempty"`
	History     []RecordChange  `json:"history"`
	Projection  *Projection     `json:"projection,omitempty"`
	Extraction  *Extraction     `json:"extraction,omitempty"`
}

func (s *Store) Rules() platform.RuleEngine { return s.rules }

func (s *Store) ArchivedCopy(typ, id string, archived bool) any {
	et := s.Type(typ)
	value := Copy(et.Info().Go, et.Rows().Get(id).Value.Interface())
	value.FieldByName("Archived").SetBool(archived)
	return value.Interface()
}

func (s *Store) DecodeRow(typ string, image json.RawMessage) (any, error) {
	value := reflect.New(s.Type(typ).Info().Go)
	err := json.Unmarshal(image, value.Interface())
	return value.Elem().Interface(), err
}

func (s *Store) RowImage(record string) json.RawMessage {
	typ, id, _ := strings.Cut(record, "/")
	image, _ := json.Marshal(s.Type(typ).Rows().Get(id).Value.Interface())
	return image
}

func (s *Store) LockedRow(typ, id string) (any, bool) {
	s.Lock()
	defer s.Unlock()
	et := s.Type(typ)
	if et == nil {
		return nil, false
	}
	row := et.Rows().Get(id)
	if row == nil {
		return nil, false
	}
	return row.Value.Interface(), true
}

func (s *Store) SetProjectionRows(typ string, entries []Entry[*Row]) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	et := s.types[typ]
	if et == nil || et.info.InFlight == "" || (et.rows.Len() == 0 && len(entries) == 0) {
		return nil
	}
	index, err := From(entries)
	if err != nil {
		return err
	}
	et.rows = MemoryRows(index).WithReads(typ, s.reads)
	et.indexes.Reset()
	s.LiveTouched(typ)
	s.changed(typ)
	s.generation++
	return nil
}

type cachedRowCount struct {
	generation uint64
	content    uint64
	applied    int64
	release    string
	count      int
}

func (s *Store) lookupRowCount(typ string) (*Store, cachedRowCount, int, bool, bool) {
	if s.current == nil || s.current.Backend() == nil {
		return nil, cachedRowCount{}, 0, false, false
	}
	applied := s.current.Applied()
	if applied <= 0 {
		return nil, cachedRowCount{}, 0, false, false
	}
	if v := s.current.View(); v != nil && v.Position() != applied {
		return nil, cachedRowCount{}, 0, false, false
	}
	cursor := s
	for cursor.parent != nil {
		if cursor.local[typ] {
			return nil, cachedRowCount{}, 0, false, false
		}
		cursor = cursor.parent
	}
	root := cursor
	want := cachedRowCount{
		generation: s.generation,
		content:    s.contents[typ],
		applied:    applied,
		release:    s.current.Release(),
	}
	root.countsMu.Lock()
	defer root.countsMu.Unlock()
	entry, found := root.rowCounts[typ]
	if found && entry.generation == want.generation && entry.content == want.content && entry.applied == want.applied && entry.release == want.release {
		return root, want, entry.count, true, true
	}
	return root, want, 0, false, true
}

func (root *Store) storeRowCount(typ string, key cachedRowCount, count int) {
	if root == nil {
		return
	}
	key.count = count
	root.countsMu.Lock()
	defer root.countsMu.Unlock()
	if root.rowCounts == nil {
		root.rowCounts = map[string]cachedRowCount{}
	}
	if existing, ok := root.rowCounts[typ]; ok && existing.applied > key.applied {
		return
	}
	if _, exists := root.rowCounts[typ]; !exists && len(root.rowCounts) >= 2048 {
		for k := range root.rowCounts {
			delete(root.rowCounts, k)
			break
		}
	}
	root.rowCounts[typ] = key
}

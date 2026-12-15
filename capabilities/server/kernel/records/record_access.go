package records

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"maps"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	ruleexpr "platformserver/expr"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
)

type ScopeDirectory interface {
	Units(party, structure string, day platform.Date) []string
	Below(units []string, structure string, day platform.Date) []string
	Holders(structure, unit, role string, day platform.Date) []string
	Related(element, stereotype string, outgoing bool, day platform.Date) []string
}

func signedInAs(directory ScopeDirectory, members []string, day platform.Date) []string {
	out := slices.Clone(members)
	if directory == nil {
		return out
	}
	for _, member := range members {
		for _, person := range directory.Related("member:"+member, "SignsInAs", true, day) {
			if !slices.Contains(out, person) {
				out = append(out, person)
			}
		}
	}
	return out
}

func FieldView(m platform.Member, source platform.RecordTypeInfo) (view platform.RecordTypeInfo, hidden []platform.FieldInfo) {
	roles := m.RolesIn(source.Type)
	readable := func(f platform.FieldInfo) bool {
		if !f.ReadableFor(m, roles) {
			return false
		}
		if f.AliasOf != "" {
			target, found := source.Field(f.AliasOf)
			return found && target.ReadableFor(m, roles)
		}
		return true
	}
	for _, f := range source.Fields {
		if !readable(f) {
			hidden = append(hidden, f)
		}
	}
	if len(hidden) == 0 {
		return source, nil
	}
	info := source
	info.Fields = slices.DeleteFunc(slices.Clone(info.Fields), func(f platform.FieldInfo) bool { return !readable(f) })
	info.LocalRules = maps.Clone(source.LocalRules)
	var visible func(platform.Expr) bool
	visible = func(expr platform.Expr) bool {
		if expr.Ref != "" {
			name, _, _ := strings.Cut(expr.Ref, ".")
			if name != "caller" && name != "input" && name != "item" && name != "id" {
				field, ok := source.Field(name)
				if !ok || !readable(field) {
					return false
				}
			}
		}
		for _, arg := range expr.Args {
			if !visible(arg) {
				return false
			}
		}
		return expr.In == nil || visible(*expr.In)
	}
	for name, expr := range info.LocalRules {
		field, ok := source.Field(name)
		if !ok || !readable(field) || !visible(expr) {
			delete(info.LocalRules, name)
		}
	}
	return info, hidden
}

func ScopePolicy(info platform.RecordTypeInfo, m platform.Member, directory ScopeDirectory, now time.Time, through func(reflect.Value) bool, engines ...platform.RuleEngine) (*RowFilter, *platform.Error) {
	roles, scope := m.RolesIn(info.Type), info.Scope
	text := ruleexpr.Type{Kind: "text"}
	deny := func() (*RowFilter, *platform.Error) {
		filter, err := CompilePolicy(info, boolLit(false), nil, engines...)
		if err != nil {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
		}
		return filter, nil
	}
	compiled := func(expr ruleexpr.Expr, attributes ...RowAttribute) (*RowFilter, *platform.Error) {
		filter, err := CompilePolicy(info, expr, attributes, engines...)
		if err != nil {
			return deny()
		}
		return filter, nil
	}
	if scope.Through != nil || scope.Share != nil {
		return compiled(ruleexpr.RefOf("boolean", "$through"), RowAttribute{Ref: "$through", Type: ruleexpr.Type{Kind: "boolean"}, Read: func(v reflect.Value) ruleexpr.Value { return ruleexpr.BoolValue(through(v)) }})
	}
	var participant []RowAttribute
	var participantExpr ruleexpr.Expr
	if scope.Participants != nil {
		participant = []RowAttribute{{Ref: "$participants", Type: ruleexpr.Type{Kind: "set", Element: &text}, Read: func(v reflect.Value) ruleexpr.Value {
			return ruleexpr.SetValue(scope.Participants(v.Interface()))
		}}}
		participantExpr = ruleexpr.Expr{Op: "in", Kind: "boolean", Args: []ruleexpr.Expr{textLit(m.ID), setRef("$participants")}}
	}
	if len(roles) == 0 {
		if scope.Participants == nil {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
		}
		return compiled(participantExpr, participant...)
	}
	base, restricted := scopeExpr(directory, m, info, roles, now)
	if !restricted {
		return nil, nil
	}
	attributes := append([]RowAttribute{createdBy}, participant...)
	if scope.Participants != nil {
		base = combine("or", base, participantExpr)
	}
	return compiled(base, attributes...)
}

var createdBy = RowAttribute{Ref: "$created.by", Type: ruleexpr.Type{Kind: "text"}, Read: func(v reflect.Value) ruleexpr.Value {
	return ruleexpr.TextValue("text", Header(v).Created.By)
}}

func scopeExpr(directory ScopeDirectory, m platform.Member, info platform.RecordTypeInfo, roles []string, now time.Time) (ruleexpr.Expr, bool) {
	if len(roles) > 1 {
		var parts []ruleexpr.Expr
		for _, role := range roles {
			part, restricted := scopeExpr(directory, m, info, []string{role}, now)
			if !restricted {
				return ruleexpr.Expr{}, false
			}
			parts = append(parts, part)
		}
		return combine("or", parts...), true
	}
	scope := info.Scope
	level := scope.LevelFor(roles, m.AuthorizationEngine())
	textField := func(name string) (ruleexpr.Expr, bool) {
		f, ok := info.Field(name)
		if !ok || !slices.Contains([]string{"text", "longtext", "choice", "reference", "member"}, f.Type) || f.AliasOf != "" || len(f.Index) == 0 {
			return ruleexpr.Expr{}, false
		}
		return ruleexpr.RefOf("text", name+"#text"), true
	}
	switch level {
	case platform.ScopeNone:
		return boolLit(false), true
	case platform.ScopeOwn:
		if scope.Owner == platform.OwnerCreated {
			return compare("=", ruleexpr.RefOf("text", createdBy.Ref), textLit(m.ID)), true
		}
		owner, ok := textField(scope.Owner)
		if !ok {
			return boolLit(false), true
		}
		parties := signedInAs(directory, []string{m.ID}, m.Today(now))
		if len(parties) == 1 {
			return compare("=", owner, textLit(m.ID)), true
		}
		items := make([]any, len(parties))
		for i, id := range parties {
			items[i] = id
		}
		return ruleexpr.Expr{Op: "in", Kind: "boolean", Args: []ruleexpr.Expr{owner, setLit("text", items)}}, true
	case platform.ScopeTeam:
		members := []string{m.ID}
		if directory != nil {
			day := m.Today(now)
			for _, unit := range directory.Units("member:"+m.ID, "", day) {
				for _, colleague := range directory.Holders("", unit, "", day) {
					if !slices.Contains(members, colleague) {
						members = append(members, colleague)
					}
				}
			}
		}
		members = signedInAs(directory, members, m.Today(now))
		owner := ruleexpr.RefOf("text", createdBy.Ref)
		if scope.Owner != platform.OwnerCreated {
			var ok bool
			owner, ok = textField(scope.Owner)
			if !ok {
				return boolLit(false), true
			}
		}
		items := make([]any, len(members))
		for i, id := range members {
			items[i] = id
		}
		var options []ruleexpr.Expr
		for chunk := range slices.Chunk(items, ruleexpr.MaxSet) {
			options = append(options, ruleexpr.Expr{Op: "in", Kind: "boolean", Args: []ruleexpr.Expr{owner, setLit("text", chunk)}})
		}
		return combine("or", options...), true
	case platform.ScopeUnit, platform.ScopeBelow:
		var units []string
		if directory != nil {
			structure := scope.Structure
			if level == platform.ScopeUnit {
				structure = ""
			}
			held, unbound := false, false
			space, _, hasDot := strings.Cut(info.Type, ".")
			for _, g := range m.Grants {
				if (g.App != info.App && (!hasDot || space == "" || g.App != space)) || !slices.Contains(roles, g.Role) {
					continue
				}
				held = true
				if g.Unit == "" {
					unbound = true
					continue
				}
				if level == platform.ScopeBelow && g.Structure != "" && g.Structure != scope.Structure {
					continue
				}
				units = append(units, directory.Below([]string{g.Unit}, structure, m.Today(now))...)
			}
			if !held || unbound {
				units = append(units, directory.Units("member:"+m.ID, structure, m.Today(now))...)
			}
		}
		unit, ok := textField(scope.Unit)
		if !ok || len(units) == 0 {
			return boolLit(false), true
		}
		items := make([]any, len(units))
		for i, u := range units {
			items[i] = u
		}
		var options []ruleexpr.Expr
		for chunk := range slices.Chunk(items, ruleexpr.MaxSet) {
			options = append(options, ruleexpr.Expr{Op: "in", Kind: "boolean", Args: []ruleexpr.Expr{unit, setLit("text", chunk)}})
		}
		return combine("or", options...), true
	}
	return ruleexpr.Expr{}, false
}

func Write(info platform.RecordTypeInfo, receipt *pb.ChangeRecord, prev *Row, v reflect.Value) (*Row, *platform.Error) {
	rec := Header(v)
	stamp := platform.Stamp{By: receipt.GetSubmission().GetPrincipalId(), At: receipt.GetRecordedTime().AsTime(), Change: receipt.GetChangeId()}
	change := RecordChange{Change: receipt.GetChangeId(), Schema: receipt.GetSubmission().GetSchema().GetName(), By: stamp.By, At: stamp.At, Fields: []FieldChange{}}
	rec.Changed, rec.Created, rec.Revision = stamp, stamp, 0
	target := receipt.GetSubmission().GetTarget()
	named := target.GetType() == info.Type && target.GetId() == rec.ID
	if l := info.Lifecycle; prev == nil && l != nil {
		if f, _ := info.Field(l.Field); v.FieldByIndex(f.Index).String() == "" {
			v.FieldByIndex(f.Index).SetString(l.Initial)
		}
	}
	if owner := info.Scope.Owner; prev == nil && owner != "" && owner != platform.OwnerCreated && !info.Scope.Assigned {
		if f, _ := info.Field(owner); f.Type != "reference" && v.FieldByIndex(f.Index).String() == "" {
			v.FieldByIndex(f.Index).SetString(stamp.By)
		}
	}
	if prev != nil {
		old := Header(prev.Value)
		rec.Created, rec.Revision = old.Created, old.Revision
		if old.Archived != rec.Archived {
			change.Fields = append(change.Fields, FieldChange{Field: "archived", Before: rowJSON(old.Archived), After: rowJSON(rec.Archived)})
		}
	}
	var origMap map[string]json.RawMessage
	if prev != nil && (len(prev.original) > 0 || (len(prev.sqlOriginal) > 0 && differentImage(prev.sqlOriginal, rowJSON(prev.Value.Interface())))) {
		if rawPrev, err := prev.Image(); err == nil {
			_ = json.Unmarshal(rawPrev, &origMap)
		}
	}
	knownFields := make(map[string]bool, len(info.Fields))
	var afterMap map[string]json.RawMessage
	if origMap != nil {
		_ = json.Unmarshal(rowJSON(v.Interface()), &afterMap)
	}
	for _, f := range info.Fields {
		knownFields[f.Name] = true
		after := rowJSON(v.FieldByIndex(f.Index).Interface())
		if origMap != nil {
			before, existed := origMap[f.Name]
			_, inAfter := afterMap[f.Name]
			if !existed {
				if inAfter {
					change.Fields = append(change.Fields, FieldChange{Field: f.Name, Before: nil, After: after})
				}
			} else if !inAfter {
				change.Fields = append(change.Fields, FieldChange{Field: f.Name, Before: before, After: nil})
			} else if differentImage(before, after) {
				change.Fields = append(change.Fields, FieldChange{Field: f.Name, Before: before, After: after})
			}
			continue
		}
		var before json.RawMessage
		if prev != nil {
			before = rowJSON(prev.Value.FieldByIndex(f.Index).Interface())
		}
		if string(before) != string(after) && !(prev == nil && v.FieldByIndex(f.Index).IsZero()) {
			change.Fields = append(change.Fields, FieldChange{Field: f.Name, Before: before, After: after})
		}
	}
	if origMap != nil {
		retired := make([]string, 0)
		for oldName := range origMap {
			if knownFields[oldName] || slices.Contains([]string{"id", "revision", "created", "changed", "archived", "versionPins"}, oldName) {
				continue
			}
			retired = append(retired, oldName)
		}
		slices.Sort(retired)
		for _, oldName := range retired {
			change.Fields = append(change.Fields, FieldChange{Field: oldName, Before: origMap[oldName], After: nil})
		}
	}
	if named {
		rec.Revision = receipt.GetRevision()
	}
	var projection *Projection
	var extraction *Extraction
	if prev != nil {
		extraction = prev.Extraction
		projection = CloneProjection(prev.Projection)
		if err := RefreshProjection(projection, v.Interface()); err != nil {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, err.Error())
		}
	}
	next := &Row{Value: v, Format: info.RecordFormat, Projection: projection, Extraction: extraction}
	if err := AppendRowHistory(next, prev, []RecordChange{change}); err != nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
	}
	return next, nil
}

const decodedRowMemory = 512

type decodedRowKey struct {
	typ, id, release, format string
	goType                   reflect.Type
}

type decodedRowEntry struct {
	raw json.RawMessage
	row *Row
}

type decodedRowCache struct {
	mu      sync.Mutex
	entries map[decodedRowKey]decodedRowEntry
}

type CurrentScope struct {
	ctx             context.Context
	backend         persistence.RuntimeState
	view            persistence.StateReadView
	lazy            *lazyStateRead
	tenant, release string
	applied         int64
	position        func() int64
	info            func(string) platform.RecordTypeInfo
	point           currentPoint
	priors          map[[2]string]persistence.StateCurrent
	decoded         *decodedRowCache
}

type currentPoint struct {
	typ, id string
	saved   bool
	row     persistence.StateCurrent
}

func (s *CurrentScope) ReusePoint(typ, id string) {
	s.point = currentPoint{typ: typ, id: id}
}

func NewCurrentScope(info func(string) platform.RecordTypeInfo) *CurrentScope {
	return &CurrentScope{info: info}
}
func (s *CurrentScope) Fork(info func(string) platform.RecordTypeInfo) *CurrentScope {
	copy := *s
	copy.info = info
	return &copy
}
func (s *CurrentScope) Configure(backend persistence.RuntimeState, tenant string, applied int64, position func() int64) {
	s.backend, s.tenant, s.applied, s.position = backend, tenant, applied, position
}
func (s *CurrentScope) Backend() persistence.RuntimeState { return s.backend }
func (s *CurrentScope) View() persistence.StateReadView   { return s.view }
func (s *CurrentScope) Bind(view persistence.StateReadView) {
	s.view, s.lazy, s.point, s.priors = view, nil, currentPoint{}, nil
	if view != nil {
		s.decoded = &decodedRowCache{entries: map[decodedRowKey]decodedRowEntry{}}
	} else {
		s.decoded = nil
	}
}
func (s *CurrentScope) Tenant() string                                           { return s.tenant }
func (s *CurrentScope) Applied() int64                                           { return s.applied }
func (s *CurrentScope) MarkApplied(position int64)                               { s.applied = position; s.priors = nil }
func (s *CurrentScope) SeedPriors(priors map[[2]string]persistence.StateCurrent) { s.priors = priors }
func (s *CurrentScope) Position() func() int64                                   { return s.position }
func (s *CurrentScope) Release() string                                          { return s.release }
func (s *CurrentScope) SelectRelease(release string)                             { s.release = release }
func (s *CurrentScope) Source(typ string, info *platform.RecordTypeInfo) RowSource {
	return &currentRows{store: s, typ: typ, info: info}
}

type currentRows struct {
	store *CurrentScope
	typ   string
	info  *platform.RecordTypeInfo
}

func (r *currentRows) view() persistence.StateReadView {
	if r.store.view == nil {
		panic("SQL record read has no consistent view")
	}
	return r.store.view
}

func (r *currentRows) Get(id string) *Row {
	if current, ok := r.store.priors[[2]string{r.typ, id}]; ok {
		return r.decode(id, current)
	}
	point := &r.store.point
	pinned := point.typ == r.typ && point.id == id
	if pinned && point.saved {
		return r.decode(id, point.row)
	}
	current, err := r.view().StateCurrent(r.store.Context(), r.store.tenant, r.typ, id)
	if err != nil {
		panic(fmt.Errorf("record %s/%s: %w", r.typ, id, err))
	}
	if pinned {
		point.row, point.saved = current, true
	}
	return r.decode(id, current)
}

func (r *currentRows) GetBatch(ids []string) map[string]*Row {
	current, err := r.view().StateCurrents(r.store.Context(), r.store.tenant, r.typ, ids)
	if err != nil {
		panic(fmt.Errorf("records %s: %w", r.typ, err))
	}
	out := make(map[string]*Row, len(current))
	for id, value := range current {
		out[id] = r.decode(id, value)
	}
	return out
}

func (r *currentRows) bindHistory(row *Row, id string, count int) {
	row.LoadHistory = func(after int) []RecordChange {
		list, err := r.view().StateHistory(r.store.Context(), r.store.tenant, r.typ, id, after, count)
		if err != nil {
			panic(fmt.Errorf("record history %s/%s: %w", r.typ, id, err))
		}
		out := make([]RecordChange, len(list))
		for i, raw := range list {
			if err := json.Unmarshal(raw, &out[i]); err != nil {
				panic(err)
			}
		}
		return out
	}
}

func cloneDecodedRow(info platform.RecordTypeInfo, template *Row) *Row {
	cloned := *template
	if template.Value.IsValid() && info.Go != nil {
		cloned.Value = Copy(info.Go, template.Value.Interface())
	}
	cloned.Projection = CloneProjection(template.Projection)
	return &cloned
}

func (r *currentRows) decode(id string, current persistence.StateCurrent) *Row {
	if len(current.Image) == 0 {
		return nil
	}
	info := r.store.info(r.typ)
	if r.info != nil {
		info = *r.info
	}
	cache := r.store.decoded
	key := decodedRowKey{typ: r.typ, id: id, release: r.store.release, format: info.RecordFormat, goType: info.Go}
	if cache != nil && r.info == nil {
		cache.mu.Lock()
		cached, ok := cache.entries[key]
		cache.mu.Unlock()
		if ok && cached.row.HistoryCount == current.HistoryCount && cached.row.HistoryHead == current.HistoryHead && bytes.Equal(cached.raw, current.Image) {
			row := cloneDecodedRow(info, cached.row)
			r.bindHistory(row, id, current.HistoryCount)
			return row
		}
	}
	var image Image
	if err := json.Unmarshal(current.Image, &image); err != nil {
		panic(err)
	}
	decoded, err := DecodeRowImage(info, image.Value, image.Projection, r.store.release, image.Format)
	if err != nil {
		panic(err)
	}
	value := reflect.New(info.Go).Elem()
	if err := json.Unmarshal(decoded, value.Addr().Interface()); err != nil {
		panic(err)
	}
	EmptyLists(value)
	if Header(value).ID != id {
		panic("SQL current record identity differs")
	}
	row := &Row{Value: value, Format: image.Format, HistoryCount: current.HistoryCount, HistoryHead: current.HistoryHead, Projection: image.Projection, Extraction: image.Extraction, sqlOriginal: image.Value}
	if cache != nil && r.info == nil {
		template := cloneDecodedRow(info, row)
		cache.mu.Lock()
		if len(cache.entries) >= decodedRowMemory {
			clear(cache.entries)
		}
		cache.entries[key] = decodedRowEntry{raw: bytes.Clone(current.Image), row: template}
		cache.mu.Unlock()
	}
	r.bindHistory(row, id, current.HistoryCount)
	return row
}

func (r *currentRows) Count(overlay Index[*Row]) (int, bool) {
	view := r.view()
	if view == nil {
		return 0, false
	}
	ctx, tenant := r.store.Context(), r.store.tenant
	n, err := view.StateCount(ctx, tenant, r.typ)
	if err != nil {
		panic(fmt.Errorf("record count %s: %w", r.typ, err))
	}
	if overlay.Len() == 0 {
		return n, true
	}
	ids := make([]string, 0, overlay.Len())
	for id := range overlay.All() {
		ids = append(ids, id)
	}
	for batch := range slices.Chunk(ids, 256) {
		found, err := r.view().StateCurrents(ctx, tenant, r.typ, batch)
		if err != nil {
			panic(fmt.Errorf("record count overlay %s: %w", r.typ, err))
		}
		for _, id := range batch {
			existed := len(found[id].Image) != 0
			exists := overlay.Get(id) != nil
			if exists && !existed {
				n++
			} else if !exists && existed {
				n--
			}
		}
	}
	return n, true
}

func (r *currentRows) IDs(after string, limit int) []string {
	ids, err := r.view().StateCandidates(r.store.Context(), r.store.tenant, r.typ, nil, after, limit, r.store.applied)
	if err != nil {
		panic(fmt.Errorf("record candidates: %w", err))
	}
	return ids
}

func (s *CurrentScope) Open(ctx context.Context) (persistence.StateReadView, error) {
	var views persistence.StateReadViews
	switch value := s.backend.(type) {
	case persistence.StateReadViews:
		views = value
	default:
		s.ctx = nil
		return nil, nil
	}
	view, err := views.BeginStateRead(ctx, s.tenant, s.applied)
	if err != nil {
		s.ctx = nil
		return nil, err
	}
	s.ctx = ctx
	s.Bind(view)
	return view, nil
}

func (s *CurrentScope) PrefetchSubmissions(app, typ string, ids, keys []string) error {
	view := s.view
	if s.lazy != nil {
		var err error
		view, err = s.lazy.ensure()
		if err != nil {
			return err
		}
	}
	return persistence.PrefetchSubmissions(s.Context(), view, s.tenant, app, typ, ids, keys)
}
func (s *CurrentScope) EnsureOpen() error {
	if s.lazy == nil {
		return nil
	}
	_, err := s.lazy.ensure()
	return err
}

func (s *CurrentScope) OpenLazy(ctx context.Context, onError func(error)) persistence.StateReadView {
	switch views := s.backend.(type) {
	case persistence.StateReadViews:
		view := &lazyStateRead{views: views, ctx: ctx, tenant: s.tenant, expected: s.applied, onError: onError}
		s.ctx = ctx
		s.Bind(view)
		s.lazy = view
		return view
	default:
		s.ctx = nil
		return nil
	}
}

func (s *CurrentScope) OpenAtLeast(ctx context.Context) (persistence.StateReadView, error) {
	switch views := s.backend.(type) {
	case persistence.DecisionStateReadViews:
		view, err := views.BeginStateReadAtLeast(ctx, s.tenant, s.applied)
		if err != nil {
			s.ctx = nil
			return nil, err
		}
		s.ctx = ctx
		s.applied = view.Position()
		s.Bind(view)
		return view, nil
	default:
		return s.Open(ctx)
	}
}
func (s *CurrentScope) Detach() persistence.StateReadView {
	view := s.view
	s.ctx = nil
	s.Bind(nil)
	return view
}
func (s *CurrentScope) Context() context.Context {
	if s.ctx != nil {
		return s.ctx
	}
	return context.Background()
}
func (s *CurrentScope) Reader() interface {
	StateCandidates(context.Context, string, string, []persistence.StateFilter, string, int, int64) ([]string, error)
} {
	if s.view != nil {
		return s.view
	}
	return s.backend
}

func VisitPlan(image IndexImage, lookup ImageLookup, plan Plan, visible func(reflect.Value) bool, writes iter.Seq[string], accept func(reflect.Value)) int {
	return VisitPlanWithVisibility(image, lookup, plan, VisibilityOf(visible), writes, accept)
}

func VisitPlanWithVisibility(image IndexImage, lookup ImageLookup, plan Plan, vis Visibility, writes iter.Seq[string], accept func(reflect.Value)) int {
	current := image.Current()
	matched := 0
	visit := func(r *Row) {
		if r == nil {
			return
		}
		v := r.Value
		if !plan.Match(v) {
			return
		}
		matched++
		if !vis.Unrestricted() && !vis.Match(v) {
			return
		}
		accept(v)
	}
	if ids, indexed := plan.candidates(image, lookup); indexed {
		if len(ids) == 1 {
			visit(image.Rows.Get(ids[0]))
			return matched
		}
		rows := image.Rows.GetBatch(ids)
		for _, id := range ids {
			visit(rows[id])
		}
	} else if image.Rows.Sourced() && current.Backend() != nil {
		image.Reads.ScanType(image.Info.Type)
		var filters []persistence.StateFilter
		if !image.RetainedProjection && len(image.Info.RecordImages) == 0 {
			filters = plan.Pushdown
		}
		if image.RetainedProjection {
			for _, filter := range plan.Pushdown {
				if len(filter.Path) == 2 && filter.Path[0] == "value" && filter.Path[1] == "id" {
					filters = append(filters, filter)
				}
			}
		}
		pending := map[string]bool{}
		for id := range image.Rows.Overlay().All() {
			pending[id] = true
		}
		for id := range writes {
			pending[id] = true
		}

		after := ""
		for {
			ids, readErr := current.Reader().StateCandidates(current.Context(), current.Tenant(), image.Info.Type, filters, after, 256, current.Applied())
			if readErr != nil {
				panic(fmt.Errorf("record candidates: %w", readErr))
			}
			rows := image.Rows.GetBatch(ids)
			for _, id := range ids {
				delete(pending, id)
				visit(rows[id])
			}
			if len(ids) < 256 {
				break
			}
			after = ids[len(ids)-1]
		}
		ids := slices.Collect(maps.Keys(pending))
		for _, row := range image.Rows.GetBatch(ids) {
			visit(row)
		}
	} else {
		image.Reads.ScanType(image.Info.Type)
		for _, r := range image.Rows.All() {
			visit(r)
		}
	}
	return matched
}

func HiddenAIFields(store *Store) map[string][]string {
	hidden := map[string][]string{}
	store.Lock()
	defer store.Unlock()
	for _, et := range store.Types() {
		for _, f := range et.Info().Fields {
			if f.AIInput != nil && !*f.AIInput {
				hidden[et.Info().Type] = append(hidden[et.Info().Type], f.Name)
			}
		}
	}
	return hidden
}

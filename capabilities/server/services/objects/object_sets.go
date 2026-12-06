package objects

import (
	"encoding/json"
	ruleexpr "platformserver/expr"
	"platformserver/kernel/records"
	"platformserver/platform"
	"reflect"
	"slices"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
)

type ObjectSetRequest struct {
	Set        platform.ObjectSet            `json:"set"`
	Sort       []string                      `json:"sort,omitempty"`
	Offset     int                           `json:"offset,omitempty"`
	Limit      int                           `json:"limit,omitempty"`
	Groups     []string                      `json:"groups,omitempty"`
	From       string                        `json:"from,omitempty"`
	To         string                        `json:"to,omitempty"`
	DateField  string                        `json:"dateField,omitempty"`
	Measures   []string                      `json:"measures,omitempty"`
	Window     *records.AggregateWindowQuery `json:"window,omitempty"`
	Histogram  *records.HistogramQuery       `json:"histogram,omitempty"`
	MaxRows    int                           `json:"maxRows,omitempty"`
	Collection *platform.RecordSetRef        `json:"collection,omitempty"`
	Format     bool                          `json:"format,omitempty"`
}

type ObjectSetCount struct {
	Count   int  `json:"count"`
	Partial bool `json:"partial,omitempty"`
}

type Window struct {
	SkipLive      bool
	Sort          []string
	Collation     string
	Offset, Limit int
	Bounded       bool
	Format        bool
	Match         func(reflect.Value) bool
	Project       func(platform.RecordTypeInfo, reflect.Value, any) any
}

const (
	objectSetStartLimit    = ruleexpr.MaxSet
	objectSetInterfaceRows = 200
	objectSetObjectRows    = 500
)

type typeRead struct {
	entity, view *records.Type
	hidden       []platform.FieldInfo
	visible      func(reflect.Value) bool
	visibility   records.Visibility
}

type interfaceRead struct {
	query platform.NamedQuery
	info  platform.RecordTypeInfo
	reads []*typeRead
}

type setCondition struct {
	field, op string
	value     any
}

type setNode struct {
	set      platform.ObjectSet
	object   string
	iface    string
	terms    []setCondition
	archived bool
	asOf     *platform.BusinessTime
	op       string
	operands []*setNode
}

type compiledSet struct {
	reads []*typeRead
	plans []records.Plan
}

type setRead struct {
	t         *Owner
	store     *records.Store
	c         platform.Caller
	now       time.Time
	bound     map[string]platform.NamedQuery
	aggregate bool
	types     map[string]*typeRead
	ifaces    map[string]*interfaceRead
}

func (t *Owner) newSetRead(store *records.Store, c platform.Caller, now time.Time, bound ...platform.NamedQuery) (*setRead, *platform.Error) {
	c.Member = t.authorizationMember(c.Member)
	if err := t.admits(c.Member); err != nil {
		return nil, err
	}
	r := &setRead{t: t, store: store, c: c, now: now, bound: map[string]platform.NamedQuery{}, types: map[string]*typeRead{}, ifaces: map[string]*interfaceRead{}}
	for _, q := range bound {
		r.bound[q.Interface] = q
	}
	return r, nil
}

func invalidSet(message string) *platform.Error {
	return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, message)
}

func (r *setRead) typeRead(name string) (*typeRead, *platform.Error) {
	if read, ok := r.types[name]; ok {
		return read, nil
	}
	r.store.Lock()
	et := r.store.Type(name)
	r.store.Unlock()
	if et == nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	visibility, err := r.t.visibilityForCallerIn(r.store, r.c, et, r.now)
	if err != nil {
		return nil, err
	}
	read := &typeRead{entity: et, visible: visibility.Func(), visibility: visibility}
	if r.aggregate {
		read.view = r.t.AggregateView(r.c.Member, et)
		_, read.hidden = ViewOf(r.c.Member, et)
	} else {
		read.view, read.hidden = ViewOf(r.c.Member, et)
	}
	r.types[name] = read
	return read, nil
}

func (r *setRead) interfaceRead(name string) (*interfaceRead, *platform.Error) {
	if read, ok := r.ifaces[name]; ok {
		return read, nil
	}
	declared, ok := r.bound[name]
	if !ok {
		bound, err := r.t.bindInterfaceQuery(platform.NamedQuery{Name: "lookup", Title: "Interface lookup", Interface: name})
		if err != nil {
			return nil, invalidSet(err.Error())
		}
		declared = bound
	}
	if err := declared.Check(); err != nil {
		return nil, invalidSet(err.Error())
	}
	if err := r.t.validateInterfaceQuery(declared); err != nil {
		return nil, invalidSet(err.Error())
	}
	read := &interfaceRead{query: declared, info: interfaceShapeInfo(declared)}
	for _, typ := range declared.Implementations {
		r.store.Lock()
		et := r.store.Type(typ)
		r.store.Unlock()
		if et == nil {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "A published query implementation is unavailable")
		}
		visibility, err := r.t.visibilityForCallerIn(r.store, r.c, et, r.now)
		if err != nil {
			if err.Code == pb.ErrorCode_ERROR_CODE_POLICY_DENIED {
				continue
			}
			return nil, err
		}
		view, hidden := ViewOf(r.c.Member, et)
		if declared.InterfaceShape.Implements(view.Info()) != nil {
			continue
		}
		common := view.Info()
		common.Fields = slices.DeleteFunc(slices.Clone(view.Info().Fields), func(field platform.FieldInfo) bool {
			return !slices.ContainsFunc(declared.InterfaceShape.Fields, func(c platform.InterfaceField) bool { return c.Name == field.Name })
		})
		read.reads = append(read.reads, &typeRead{entity: et, view: records.NewTypeView(common, view.Rows(), view.RetainedProjection()), hidden: hidden, visible: visibility.Func(), visibility: visibility})
	}
	r.ifaces[name] = read
	return read, nil
}

func interfaceShapeInfo(q platform.NamedQuery) platform.RecordTypeInfo {
	info := platform.RecordTypeInfo{}
	for _, f := range q.InterfaceShape.Fields {
		info.Fields = append(info.Fields, platform.FieldInfo{Name: f.Name, Type: f.Type})
	}
	return info
}

func (r *setRead) prepare(s platform.ObjectSet, archived bool, asOf *platform.BusinessTime) (*setNode, *platform.Error) {
	n := &setNode{set: s, archived: archived || s.Archived, asOf: asOf}
	if s.AsOf != nil {
		n.asOf = s.AsOf
	}
	if len(s.IDs) > 0 {
		n.terms = append(n.terms, setCondition{"id", "in", s.IDs})
	}
	op, operands := s.Operation()
	switch {
	case s.Object != "":
		n.object = s.Object
		if _, err := r.typeRead(n.object); err != nil {
			return nil, err
		}
	case s.Interface != "":
		n.iface = s.Interface
		read, err := r.interfaceRead(n.iface)
		if err != nil {
			return nil, err
		}
		if s.Domain != nil {
			if _, err := records.CompileDomain(read.info, s.Domain, r.c.Rules()); err != nil {
				return nil, invalidSet(err.Error())
			}
		}
	case s.Around != nil:
		target, terms, err := r.around(*s.Around)
		if err != nil {
			return nil, err
		}
		n.object, n.terms = target, append(n.terms, terms...)
		if _, err := r.typeRead(n.object); err != nil {
			return nil, err
		}
	case operands != nil:
		n.op = op
		for _, operand := range operands {
			child, err := r.prepare(operand, n.archived, n.asOf)
			if err != nil {
				return nil, err
			}
			if len(n.operands) > 0 && (child.object != n.operands[0].object || child.iface != n.operands[0].iface) {
				return nil, invalidSet("Set operation operands must share one element type")
			}
			n.operands = append(n.operands, child)
		}
		n.object, n.iface = n.operands[0].object, n.operands[0].iface
	default:
		return nil, invalidSet("An object set needs a base")
	}
	return n, nil
}

func explicitIDs(s platform.ObjectSet) ([]string, bool) {
	if s.Object == "" || len(s.IDs) == 0 || s.Filter != nil || len(s.Domain) > 0 || s.Search != "" || s.AsOf != nil {
		return nil, false
	}
	return s.IDs, true
}

func (r *setRead) around(a platform.SearchAround) (string, []setCondition, *platform.Error) {
	t, m := r.t, r.c.Member
	notFound := platform.Refuse(pb.ErrorCode_ERROR_CODE_NOT_FOUND, "Link type or start record is unavailable")
	if a.Link.Ref.Kind != platform.AssetLinkType || a.Link.SourceVersion == "" || a.Direction != "forward" && a.Direction != "reverse" {
		return "", nil, invalidSet("A link traversal needs a version, direction and start record")
	}
	if r.store != t.BaseStore {
		return "", nil, invalidSet("Link traversal is unavailable in a staged read")
	}
	link := t.visibleLink(m, a.Link)
	if link == nil {
		return "", nil, notFound
	}
	start, target := link.Parent.Name, link.Child.Name
	if a.Direction == "reverse" {
		start, target = target, start
	}
	from := a.From
	if from.Object == "" && from.Interface == "" && from.Around == nil && len(from.IDs) > 0 && len(from.Union)+len(from.Intersect)+len(from.Subtract) == 0 {
		from.Object = start
	}
	explicit, strict := explicitIDs(from)
	strict = strict && from.Object == start
	var ids []string
	var parents []string
	if strict {
		ids = slices.Clone(explicit)
	} else {
		node, err := r.prepare(from, false, nil)
		if err != nil {
			return "", nil, err
		}
		if node.object != start {
			return "", nil, invalidSet("Link start object does not match its direction")
		}
		rows, read, err := r.startRows(node)
		if err != nil {
			return "", nil, err
		}
		via, hasVia := read.view.Info().Field(link.Via)
		for _, row := range rows {
			ids = append(ids, records.Header(row).ID)
			if a.Direction == "reverse" && link.Storage != "edge" && hasVia {
				if parent := row.FieldByIndex(via.Index).String(); parent != "" {
					parents = append(parents, parent)
				}
			}
		}
	}
	slices.Sort(ids)
	ids = append([]string{}, slices.Compact(ids)...)
	if link.Storage == "edge" {
		caller := t.caller(m, link.Child.App)
		var targets []string
		for _, id := range ids {
			found, _, err := t.ownedRelationTargets(r.store, caller, *link, a.Direction, id, r.now)
			if err != nil {
				return "", nil, err
			}
			targets = append(targets, found...)
		}
		slices.Sort(targets)
		return target, []setCondition{{"id", "in", append([]string{}, slices.Compact(targets)...)}}, nil
	}
	if a.Direction == "forward" {
		if strict {
			for _, id := range ids {
				if _, err := t.recordOf(m, link.Parent.Name, id, r.now); err != nil {
					return "", nil, notFound
				}
			}
		}
		if len(ids) == 1 {
			return target, []setCondition{{link.Via, "=", ids[0]}}, nil
		}
		return target, []setCondition{{link.Via, "in", ids}}, nil
	}
	if strict {
		for _, id := range ids {
			view, err := t.recordOf(m, link.Child.Name, id, r.now)
			if err != nil {
				return "", nil, notFound
			}
			var fields map[string]json.RawMessage
			var parent string
			if json.Unmarshal(platform.Raw(view.Record), &fields) != nil {
				return "", nil, notFound
			}
			if len(fields[link.Via]) > 0 && json.Unmarshal(fields[link.Via], &parent) != nil {
				return "", nil, notFound
			}
			if parent != "" {
				if _, err := t.recordOf(m, link.Parent.Name, parent, r.now); err != nil {
					return "", nil, notFound
				}
				parents = append(parents, parent)
			}
		}
	}
	slices.Sort(parents)
	parents = append([]string{}, slices.Compact(parents)...)
	if len(parents) == 1 {
		return target, []setCondition{{"id", "=", parents[0]}}, nil
	}
	return target, []setCondition{{"id", "in", parents}}, nil
}

func (r *setRead) startRows(node *setNode) ([]reflect.Value, *typeRead, *platform.Error) {
	read := r.types[node.object]
	r.store.Lock()
	defer r.store.Unlock()
	cs, err := r.compile(node)
	if err != nil {
		return nil, nil, err
	}
	var rows []reflect.Value
	r.store.VisitPlanWithVisibility(cs.reads[0].view, cs.plans[0], cs.reads[0].visibility, func(v reflect.Value) { rows = append(rows, v) })
	if len(rows) > objectSetStartLimit {
		return nil, nil, invalidSet("Search around starts from too many records")
	}
	return rows, read, nil
}

func (r *setRead) leaf(n *setNode, read *typeRead) (records.Plan, *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	info := read.view.Info()
	var parts []ruleexpr.Expr
	for _, term := range n.terms {
		expr, err := records.ConditionExpr(info, term.field, term.op, term.value)
		if err != nil {
			return records.Plan{}, invalid
		}
		parts = append(parts, expr)
	}
	if len(n.set.Domain) > 0 {
		expr, err := records.DomainToExpr(info, n.set.Domain)
		if err != nil {
			return records.Plan{}, invalid
		}
		parts = append(parts, expr)
	}
	if n.set.Filter != nil {
		filter := *n.set.Filter
		var bind func(*ruleexpr.Expr) *platform.Error
		bind = func(expr *ruleexpr.Expr) *platform.Error {
			if expr.Ref != "" {
				if value, ok := n.set.Parameters[expr.Ref]; ok {
					if value.Kind != expr.Kind {
						return invalidSet("Object set parameter type differs")
					}
					raw := value.Data
					if value.Status == "null" {
						raw = json.RawMessage("null")
					}
					literal := &ruleexpr.Literal{Value: raw}
					if value.Kind == "set" {
						literal.Element = "text"
					}
					*expr = ruleexpr.Expr{Kind: value.Kind, Lit: literal}
				} else if len(expr.Ref) >= len("root.") && expr.Ref[:len("root.")] == "root." {
					return invalidSet("Object set root parameter is missing")
				}
			}
			expr.Args = slices.Clone(expr.Args)
			for i := range expr.Args {
				if err := bind(&expr.Args[i]); err != nil {
					return err
				}
			}
			if expr.In != nil {
				in := *expr.In
				expr.In = &in
				return bind(expr.In)
			}
			return nil
		}
		if err := bind(&filter); err != nil {
			return records.Plan{}, err
		}
		parts = append(parts, filter)
	}
	plan, err := records.CompilePlan(info, records.AllOf(parts...), n.set.Search, r.c.Rules())
	if err != nil {
		return records.Plan{}, invalid
	}
	return plan, nil
}

func (r *setRead) compile(n *setNode) (compiledSet, *platform.Error) {
	var reads []*typeRead
	if n.iface != "" {
		reads = r.ifaces[n.iface].reads
	} else {
		reads = []*typeRead{r.types[n.object]}
	}
	out := compiledSet{reads: reads, plans: make([]records.Plan, len(reads))}
	if n.op == "" {
		for i, read := range reads {
			plan, err := r.leaf(n, read)
			if err != nil {
				return compiledSet{}, err
			}
			query := businessQuery(read.entity.Info(), platform.Query{BusinessTime: n.asOf}, r.c.Member, r.now)
			effective, refusal := r.store.EffectivePredicate(read.view, query)
			if refusal != nil {
				return compiledSet{}, refusal
			}
			out.plans[i] = plan.Scoped(n.archived, effective)
		}
		return out, nil
	}
	operands := make([]compiledSet, len(n.operands))
	for i, operand := range n.operands {
		compiled, err := r.compile(operand)
		if err != nil {
			return compiledSet{}, err
		}
		operands[i] = compiled
	}
	narrowed := len(n.terms) > 0 || len(n.set.Domain) > 0 || n.set.Filter != nil || n.set.Search != ""
	for i, read := range reads {
		plans := make([]records.Plan, len(operands))
		for j := range operands {
			plans[j] = operands[j].plans[i]
		}
		switch n.op {
		case "union":
			out.plans[i] = records.Union(plans...)
		case "intersect":
			out.plans[i] = records.Intersect(plans...)
		default:
			out.plans[i] = records.Subtract(plans[0], plans[1:]...)
		}
		if narrowed {
			plan, err := r.leaf(n, read)
			if err != nil {
				return compiledSet{}, err
			}
			out.plans[i] = records.Intersect(plan, out.plans[i])
		}
	}
	return out, nil
}

func (r *setRead) narrowRecord(read *typeRead, w *Narrower, value reflect.Value) any {
	record := records.Mask(read.entity.Info(), value, read.hidden)
	if read.entity.Info().HasReadSources() || len(read.entity.Info().VersionPins) > 0 {
		narrowed, _ := w.Derive(read.entity, reflect.ValueOf(record))
		record = narrowed.Interface()
	}
	return record
}

func (t *Owner) LoadObjectSet(store *records.Store, c platform.Caller, set platform.ObjectSet, w Window, now time.Time, bound ...platform.NamedQuery) (RecordPage, string, *platform.Error) {
	r, err := t.newSetRead(store, c, now, bound...)
	if err != nil {
		return RecordPage{}, "", err
	}
	node, err := r.prepare(set, false, nil)
	if err != nil {
		return RecordPage{}, "", err
	}
	if node.iface != "" {
		page, err := r.loadInterface(node, w)
		return page, "", err
	}
	page, err := r.loadObjects(node, w)
	if err == nil && !w.SkipLive && w.Project == nil && (len(r.types[node.object].entity.Info().LiveRules) > 0 || r.types[node.object].entity.Info().Ledger != nil) {
		for i, row := range page.Records {
			projected, restricted := t.projectLive(store, r.c, node.object, row, now)
			page.Records[i] = projected
			if len(restricted) > 0 {
				if page.LiveRestricted == nil {
					page.LiveRestricted = map[string][]string{}
				}
				page.LiveRestricted[reflect.Indirect(reflect.ValueOf(row)).Field(0).Interface().(platform.Record).ID] = restricted
			}
		}
	}
	return page, node.object, err
}

func (r *setRead) loadObjects(node *setNode, w Window) (RecordPage, *platform.Error) {
	t, m, store := r.t, r.c.Member, r.store
	read := r.types[node.object]
	if w.Bounded && (w.Limit < 1 || w.Limit > objectSetObjectRows) {
		w.Limit = objectSetObjectRows
	}
	store.Lock()
	defer store.Unlock()
	order, problem := records.CompileOrder(read.view.Info(), w.Sort)
	order = order.Collate(w.Collation)
	if problem != nil {
		return RecordPage{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	cs, err := r.compile(node)
	if err != nil {
		return RecordPage{}, err
	}
	plan := cs.plans[0]
	if w.Match != nil {
		base := plan.Match
		plan.AllRows, plan.Pushable, plan.Exact = false, false, nil
		plan.Match = func(value reflect.Value) bool { return base(value) && w.Match(value) }
	}
	page, total, matched := store.FindWindow(read.view, plan, read.visibility, order, w.Offset, w.Limit)
	out := RecordPage{Records: make([]any, len(page)), Total: total, Partial: matched > total}
	ids := make([]string, 0, len(page))
	narrower := t.narrowerIn(store, m, r.now, true)
	var formatChecked map[string]bool
	for i, v := range page {
		record := r.narrowRecord(read, narrower, v)
		if w.Project != nil {
			record = w.Project(read.entity.Info(), v, record)
		}
		out.Records[i] = record
		ids = append(ids, records.Header(v).ID)
		if w.Format {
			if formats := t.recordFormats(store, r.c, read.entity, records.Header(v).ID, out.Records[i], r.now, true, &formatChecked); len(formats) > 0 {
				if out.Formats == nil {
					out.Formats = map[string]map[string]platform.FieldFormat{}
				}
				out.Formats[ids[i]] = formats
			}
		}
	}
	t.readPersonal(m, read.view, ids, r.now)
	return out, nil
}

type interfaceRow struct {
	read  *typeRead
	value reflect.Value
	keys  []any
}

func (r *setRead) loadInterface(node *setNode, w Window) (RecordPage, *platform.Error) {
	t, m, store := r.t, r.c.Member, r.store
	if w.Offset < 0 || w.Limit < 0 {
		return RecordPage{}, invalidSet("offset and limit are non-negative")
	}
	if w.Limit == 0 || w.Limit > objectSetInterfaceRows {
		w.Limit = objectSetInterfaceRows
	}
	declared := r.ifaces[node.iface]
	shape := declared.query.InterfaceShape
	if len(w.Sort) > 4 {
		return RecordPage{}, invalidSet("query has an invalid identity or budget")
	}
	if _, problem := records.CompileOrder(declared.info, w.Sort); problem != nil {
		return RecordPage{}, invalidSet(problem.Error())
	}
	store.Lock()
	defer store.Unlock()
	cs, err := r.compile(node)
	if err != nil {
		return RecordPage{}, err
	}
	var rows []interfaceRow
	var order records.SortOrder
	for i, read := range cs.reads {
		var problem error
		order, problem = records.CompileOrder(read.view.Info(), w.Sort)
		order = order.Collate(w.Collation)
		if problem != nil {
			return RecordPage{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		store.VisitPlanWithVisibility(read.view, cs.plans[i], read.visibility, func(value reflect.Value) {
			rows = append(rows, interfaceRow{read: read, value: value, keys: append(order.Keys(value), read.entity.Info().Type)})
		})
	}
	slices.SortFunc(rows, func(a, b interfaceRow) int { return order.Compare(a.keys, b.keys) })
	out := RecordPage{Records: []any{}, Total: len(rows)}
	start := min(w.Offset, len(rows))
	end := min(start+w.Limit, len(rows))
	for _, row := range rows[start:end] {
		value := reflect.ValueOf(records.Mask(row.read.entity.Info(), row.value, row.read.hidden))
		if row.read.entity.Info().HasReadSources() {
			value, _ = t.narrowerIn(store, m, r.now, true).Derive(row.read.entity, value)
		}
		rec := records.Header(row.value)
		fields := map[string]any{"id": rec.ID, "revision": rec.Revision, "created": rec.Created, "changed": rec.Changed}
		for _, common := range shape.Fields {
			f, _ := row.read.entity.Info().Field(common.Name)
			fields[f.Name] = value.FieldByIndex(f.Index).Interface()
		}
		out.Records = append(out.Records, InterfaceRecord{Type: row.read.entity.Info().Type, ID: rec.ID, Record: fields})
		t.readPersonal(m, row.read.view, []string{rec.ID}, r.now)
	}
	return out, nil
}

func (t *Owner) CountObjectSet(store *records.Store, c platform.Caller, set platform.ObjectSet, now time.Time) (ObjectSetCount, *platform.Error) {
	r, err := t.newSetRead(store, c, now)
	if err != nil {
		return ObjectSetCount{}, err
	}
	node, err := r.prepare(set, false, nil)
	if err != nil {
		return ObjectSetCount{}, err
	}
	store.Lock()
	defer store.Unlock()
	cs, err := r.compile(node)
	if err != nil {
		return ObjectSetCount{}, err
	}
	var out ObjectSetCount
	matched := 0
	for i, read := range cs.reads {
		c, m := store.CountPlan(read.view, cs.plans[i], read.visibility)
		out.Count += c
		matched += m
	}
	out.Partial = matched > out.Count
	return out, nil
}

func (t *Owner) AggregateObjectSet(m platform.Member, req ObjectSetRequest, now time.Time) (records.Aggregate, *platform.Error) {
	c := t.caller(m, "")
	r, err := t.newSetRead(t.Store, c, now)
	if err != nil {
		return records.Aggregate{}, err
	}
	m = r.c.Member
	if len(req.Groups) > 2 {
		return records.Aggregate{}, invalidSet("Aggregate accepts at most two group keys")
	}
	if req.From != "" || req.To != "" {
		for _, d := range []string{req.From, req.To} {
			if d != "" {
				if _, err := time.Parse(time.DateOnly, d); err != nil {
					return records.Aggregate{}, invalidSet("Invalid period date")
				}
			}
		}
		if req.From != "" && req.To != "" && req.From > req.To {
			return records.Aggregate{}, invalidSet("Period start follows end")
		}
		if req.Collection != nil {
			return records.Aggregate{}, invalidSet("Period requires an object set")
		}
		if req.Set.Object != "" {
			info, ok := t.entity(req.Set.Object)
			if ok && info.BalanceOf == "" {
				field := req.DateField
				if field == "" {
					field = "on"
				}
				date, known := info.Field(field)
				if !known || date.Type != "date" || date.Provenance == "live" {
					return records.Aggregate{}, invalidSet("Period needs a readable date field")
				}
				var terms []any
				if len(req.Set.Domain) > 0 {
					if json.Unmarshal(req.Set.Domain, &terms) != nil {
						return records.Aggregate{}, invalidSet("Invalid period domain")
					}
				}
				if req.From != "" {
					terms = append(terms, []any{field, ">=", req.From})
				}
				if req.To != "" {
					terms = append(terms, []any{field, "<=", req.To})
				}
				req.Set.Domain = platform.Raw(terms)
			}
		} else {
			return records.Aggregate{}, invalidSet("Period needs a direct object")
		}
	}
	options := records.AggregateQuery{Window: req.Window, Histogram: req.Histogram, MaxRows: req.MaxRows, Groups: req.Groups, Measures: req.Measures}
	if req.Collection != nil {
		return r.aggregateCollection(req, options)
	}
	r.aggregate = true
	node, err := r.prepare(req.Set, false, nil)
	if err != nil {
		return records.Aggregate{}, err
	}
	if node.iface != "" {
		return records.Aggregate{}, invalidSet("An aggregate reads one object type")
	}
	read := r.types[node.object]
	s := t.Store
	s.Lock()
	defer s.Unlock()
	cs, err := r.compile(node)
	if err != nil {
		return records.Aggregate{}, err
	}
	var rows []reflect.Value
	matched := s.VisitPlan(read.view, cs.plans[0], read.visibility.Func(), func(v reflect.Value) { rows = append(rows, v) })
	shown := len(rows)
	if len(read.hidden) > 0 || read.entity.Info().HasReadSources() || len(read.entity.Info().VersionPins) > 0 {
		narrower := t.narrowerIn(s, m, r.now, true)
		for i, v := range rows {
			rows[i] = records.Copy(read.entity.Info().Go, r.narrowRecord(read, narrower, v))
		}
	}
	view, _ := ViewOf(m, read.entity)
	var out records.Aggregate
	var refusal *platform.Error
	if view.Info().BalanceOf != "" && (req.From != "" || req.To != "") {
		if len(read.hidden) > 0 {
			return records.Aggregate{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "A ledger period requires readable balance keys and measures")
		}
		out, refusal = s.AggregateLedgerPeriod(view, options, rows, req.From, req.To)
	} else {
		out, refusal = s.Aggregate(view, options, rows, node.op != "")
	}
	if refusal == nil && options.Window == nil && options.Histogram == nil {
		out.Partial = matched != shown
	}
	return out, refusal
}

func (t *Owner) VisitRawSet(store *records.Store, c platform.Caller, set platform.ObjectSet, now time.Time, visit func(reflect.Value)) *platform.Error {
	reader, err := t.newSetRead(store, c, now)
	if err != nil {
		return err
	}
	node, err := reader.prepare(set, false, nil)
	if err != nil {
		return err
	}
	store.Lock()
	defer store.Unlock()
	read := reader.types[node.object]
	raw := *read
	raw.view, raw.hidden, raw.visible = read.entity, nil, nil
	reader.types[node.object] = &raw
	compiled, err := reader.compile(node)
	reader.types[node.object] = read
	if err != nil {
		return err
	}
	store.VisitPlan(raw.entity, compiled.plans[0], nil, visit)
	return nil
}

func (r *setRead) aggregateCollection(req ObjectSetRequest, options records.AggregateQuery) (records.Aggregate, *platform.Error) {
	t, m := r.t, r.c.Member
	set := req.Set
	typ := set.Object
	if options.Window != nil || options.Histogram != nil || typ == "" || set.IDs != nil || set.Filter != nil || len(set.Domain) > 0 || set.Search != "" || set.Archived {
		return records.Aggregate{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A declared collection cannot be combined with another selection")
	}
	root, ok := t.entity(req.Collection.Object)
	if !ok {
		return records.Aggregate{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_NOT_FOUND, "Collection owner is unavailable")
	}
	caller := t.caller(m, root.App)
	page, err := caller.ReadRecordSet(root.Type, req.Collection.ID, req.Collection.Name, r.now)
	if err != nil {
		return records.Aggregate{}, err
	}
	if page.Object != typ {
		return records.Aggregate{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Collection element differs from aggregate object")
	}
	t.Store.Lock()
	defer t.Store.Unlock()
	et := t.Store.Type(typ)
	if et == nil {
		return records.Aggregate{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_NOT_FOUND, "Collection object is unavailable")
	}
	view, _ := ViewOf(m, et)
	rows := make([]reflect.Value, len(page.Records))
	for i, raw := range page.Records {
		value := reflect.New(et.Info().Go).Elem()
		if json.Unmarshal(raw, value.Addr().Interface()) != nil {
			return records.Aggregate{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Collection row is invalid")
		}
		rows[i] = value
	}
	out, refusal := t.Store.Aggregate(view, options, rows, false)
	out.Partial = page.Partial
	return out, refusal
}

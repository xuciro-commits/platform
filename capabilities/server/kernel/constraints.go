package kernel

import (
	"encoding/json"
	"errors"
	ruleprotocol "platformserver/kernel/protocol"
	"reflect"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/records"
	"platformserver/platform"
)

type ConstraintWrite struct {
	Caller platform.Caller
	Before *records.Row
}

type ConstraintCheck struct {
	Records     *records.Store
	At          time.Time
	Writes      map[string]ConstraintWrite
	Definitions []platform.Definition
	RuleQuery   func(app, name string, version int) (platform.NamedQuery, int, bool)
	Binding     func(platform.AssetBinding) (*platform.Definition, bool)
	Trace       func(platform.DecisionTrace)
}

func constraintLocked(info platform.RecordTypeInfo, before *records.Row) bool {
	if before == nil || info.Lifecycle == nil {
		return false
	}
	life := info.Lifecycle
	field, _ := info.Field(life.Field)
	if before.Value.FieldByIndex(field.Index).String() != life.Initial {
		return true
	}
	for _, change := range before.RecordHistory() {
		for _, changed := range change.Fields {
			if changed.Field != life.Field {
				continue
			}
			for _, raw := range []json.RawMessage{changed.Before, changed.After} {
				var state string
				if json.Unmarshal(raw, &state) == nil && state != "" && state != life.Initial {
					return true
				}
			}
		}
	}
	return false
}

func (k ConstraintCheck) lookup(typ string) (platform.RecordTypeInfo, bool) {
	k.Records.Lock()
	defer k.Records.Unlock()
	et := k.Records.Type(typ)
	if et == nil {
		return platform.RecordTypeInfo{}, false
	}
	return ruleprotocol.ConstraintEntity(et.Info()), true
}

func (k ConstraintCheck) check(c platform.Caller, info platform.RecordTypeInfo, rule platform.Constraint, after *records.Row, before *records.Row) (refusal *platform.Error) {
	if k.Trace != nil {
		defer func() {
			event := platform.DecisionTrace{Kind: "constraint", Name: rule.Name, Type: info.Type, ID: records.Header(after.Value).ID, Operation: rule.Kind}
			if refusal != nil {
				event.Refusal = refusal.Message
			}
			k.Trace(event)
		}()
	}
	values := records.ConstraintValues(info, after.Value)
	fail := func(reason string) *platform.Error {
		visible := map[string]json.RawMessage{}
		read, readErr := c.ReadRecord(info.Type, records.Header(after.Value).ID, k.At)
		var readable map[string]json.RawMessage
		if readErr == nil {
			_ = json.Unmarshal(read, &readable)
		}
		for _, name := range rule.Fields {
			field, ok := ruleprotocol.ConstraintEntity(info).Field(name)
			if ok && field.ReadableFor(c.Member, c.RolesIn(info.Type), c.Rules()) && readErr == nil {
				raw := platform.Raw(values[name])
				if len(raw) <= 4096 && string(raw) == string(readable[name]) {
					visible[name] = raw
				}
			}
		}
		return c.RefuseConstraint(rule, info.Type+"/"+records.Header(after.Value).ID, visible, reason)
	}
	evaluate := func(subject map[string]any) (bool, *platform.Error) {
		spec := ruleprotocol.ConstraintSpec(info, rule)
		lookup := func(typ string) (platform.RecordTypeInfo, bool) {
			other, ok := k.lookup(typ)
			return other, ok && other.App == info.App
		}
		schema, err := ruleprotocol.RuleSchema(*rule.Expr, spec, lookup, c.Rules())
		if err != nil {
			return false, fail("definition_unavailable")
		}
		context, err := ruleprotocol.RuleContext(c, *rule.Expr, spec, lookup, subject, nil, k.At)
		if err != nil {
			return false, fail("input_unavailable")
		}
		program, err := c.Rules().CompileExpr(*rule.Expr, schema)
		if err != nil {
			return false, fail("definition_unavailable")
		}
		result, err := program.Eval(context)
		if err != nil {
			var issue *platform.ExprIssue
			if errors.As(err, &issue) {
				return false, fail(issue.Code)
			}
			return false, fail("input_unavailable")
		}
		return string(result.Value.Data) == "true", nil
	}
	switch rule.Kind {
	case "required":
		if life := info.Lifecycle; life != nil && values[life.Field] == life.Initial {
			return nil
		}
		for _, name := range rule.Fields {
			if records.ConstraintEmpty(values[name]) {
				return fail("required")
			}
		}
	case "unique":
		if rule.Scope != "" && rule.Scope != "tenant" {
			path, err := ruleprotocol.ConstraintScopePath(info, rule.Scope)
			if err != nil {
				return fail("scope_unavailable")
			}
			if _, _, err := c.ReadRecordPath(info.Type, records.Header(after.Value).ID, path, k.At); err != nil {
				return fail("scope_unavailable")
			}
		}
		ok, err := k.Records.UniqueConstraint(info, rule, after.Value)
		if err != nil {
			return fail("scope_unavailable")
		}
		if !ok {
			return fail("unique")
		}
	case "immutable":
		locked := constraintLocked(info, before)
		if before != nil && rule.Expr != nil {
			var err *platform.Error
			locked, err = evaluate(records.ConstraintValues(info, before.Value))
			if err != nil {
				return err
			}
		}
		if locked {
			old := records.ConstraintValues(info, before.Value)
			for _, field := range rule.Fields {
				if string(platform.Raw(old[field])) != string(platform.Raw(values[field])) {
					return fail("immutable")
				}
			}
		}
	default:
		if rule.Expr == nil {
			return fail("definition_unavailable")
		}
		matched, err := evaluate(values)
		if err != nil {
			return err
		}
		if !matched {
			return fail(rule.Kind)
		}
	}
	return nil
}

func (k ConstraintCheck) Record(c platform.Caller, info platform.RecordTypeInfo, after, before *records.Row) *platform.Error {
	if after != nil && records.Header(after.Value).Archived {
		return nil
	}
	for _, rule := range info.Constraints {
		if rule.Level == "txn" {
			continue
		}
		if err := k.check(c, info, rule, after, before); err != nil {
			return err
		}
	}
	return nil
}

func (k ConstraintCheck) Final() *platform.Error {
	if err := k.versionPins(); err != nil {
		return err
	}
	if err := k.ownedRelations(); err != nil {
		return err
	}
	refs := make([]string, 0, len(k.Writes))
	for ref := range k.Writes {
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	for _, et := range k.Records.SortedTypes() {
		info := et.Info()
		if len(info.Constraints) == 0 {
			continue
		}
		plans := make([]constraintReadPlan, len(info.Constraints))
		ruleDepends := make([]bool, len(info.Constraints))
		scanAll := false
		for i, rule := range info.Constraints {
			plans[i] = k.readPlan(info, rule)
			if info.Ledger == nil && !(!plans[i].unknown && (plans[i].local || rule.Kind == "unique" && rule.Reads == nil)) && k.ruleMayDependOnWrites(info, rule, plans[i], refs) {
				ruleDepends[i] = true
				scanAll = true
			}
		}
		var ids []string
		var loaded map[string]*records.Row
		if !scanAll {
			var candidates records.Index[bool]
			for _, ref := range refs {
				typ, id, _ := strings.Cut(ref, "/")
				if typ == info.Type && et.Rows().Get(id) != nil {
					candidates.Set(id, true)
				}
				for i, rule := range info.Constraints {
					if rule.Kind == "unique" && rule.Scope != "" && rule.Scope != "tenant" && (plans[i].unknown || k.mayDependOnType(info, rule, plans[i], typ)) {
						for dependent := range records.ScopeDependents(k.Records.IndexImage, info, rule, typ, id).All() {
							candidates.Set(dependent, true)
						}
					}
				}
			}
			for id := range candidates.All() {
				ids = append(ids, id)
			}
		} else {
			loaded = map[string]*records.Row{}
			for id, row := range et.Rows().All() {
				ids = append(ids, id)
				loaded[id] = row
			}
		}
		rowOf := func(id string) *records.Row {
			if row, ok := loaded[id]; ok {
				return row
			}
			return et.Rows().Get(id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			ref := info.Type + "/" + id
			var row *records.Row
			ensureRow := func() *records.Row {
				if row == nil {
					row = rowOf(id)
				}
				return row
			}
			if r := ensureRow(); r == nil || records.Header(r.Value).Archived {
				continue
			}
			for i, rule := range info.Constraints {
				write, touched := k.Writes[ref]
				if !touched {
					if info.Ledger != nil {
						continue
					}
					if !ruleDepends[i] && !(rule.Kind == "unique" && rule.Reads == nil && rule.Scope != "" && rule.Scope != "tenant") {
						continue
					}
					for _, source := range refs {
						candidate := k.Writes[source]
						typ, _, _ := strings.Cut(source, "/")
						if candidate.Caller.App == info.App && k.mayDependOnType(info, rule, plans[i], typ) && k.depends(info, rule, plans[i], ensureRow(), source, candidate.Before) {
							write, touched = candidate, true
							write.Before = ensureRow()
							break
						}
					}
				}
				if !touched {
					continue
				}
				if err := k.check(write.Caller, info, rule, ensureRow(), write.Before); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (k ConstraintCheck) pathMayReachType(info platform.RecordTypeInfo, path []string, typ string) bool {
	currentInfo := info
	for i, name := range path {
		field, ok := currentInfo.Field(name)
		if !ok {
			return true
		}
		if field.Type != "reference" {
			return i < len(path)-1
		}
		if field.Ref == "" || field.Ref == typ {
			return true
		}
		target := k.Records.Type(field.Ref)
		if target == nil {
			return true
		}
		currentInfo = target.Info()
	}
	return false
}

func (k ConstraintCheck) mayDependOnType(info platform.RecordTypeInfo, rule platform.Constraint, plan constraintReadPlan, typ string) bool {
	if typ == ruleprotocol.OwnedRelationType(info.App) && rule.Reads != nil {
		return true
	}
	if rule.Reads != nil {
		for _, set := range rule.Reads.Collections {
			if set.Set != "" {
				index := slices.IndexFunc(info.Sets, func(declaration platform.RecordSet) bool { return declaration.Name == set.Set })
				if index < 0 {
					return true
				}
				declaration := info.Sets[index]
				if typ == declaration.Object || typ == ruleprotocol.OwnedRelationType(info.App) {
					return true
				}
				continue
			}
			if set.Object == typ {
				return true
			}
			if set.Of != "" && set.Of != "$subject" && k.pathMayReachType(info, strings.Split(set.Of, "."), typ) {
				return true
			}
		}
	}
	if plan.unknown {
		return true
	}
	for _, path := range plan.paths[""] {
		if k.pathMayReachType(info, path, typ) {
			return true
		}
	}
	for collection, itemPaths := range plan.paths {
		if collection == "" || rule.Reads == nil {
			continue
		}
		set := rule.Reads.Collections[collection]
		if set.Set != "" {
			index := slices.IndexFunc(info.Sets, func(declaration platform.RecordSet) bool { return declaration.Name == set.Set })
			if index < 0 {
				return true
			}
			targetType := set.Object
			if targetType == "" {
				targetType = info.Sets[index].Object
			}
			et := k.Records.Type(targetType)
			if et == nil {
				return true
			}
			for _, path := range itemPaths {
				if k.pathMayReachType(et.Info(), path, typ) {
					return true
				}
			}
			continue
		}
		q, _, ok := k.RuleQuery(set.App, set.Query, set.Version)
		et := k.Records.Type(set.Object)
		if !ok || et == nil {
			return true
		}
		if set.Of == "$subject" {
			if _, ok := et.Info().Field(q.By); !ok {
				return true
			}
		}
		for _, path := range itemPaths {
			if k.pathMayReachType(et.Info(), path, typ) {
				return true
			}
		}
	}
	return false
}

func (k ConstraintCheck) ruleMayDependOnWrites(info platform.RecordTypeInfo, rule platform.Constraint, plan constraintReadPlan, refs []string) bool {
	for _, source := range refs {
		if k.Writes[source].Caller.App != info.App {
			continue
		}
		typ, _, _ := strings.Cut(source, "/")
		if k.mayDependOnType(info, rule, plan, typ) {
			return true
		}
	}
	return false
}

func (k ConstraintCheck) depends(info platform.RecordTypeInfo, rule platform.Constraint, plan constraintReadPlan, root *records.Row, changed string, old *records.Row) bool {
	typ, id, _ := strings.Cut(changed, "/")
	rootID := records.Header(root.Value).ID
	if rule.Reads != nil {
		for _, set := range rule.Reads.Collections {
			if set.Set != "" {
				index := slices.IndexFunc(info.Sets, func(declaration platform.RecordSet) bool { return declaration.Name == set.Set })
				if index < 0 {
					return true
				}
				declaration := info.Sets[index]
				if (typ == declaration.Object || typ == ruleprotocol.OwnedRelationType(info.App)) && k.setDepends(info, root, declaration, typ, id, old) {
					return true
				}
				continue
			}
			if set.Object != typ {
				continue
			}
			if set.Of != "$subject" {
				return true
			}
			q, _, ok := k.RuleQuery(set.App, set.Query, set.Version)
			if !ok {
				return true
			}
			et := k.Records.Type(typ)
			if et == nil {
				return true
			}
			field, ok := et.Info().Field(q.By)
			if !ok {
				return true
			}
			for _, candidate := range []*records.Row{et.Rows().Get(id), old} {
				if candidate != nil && candidate.Value.FieldByIndex(field.Index).String() == rootID {
					return true
				}
			}
		}
	}
	if plan.unknown {
		return true
	}
	paths := plan.paths
	follows := func(root *records.Row, info platform.RecordTypeInfo, path []string) bool {
		current, currentInfo := root, info
		for _, name := range path {
			field, ok := currentInfo.Field(name)
			if !ok || field.Type != "reference" {
				break
			}
			targetID := current.Value.FieldByIndex(field.Index).String()
			if field.Ref == typ && targetID == id {
				return true
			}
			target := k.Records.Type(field.Ref)
			if target == nil || target.Rows().Get(targetID) == nil {
				break
			}
			current, currentInfo = target.Rows().Get(targetID), target.Info()
		}
		return false
	}
	for _, path := range paths[""] {
		if follows(root, info, path) {
			return true
		}
	}
	for collection, itemPaths := range paths {
		if collection == "" || rule.Reads == nil {
			continue
		}
		set := rule.Reads.Collections[collection]
		if set.Set != "" {
			index := slices.IndexFunc(info.Sets, func(declaration platform.RecordSet) bool { return declaration.Name == set.Set })
			et := k.Records.Type(set.Object)
			if index < 0 || et == nil {
				return true
			}
			for itemID, item := range et.Rows().All() {
				if !k.setDepends(info, root, info.Sets[index], et.Info().Type, itemID, nil) {
					continue
				}
				for _, path := range itemPaths {
					if follows(item, et.Info(), path) {
						return true
					}
				}
			}
			continue
		}
		q, _, ok := k.RuleQuery(set.App, set.Query, set.Version)
		et := k.Records.Type(set.Object)
		if !ok || et == nil {
			return true
		}
		candidates, err := k.Records.MatchingQuery(et, platform.Query{Domain: q.Domain}, nil)
		if err != nil {
			return true
		}
		for _, value := range candidates {
			if set.Of == "$subject" {
				field, ok := et.Info().Field(q.By)
				if !ok {
					return true
				}
				if value.FieldByIndex(field.Index).String() != rootID {
					continue
				}
			}
			for _, path := range itemPaths {
				if follows(&records.Row{Value: value}, et.Info(), path) {
					return true
				}
			}
		}
	}
	return false
}

type constraintReadPlan struct {
	paths          map[string][][]string
	local, unknown bool
}

func (k ConstraintCheck) readPlan(info platform.RecordTypeInfo, rule platform.Constraint) constraintReadPlan {
	plan := constraintReadPlan{paths: map[string][][]string{}, local: rule.Reads == nil}
	paths := plan.paths
	if rule.Kind == "unique" && rule.Scope != "" && rule.Scope != "tenant" {
		plan.local = false
		if path, err := ruleprotocol.ConstraintScopePath(info, rule.Scope); err != nil {
			plan.unknown = true
		} else {
			paths[""] = append(paths[""], path)
		}
	}
	var visit func(platform.Expr, string)
	visit = func(expr platform.Expr, collection string) {
		if expr.Op == "path" || expr.Agg != nil || expr.Window != nil {
			plan.local = false
		}
		if expr.Agg != nil {
			collection = expr.Agg.Source
			if len(expr.Agg.Field) > 1 {
				paths[collection] = append(paths[collection], expr.Agg.Field)
			}
		}
		if expr.Op == "path" && len(expr.Args) == 1 {
			ref := expr.Args[0].Ref
			if strings.HasPrefix(ref, "item.") {
				paths[collection] = append(paths[collection], append([]string{strings.TrimPrefix(ref, "item.")}, expr.Path...))
			} else {
				paths[""] = append(paths[""], append([]string{ref}, expr.Path...))
			}
		}
		for _, child := range expr.Args {
			visit(child, collection)
		}
		if expr.In != nil {
			visit(*expr.In, collection)
		}
	}
	if rule.Expr != nil {
		visit(*rule.Expr, "")
	}
	if rule.Reads != nil {
		for name, binding := range rule.Reads.Collections {
			if binding.Set == "" {
				continue
			}
			index := slices.IndexFunc(info.Sets, func(set platform.RecordSet) bool { return set.Name == binding.Set })
			if index < 0 {
				plan.unknown = true
				return plan
			}
			set := info.Sets[index]
			var capture func(platform.Expr)
			capture = func(expr platform.Expr) {
				if expr.Op == "path" && len(expr.Args) == 1 {
					paths[name] = append(paths[name], append([]string{expr.Args[0].Ref}, expr.Path...))
				}
				for _, child := range expr.Args {
					capture(child)
				}
			}
			for _, predicate := range set.Where {
				lowered, err := records.LowerRecordSetPredicate(set, predicate, k.lookup)
				if err != nil {
					plan.unknown = true
					return plan
				}
				capture(lowered)
			}
			for _, order := range set.Order {
				capture(order.Expr)
			}
		}
	}
	return plan
}

func (k ConstraintCheck) setDepends(info platform.RecordTypeInfo, root *records.Row, set platform.RecordSet, typ, id string, old *records.Row) bool {
	if typ != set.Object && (set.Binding == nil || set.Binding.Ref.Kind != platform.AssetLinkType) {
		return false
	}
	rootID := records.Header(root.Value).ID
	rootRef := info.Type + "/" + rootID
	matchField := func(field platform.FieldInfo) bool {
		et := k.Records.Type(typ)
		if et == nil {
			return true
		}
		for _, candidate := range []*records.Row{et.Rows().Get(id), old} {
			if candidate != nil && candidate.Value.FieldByIndex(field.Index).String() == rootID {
				return true
			}
		}
		return false
	}
	if set.Binding != nil {
		definition, ok := k.Binding(*set.Binding)
		if !ok {
			return true
		}
		if query := definition.Query; query != nil {
			if typ != set.Object {
				return false
			}
			if query.By == "" {
				return true
			}
			et := k.Records.Type(typ)
			if et == nil {
				return true
			}
			field, ok := et.Info().Field(query.By)
			return !ok || matchField(field)
		}
		link := definition.LinkType
		if link == nil {
			return true
		}
		if link.Storage == "edge" {
			et := k.Records.Type(ruleprotocol.OwnedRelationType(info.App))
			if et == nil {
				return true
			}
			candidates := []*records.Row{}
			if typ == et.Info().Type {
				candidates = append(candidates, et.Rows().Get(id), old)
			} else {
				for _, edge := range et.Rows().All() {
					candidates = append(candidates, edge)
				}
				for ref, write := range k.Writes {
					if strings.HasPrefix(ref, et.Info().Type+"/") {
						candidates = append(candidates, write.Before)
					}
				}
			}
			for _, edge := range candidates {
				if edge == nil {
					continue
				}
				var value struct{ Binding, Parent, Child string }
				_ = json.Unmarshal(platform.Raw(edge.Value.Interface()), &value)
				if value.Binding != link.Name {
					continue
				}
				from, to := value.Parent, value.Child
				if set.Direction == "reverse" {
					from, to = to, from
				}
				if from == rootRef && (typ == et.Info().Type || to == typ+"/"+id) {
					return true
				}
			}
			return false
		}
		if typ != set.Object {
			return false
		}
		if set.Direction == "reverse" {
			field, ok := info.Field(link.Via)
			return !ok || root.Value.FieldByIndex(field.Index).String() == id
		}
		et := k.Records.Type(typ)
		if et == nil {
			return true
		}
		field, ok := et.Info().Field(link.Via)
		return !ok || matchField(field)
	}
	if set.Direction == "reference" {
		field, ok := info.Field(set.From)
		return !ok || root.Value.FieldByIndex(field.Index).String() == id
	}
	et := k.Records.Type(typ)
	if et == nil {
		return true
	}
	for _, field := range et.Info().Fields {
		if field.Inverse == set.From && field.Ref == info.Type {
			return matchField(field)
		}
	}
	return true
}

func (k ConstraintCheck) versionPins() *platform.Error {
	if len(k.Writes) == 0 {
		return nil
	}
	writtenTypes := map[string]bool{}
	for ref := range k.Writes {
		typ, _, _ := strings.Cut(ref, "/")
		writtenTypes[typ] = true
	}
	relevantVersioned := map[string]*records.Type{}
	for _, et := range k.Records.Types() {
		info := et.Info()
		if info.Versioning == nil {
			continue
		}
		if writtenTypes[info.Type] {
			relevantVersioned[info.Type] = et
			continue
		}
		for _, set := range info.Sets {
			if writtenTypes[set.Object] || (set.Binding != nil && set.Binding.Ref.Kind == platform.AssetLinkType && writtenTypes[ruleprotocol.OwnedRelationType(info.App)]) {
				relevantVersioned[info.Type] = et
				break
			}
		}
	}
	if len(relevantVersioned) == 0 {
		return nil
	}
	parent := k.Records.Parent()
	if parent == nil {
		parent = k.Records
	}
	pinned := map[string]bool{}
	for _, et := range parent.Types() {
		info := et.Info()
		if len(info.VersionPins) == 0 {
			continue
		}
		for _, current := range et.Rows().All() {
			for _, pin := range records.Header(current.Value).VersionPins {
				srcType, _, _ := strings.Cut(pin.Source, "/")
				if relevantVersioned[srcType] != nil {
					pinned[pin.Source] = true
				}
			}
		}
	}
	if len(pinned) == 0 {
		return nil
	}
	refs := make([]string, 0, len(k.Writes))
	for ref := range k.Writes {
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	pinnedRefs := make([]string, 0, len(pinned))
	for rootRef := range pinned {
		pinnedRefs = append(pinnedRefs, rootRef)
	}
	slices.Sort(pinnedRefs)
	for _, rootRef := range pinnedRefs {
		srcType, id, _ := strings.Cut(rootRef, "/")
		et := relevantVersioned[srcType]
		if et == nil {
			continue
		}
		current := et.Rows().Get(id)
		if current == nil {
			continue
		}
		if write, touched := k.Writes[rootRef]; touched && write.Before != nil {
			for _, field := range et.Info().Fields {
				if field.Name == et.Info().Versioning.ValidUntil {
					continue
				}
				if !reflect.DeepEqual(current.Value.FieldByIndex(field.Index).Interface(), write.Before.Value.FieldByIndex(field.Index).Interface()) {
					return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Pinned business version content is retained; create another version")
				}
			}
		}
		for _, ref := range refs {
			if ref == rootRef {
				continue
			}
			write := k.Writes[ref]
			typ, changed, _ := strings.Cut(ref, "/")
			for _, set := range et.Info().Sets {
				if k.setDepends(et.Info(), current, set, typ, changed, write.Before) {
					return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A pinned business version's declared records are retained; create another version")
				}
			}
		}
	}
	return nil
}

func (k ConstraintCheck) ownedRelations() *platform.Error {
	if len(k.Writes) == 0 {
		return nil
	}
	writtenTypes := map[string]bool{}
	for ref := range k.Writes {
		typ, _, _ := strings.Cut(ref, "/")
		writtenTypes[typ] = true
	}
	for _, definition := range k.Definitions {
		link := definition.LinkType
		if link == nil || link.Storage != "edge" {
			continue
		}
		if !writtenTypes[ruleprotocol.OwnedRelationType(link.Child.App)] && !writtenTypes[link.Parent.Name] && !writtenTypes[link.Child.Name] {
			continue
		}
		violations, err := records.RelationViolations(k.Records, *link)
		if err != nil {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, err.Error())
		}
		for _, violation := range violations {
			ref := ruleprotocol.OwnedRelationType(link.Child.App) + "/" + violation.ID
			if violation.Reason == "required" {
				ref = violation.Child
			}
			write, changed := k.Writes[ref]
			if !changed && violation.Reason == "required" {
				for edgeRef, candidate := range k.Writes {
					if !strings.HasPrefix(edgeRef, ruleprotocol.OwnedRelationType(link.Child.App)+"/") {
						continue
					}
					id := strings.TrimPrefix(edgeRef, ruleprotocol.OwnedRelationType(link.Child.App)+"/")
					et := k.Records.Type(ruleprotocol.OwnedRelationType(link.Child.App))
					for _, row := range []*records.Row{candidate.Before, et.Rows().Get(id)} {
						image := records.ReadRelation(row)
						if image.Binding == link.Name && image.Child == violation.Child {
							write, changed = candidate, true
							break
						}
					}
					if changed {
						break
					}
				}
			}
			if !changed {
				for _, endpoint := range []string{violation.Parent, violation.Child} {
					if prior, ok := k.Writes[endpoint]; ok {
						write, changed = prior, true
						break
					}
				}
			}
			if changed {
				rule := platform.Constraint{Name: "relation." + link.Name, Kind: "cardinality", Fields: []string{"archived"}, Message: "Relationship cardinality or archive policy failed.", Translations: map[string]string{"zh-CN": "关系基数或归档策略不允许这次变更。"}}
				return write.Caller.RefuseConstraint(rule, ref, nil, violation.Reason)
			}
		}
	}
	return nil
}

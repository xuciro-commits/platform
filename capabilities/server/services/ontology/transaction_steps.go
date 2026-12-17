package ontology

import (
	"fmt"
	ruleprotocol "platformserver/kernel/protocol"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"platformserver/platform"
	"platformserver/services/resources/publication"
)

func checkRefusalDeclarations(ctx TransactionContext, object Object, action Action, declarations []platform.Refusal, scope platform.RuleReadSpec, row string, lookup func(string) (platform.RecordTypeInfo, bool), engines ...platform.RuleEngine) error {
	if len(declarations) > 16 {
		return fmt.Errorf("transaction refusals exceed their limit")
	}
	codes := map[string]bool{}
	for _, declaration := range declarations {
		if declaration.When == nil || declaration.When.Kind != "boolean" || !businessRefusalCode(declaration.Code) || codes[declaration.Code] || strings.TrimSpace(declaration.Message) == "" || len(declaration.Message) > 512 || len(declaration.Translations) != 1 || strings.TrimSpace(declaration.Translations["zh-CN"]) == "" || len(declaration.Translations["zh-CN"]) > 512 {
			return fmt.Errorf("refusal needs a unique stable code, boolean rule and English/Chinese reason")
		}
		codes[declaration.Code] = true
		if declaration.Escalation != nil {
			if err := declaration.Escalation.Check(); err != nil {
				return err
			}
			if declaration.Escalation.ReviewerRole != ctx.BuilderRole && !slices.ContainsFunc(object.Access, func(access Access) bool { return access.Role == declaration.Escalation.ReviewerRole }) {
				return fmt.Errorf("Refusal escalation reviewer role must be declared on the original object")
			}
		}
		if _, err := ruleprotocol.RuleSchema(*declaration.When, scope, lookup, engines...); err != nil {
			return err
		}
		switch declaration.Level {
		case "block":
			if declaration.Record != nil || declaration.Route != nil {
				return fmt.Errorf("blocked refusals cannot leave business writes or choose a route")
			}
		case "flag":
			if declaration.Record == nil || declaration.Route != nil {
				return fmt.Errorf("flagged refusals must declare their visible business record")
			}
		case "route":
			if declaration.Route == nil {
				return fmt.Errorf("routed refusals must declare their target transaction")
			}
			target := *declaration.Route
			if target.Type != scope.Object || target.ID != "$subject" || target.Via != "" || !publication.ValidName(target.Action) || target.Action == action.Name {
				return fmt.Errorf("refusal route needs another declared transaction on its subject")
			}
			index := slices.IndexFunc(object.Actions, func(candidate Action) bool { return candidate.Name == target.Action })
			if index < 0 || object.Actions[index].Transaction == nil || object.Actions[index].Approval != nil || object.Actions[index].Adoption != nil {
				return fmt.Errorf("refusal route target must be an ordinary declared transaction")
			}
			alternative := object.Actions[index]
			created, related := false, false
			WalkTxnSteps(alternative.Transaction.Steps, func(step platform.TxnStep) {
				if step.Kind != "create" {
					return
				}
				created = true
				info, ok := lookup(step.Target.Type)
				if !ok {
					return
				}
				for _, assignment := range step.Changes {
					field, ok := info.Field(assignment.Field)
					if ok && field.Type == "reference" && field.Ref == scope.Object && (assignment.From == "$subject" || assignment.Expr != nil && assignment.Expr.Ref == "input.$subject") {
						related = true
					}
				}
			})
			if created && !related {
				return fmt.Errorf("refusal route created records must declare their original subject relationship")
			}
			for _, input := range alternative.Inputs {
				if !slices.ContainsFunc(action.Inputs, func(source Input) bool {
					return source.Name == input.Name && source.Type == input.Type && source.Ref == input.Ref
				}) {
					return fmt.Errorf("refusal route target inputs must come from the original action")
				}
			}
			for _, state := range action.From {
				if !slices.Contains(alternative.From, state) {
					return fmt.Errorf("refusal route target must accept the original source states")
				}
			}
		default:
			return fmt.Errorf("refusal level must be block, flag or route")
		}
		if record := declaration.Record; record != nil {
			if record.Kind != "create" || !publication.ValidName(record.Name) || record.Target.ID != "" || record.Target.Via != "" || record.Target.Action != "" || record.Target.Type == scope.Object || record.When != nil || record.Link != nil || record.ForEach != nil || record.Sequence != nil || len(record.Refusals) != 0 || len(record.Changes) == 0 {
				return fmt.Errorf("refusal records must be an unconditional create on a distinct object")
			}
			info, ok := lookup(record.Target.Type)
			if !ok || info.App != ctx.App || platform.OwnerOfType(record.Target.Type) != ctx.App {
				return fmt.Errorf("refusal record must belong to its transaction authority")
			}
			if targetDomain := AuthorityDomainOf(record.Target.Type, info); targetDomain != object.EffectiveAuthorityDomain() {
				return fmt.Errorf("refusal record %s belongs to authority domain %q, not %q", record.Target.Type, targetDomain, object.EffectiveAuthorityDomain())
			}
			if !ctx.Saved(record.Target.Type) {
				return fmt.Errorf("refusal record needs a saved builder object with explicit transaction numbering")
			}
			seen, linked := map[string]bool{}, false
			recordScope := scope
			if declaration.Level == "route" {
				recordScope.Inputs = map[string]platform.ExprType{}
				for name, input := range scope.Inputs {
					if !strings.HasPrefix(name, "step.") && !strings.HasPrefix(name, "row.") {
						recordScope.Inputs[name] = input
					}
				}
			}
			for _, assignment := range record.Changes {
				field, ok := info.Field(assignment.Field)
				if !ok || field.ReadOnly || seen[field.Name] {
					return fmt.Errorf("refusal record needs distinct writable fields")
				}
				seen[field.Name] = true
				expr, err := AssignmentExpr(field.Type, assignment, recordScope)
				if err != nil {
					return err
				}
				if _, err := ruleprotocol.RuleSchema(expr, recordScope, lookup, engines...); err != nil {
					return err
				}
				linked = linked || field.Type == "reference" && field.Ref == scope.Object && expr.Kind == "reference" && expr.Ref == "input.$subject"
			}
			if !linked {
				return fmt.Errorf("refusal record must declare a reference to its original subject using $subject")
			}
		}
	}
	return nil
}

func businessRefusalCode(code string) bool {
	if len(code) == 0 || len(code) > 64 || !unicode.IsLetter(rune(code[0])) {
		return false
	}
	for _, char := range code {
		if !unicode.IsLetter(char) && !unicode.IsDigit(char) && char != '_' && char != '-' && char != '.' {
			return false
		}
	}
	return true
}

func checkRefusalCycles(object Object) error {
	graph := map[string][]string{}
	for _, action := range object.Actions {
		if action.Transaction == nil {
			continue
		}
		add := func(declarations []platform.Refusal) {
			for _, declaration := range declarations {
				if declaration.Route != nil {
					graph[action.Name] = append(graph[action.Name], declaration.Route.Action)
				}
			}
		}
		add(action.Transaction.Refusals)
		var walk func([]platform.TxnStep, int) error
		walk = func(steps []platform.TxnStep, depth int) error {
			if depth > 1 {
				return fmt.Errorf("transaction refusal traversal cannot contain nested iteration")
			}
			for _, step := range steps {
				add(step.Refusals)
				if step.ForEach != nil {
					if err := walk(step.ForEach.Steps, depth+1); err != nil {
						return err
					}
				}
			}
			return nil
		}
		if err := walk(action.Transaction.Steps, 0); err != nil {
			return err
		}
	}
	visiting, visited := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(name string) error {
		if visiting[name] {
			return fmt.Errorf("refusal routes cannot form a cycle")
		}
		if visited[name] {
			return nil
		}
		visiting[name] = true
		for _, target := range graph[name] {
			if err := visit(target); err != nil {
				return err
			}
		}
		delete(visiting, name)
		visited[name] = true
		return nil
	}
	for name := range graph {
		if err := visit(name); err != nil {
			return err
		}
	}
	return nil
}

func checkTxnIntervals(ctx TransactionContext, subjectDomain string, step platform.TxnStep, scope platform.RuleReadSpec, lookup func(string) (platform.RecordTypeInfo, bool)) error {
	p := step.Intervals
	if p == nil || (platform.AssetRef{App: ctx.App, Kind: platform.AssetObservation, Name: p.Source}).Check() != nil || !publication.ValidName(p.Set) || step.Target != (platform.TxnRef{}) {
		return fmt.Errorf("Interval projection needs its logical source and original collection")
	}
	subject, found := lookup(scope.Object)
	if !found {
		return fmt.Errorf("Interval projection subject is unavailable")
	}
	var collection *platform.RecordSet
	for i := range subject.Sets {
		if subject.Sets[i].Name == p.Set {
			collection = &subject.Sets[i]
			break
		}
	}
	if collection == nil || len(collection.Order) == 0 || collection.Object == scope.Object {
		return fmt.Errorf("Interval projection needs a complete ordered collection of another owned object")
	}
	output, found := lookup(collection.Object)
	if !found || output.App != ctx.App || (subjectDomain != "" && AuthorityDomainOf(collection.Object, output) != subjectDomain) {
		return fmt.Errorf("Interval projection output must belong to its authority domain")
	}
	fields := IntervalFields(p.Fields)
	if len(fields) != 11 {
		return fmt.Errorf("Interval projection fields must be distinct")
	}
	for name, kind := range fields {
		field, found := output.Field(name)
		if name == "" || !found || field.ReadOnly || field.Type != kind || kind == "reference" && field.Ref != scope.Object {
			return fmt.Errorf("Interval projection field %q needs a writable %s of its subject", name, kind)
		}
	}
	link, err := ctx.Link(p.Predecessors)
	if err != nil {
		return err
	}
	if link.Storage != "edge" || link.Parent.Name != output.Type || link.Child.Name != output.Type || link.Cardinality != "many-to-many" {
		return fmt.Errorf("Interval predecessors need the output object's owned many-to-many relation")
	}
	return nil
}

func checkTypedTxnStep(ctx TransactionContext, subjectDomain string, step platform.TxnStep, scope platform.RuleReadSpec, lookup func(string) (platform.RecordTypeInfo, bool), engines ...platform.RuleEngine) error {
	check := func(expr *platform.Expr, kinds ...string) error {
		if expr == nil {
			return nil
		}
		if len(kinds) > 0 && !slices.Contains(kinds, expr.Kind) {
			return fmt.Errorf("Transaction expression has an incompatible result type")
		}
		_, err := ruleprotocol.RuleSchema(*expr, scope, lookup, engines...)
		return err
	}
	parameters := func(sets []platform.TxnSet) error {
		seen := map[string]bool{}
		for _, set := range sets {
			if !publication.ValidName(set.Field) || seen[set.Field] {
				return fmt.Errorf("Transaction parameters need distinct names")
			}
			seen[set.Field] = true
			expr, err := DispatchParameter(set, scope)
			if err != nil {
				return err
			}
			if err = check(&expr); err != nil {
				return err
			}
		}
		return nil
	}
	switch step.Kind {
	case "intervals":
		return checkTxnIntervals(ctx, subjectDomain, step, scope, lookup)
	case "propagate":
		return checkTxnPropagate(ctx, subjectDomain, step, scope, lookup, engines...)
	case "post":
		p := step.Post
		if p == nil || step.Target.ID != "" || step.Target.Via != "" {
			return fmt.Errorf("Post steps need their owner's balance or ledger object")
		}
		if p.ReverseBy != "" {
			if len(p.Legs) > 0 || len(p.Match) > 0 || p.Field != "" || p.Amount.Kind != "" || p.Subtract || p.Floor || len(p.Conserve) > 0 {
				return fmt.Errorf("Ledger group reversal post steps cannot mix leg or single-balance fields")
			}
			if p.On != nil {
				if err := check(p.On, "date"); err != nil {
					return err
				}
			}
			info, found := lookup(step.Target.Type)
			if !found || info.App != ctx.App || platform.OwnerOfType(info.Type) != ctx.App || info.Ledger == nil {
				return fmt.Errorf("Ledger group reversal requires an owned ledger object")
			}
			if targetDomain := AuthorityDomainOf(step.Target.Type, info); subjectDomain != "" && targetDomain != subjectDomain {
				return fmt.Errorf("Ledger group reversal cannot cross authority domain %q -> %q", subjectDomain, targetDomain)
			}
			if step.Target.Type != scope.Object && !ctx.Saved(step.Target.Type) {
				return fmt.Errorf("Ledger group reversal needs a saved ledger object")
			}
			f, ok := info.Field(p.ReverseBy)
			if !ok || f.Type != "reference" || f.Ref != scope.Object {
				return fmt.Errorf("Ledger group reversal reverseBy %q must reference %s", p.ReverseBy, scope.Object)
			}
			return nil
		}
		if len(p.Legs) > 0 {
			return checkDoubleEntryPostStep(ctx, subjectDomain, step, scope, lookup, check, engines...)
		}
		if p.On != nil || len(p.Conserve) > 0 {
			return fmt.Errorf("Single-leg post steps cannot declare double-entry date or conservation fields")
		}
		info, found := lookup(step.Target.Type)
		if !found || info.App != ctx.App || len(p.Match) == 0 {
			return fmt.Errorf("Post steps need their owner's balance object and declared match fields")
		}
		if targetDomain := AuthorityDomainOf(step.Target.Type, info); subjectDomain != "" && targetDomain != subjectDomain {
			return fmt.Errorf("Post step target %s belongs to authority domain %q, not %q; collaborate through a versioned capability contract (request.deferred)", step.Target.Type, targetDomain, subjectDomain)
		}
		field, found := info.Field(p.Field)
		if !found || !slices.Contains([]string{"integer", "decimal", "money", "quantity"}, field.Type) || field.ReadOnly {
			return fmt.Errorf("Post steps need a writable numeric, money or quantity balance field")
		}
		if err := check(&p.Amount, platform.RuleFieldKind(field.Type)); err != nil {
			if field.Type != "decimal" || p.Amount.Kind != "integer" {
				return err
			}
			if _, err = ruleprotocol.RuleSchema(p.Amount, scope, lookup, engines...); err != nil {
				return err
			}
		}
		seen := map[string]bool{}
		for _, match := range p.Match {
			f, found := info.Field(match.Field)
			if !found || f.ReadOnly || seen[f.Name] || f.Name == p.Field {
				return fmt.Errorf("Post match fields must be distinct writable balance identifiers")
			}
			seen[f.Name] = true
			expr, err := AssignmentExpr(f.Type, match, scope)
			if err != nil {
				return err
			}
			if err = check(&expr); err != nil {
				return err
			}
		}
	case "effect":
		if step.Effect == nil || step.Effect.Writeback == "" {
			return fmt.Errorf("Effect steps need a declared transaction writeback")
		}
		if err := parameters(step.Effect.Payload); err != nil {
			return err
		}
		object := step.Target.Type
		if object == "" {
			object = scope.Object
		}
		if err := ctx.Writeback(step, object); err != nil {
			return err
		}
	case "work":
		w := step.Work
		if w == nil || !w.Close && strings.TrimSpace(w.Title) == "" || (w.Role == "") == (w.Member == nil) && !w.Close {
			return fmt.Errorf("Work steps need a title and one declared recipient")
		}
		if (w.Structure == "") != (w.Unit == nil) || w.Unit != nil && (w.Role == "" || w.Member != nil) {
			return fmt.Errorf("Organizational work needs its original structure, unit and role")
		}
		if w.Dispatch && !w.Close && (w.Role == platform.AnyMember || strings.TrimSpace(w.Role) != w.Role || len(w.Answers) > 0) {
			return fmt.Errorf("Dispatched work needs a specific person or role, not everyone or a question")
		}
		if err := check(w.Unit, "text", "reference"); err != nil {
			return err
		}
		if err := check(w.Body, "text"); err != nil {
			return err
		}
		if err := check(w.Member, "text", "reference"); err != nil {
			return err
		}
		if err := check(w.Due, "datetime"); err != nil {
			return err
		}
		if err := check(w.Key, "text", "reference"); err != nil {
			return err
		}
	case "request":
		q := step.Request
		contract, verb, found := strings.Cut(q.Use, "#")
		name, major, versioned := strings.Cut(contract, "/")
		if !found || verb == "" || !versioned || name == "" || major == "" {
			return fmt.Errorf("Request steps name a capability contract action as name/major#action")
		}
		if q.Optional && !q.Deferred {
			return fmt.Errorf("Optional capability requests must be deferred")
		}
		if q.Reply != "" {
			replyVerb := strings.TrimPrefix(q.Reply, scope.Object+".")
			if !q.Deferred || !publication.ValidName(replyVerb) || q.Reply != replyVerb && q.Reply != scope.Object+"."+replyVerb {
				return fmt.Errorf("Capability request reply must name a subject action on a deferred request")
			}
		}
		if err := check(q.Key, "text", "reference"); err != nil {
			return err
		}
		if err := parameters(q.Payload); err != nil {
			return err
		}
	case "call":
		call := step.Call
		if call == nil || call.Ref.Check() != nil || call.Ref.Kind != platform.AssetQuery || call.Version < 0 || !slices.Contains([]string{"", "snapshot", "current"}, call.View) || !slices.Contains([]string{"text", "reference", "choice", "integer", "decimal", "float", "boolean", "date", "datetime", "money", "quantity"}, call.ResultType.Kind) {
			return fmt.Errorf("Call steps require a synchronous pure query, a snapshot/current view and a typed scalar result")
		}
		if err := parameters(call.Inputs); err != nil {
			return err
		}
		if err := ctx.Call(*call); err != nil {
			return err
		}
	}
	return nil
}

func isLedgerBalanceMeasure(info platform.RecordTypeInfo, name string) bool {
	if info.Ledger == nil {
		return false
	}
	for _, b := range info.Ledger.Balances {
		if slices.Contains(b.Measures, name) {
			return true
		}
	}
	return false
}

func checkDoubleEntryPostStep(ctx TransactionContext, subjectDomain string, step platform.TxnStep, scope platform.RuleReadSpec, lookup func(string) (platform.RecordTypeInfo, bool), check func(*platform.Expr, ...string) error, engines ...platform.RuleEngine) error {
	p := step.Post
	if len(p.Legs) < 2 || len(p.Match) > 0 || p.Field != "" || p.Amount.Kind != "" || p.Subtract || p.Floor {
		return fmt.Errorf("Double-entry post steps require at least two legs and no single-balance fields")
	}
	if p.On != nil {
		if err := check(p.On, "date"); err != nil {
			return err
		}
	}
	type legMeta struct {
		info     platform.RecordTypeInfo
		assigned map[string]bool
	}
	legs := make([]legMeta, len(p.Legs))
	legNames := map[string]bool{}
	allSameTarget := step.Target.Type != ""
	for i, leg := range p.Legs {
		name := leg.Name
		if name != "" && !publication.ValidName(name) {
			return fmt.Errorf("Double-entry post leg name %q is invalid", name)
		}
		if name == "" {
			name = strconv.Itoa(i + 1)
		}
		if legNames[name] {
			return fmt.Errorf("Double-entry post leg names must be distinct")
		}
		legNames[name] = true
		if !slices.Contains([]string{"", "debit", "credit"}, leg.Direction) {
			return fmt.Errorf("Double-entry post leg direction must be debit, credit or omitted")
		}
		targetType := leg.Target
		if targetType == "" {
			targetType = step.Target.Type
		}
		if targetType != step.Target.Type {
			allSameTarget = false
		}
		info, found := lookup(targetType)
		if !found || info.App != ctx.App || platform.OwnerOfType(info.Type) != ctx.App || info.Ledger == nil {
			return fmt.Errorf("Double-entry post legs require an owned ledger object")
		}
		if targetDomain := AuthorityDomainOf(targetType, info); subjectDomain != "" && targetDomain != subjectDomain {
			return fmt.Errorf("Double-entry post leg target %s belongs to authority domain %q, not %q", targetType, targetDomain, subjectDomain)
		}
		if targetType != scope.Object && !ctx.Saved(targetType) {
			return fmt.Errorf("Double-entry post needs a saved ledger object")
		}
		if len(leg.Changes) == 0 {
			return fmt.Errorf("Double-entry post leg %s requires field assignments", name)
		}
		assigned := map[string]bool{}
		for _, assignment := range leg.Changes {
			field, ok := info.Field(assignment.Field)
			if !ok || field.ReadOnly || assigned[field.Name] || (assignment.Expr == nil && assignment.From == "") {
				return fmt.Errorf("Double-entry post leg %s requires distinct writable ledger fields", name)
			}
			assigned[field.Name] = true
			expr, err := AssignmentExpr(field.Type, assignment, scope)
			if err != nil {
				return err
			}
			if !RuleAssignmentFits(field.Type, expr.Kind) {
				return fmt.Errorf("Double-entry post leg %s field %s assignment type differs", name, field.Name)
			}
			if _, err := ruleprotocol.RuleSchema(expr, scope, lookup, engines...); err != nil {
				return err
			}
		}
		for _, bal := range info.Ledger.Balances {
			for _, key := range bal.Keys {
				if !assigned[key] {
					return fmt.Errorf("Double-entry post leg %s must assign ledger balance key %s", name, key)
				}
			}
		}
		legs[i] = legMeta{info: info, assigned: assigned}
	}
	conserve := slices.Clone(p.Conserve)
	if len(conserve) == 0 {
		if !allSameTarget {
			return fmt.Errorf("Cross-ledger double-entry post steps must declare conserved measures")
		}
		for _, bal := range legs[0].info.Ledger.Balances {
			for _, m := range bal.Measures {
				if !slices.Contains(conserve, m) {
					conserve = append(conserve, m)
				}
			}
		}
	}
	if len(conserve) == 0 {
		return fmt.Errorf("Double-entry post steps require at least one conserved measure")
	}
	seenConserve := map[string]bool{}
	for _, m := range conserve {
		if m == "" || seenConserve[m] {
			return fmt.Errorf("Double-entry conserved measures must be distinct")
		}
		seenConserve[m] = true
		cat, dim, count := "", "", 0
		for i, lm := range legs {
			declares := isLedgerBalanceMeasure(lm.info, m)
			if declares && !lm.assigned[m] {
				return fmt.Errorf("Double-entry post leg %d must assign conserved measure %s", i+1, m)
			}
			if !lm.assigned[m] {
				continue
			}
			f, ok := lm.info.Field(m)
			if !ok || !declares || !slices.Contains([]string{"integer", "decimal", "money", "quantity"}, f.Type) {
				return fmt.Errorf("Double-entry conserved field %s must be a declared ledger balance measure", m)
			}
			legCat := f.Type
			if legCat == "integer" {
				legCat = "decimal"
			}
			if cat == "" {
				cat, dim = legCat, f.Dimension
			} else if cat != legCat || (cat == "quantity" && dim != f.Dimension) {
				return fmt.Errorf("Double-entry conserved measure %s has incompatible types or dimensions across legs", m)
			}
			count++
		}
		if count < 2 {
			return fmt.Errorf("Double-entry conserved measure %s requires at least two participating legs", m)
		}
	}
	return nil
}

func checkTxnRange(span platform.TxnRange, scope platform.RuleReadSpec, lookup func(string) (platform.RecordTypeInfo, bool), engines ...platform.RuleEngine) error {
	if span.From.Kind != "date" && span.From.Kind != "datetime" && span.From.Kind != "integer" || span.Until.Kind != span.From.Kind || span.Unit != "day" && span.Unit != "hour" && span.Unit != "item" || (span.From.Kind == "integer") != (span.Unit == "item") || span.Unit == "hour" && span.From.Kind != "datetime" || span.Step < 1 || span.Step > platform.TxnMaxIterations || span.Limit < 1 || span.Limit > platform.TxnMaxIterations {
		return fmt.Errorf("Range iteration needs matching integers, dates or timestamps, a compatible step and a bounded limit")
	}
	for _, expr := range []platform.Expr{span.From, span.Until} {
		if _, err := ruleprotocol.RuleSchema(expr, scope, lookup, engines...); err != nil {
			return err
		}
	}
	return nil
}

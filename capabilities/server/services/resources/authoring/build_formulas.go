package authoring

import (
	"encoding/json"
	"fmt"
	ruleprotocol "platformserver/kernel/protocol"
	"reflect"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
	ontology "platformserver/services/ontology"
	"platformserver/services/resources/publication"
)

func (b *Build) computeRulesOf(o ontology.Object, lookup func(string) (platform.RecordTypeInfo, bool)) func(platform.Caller, any, any, time.Time) *platform.Error {
	list, orderErr := ontology.FormulaOrder(o.Fields)
	followed := slices.DeleteFunc(slices.Clone(o.Fields), func(f ontology.Field) bool { return f.From == nil })
	defaults := slices.DeleteFunc(slices.Clone(o.Fields), func(f ontology.Field) bool { return f.Default == "" })
	assigned := o.Scope != nil && o.Scope.Assigned && o.Scope.Owner != ""
	if len(list) == 0 && len(followed) == 0 && len(defaults) == 0 && !assigned && o.Depletion == nil {
		return nil
	}
	lookup = ruleLookup(o, lookup)
	return func(c platform.Caller, record, previous any, now time.Time) *platform.Error {
		if orderErr != nil {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, orderErr.Error())
		}
		if previous == nil && assigned {
			ownUnlessSeen(c, o, record)
		}
		if previous == nil {
			for _, f := range defaults {
				if f.From == nil {
					if err := applyDefault(c, f, record, now); err != nil {
						return err
					}
				}
			}
		}
		for _, f := range followed {
			if err := follow(c, o, f, lookup, record, previous, now); err != nil {
				return err
			}
		}
		if o.Depletion != nil {
			if err := b.computeDepletion(c, o, lookup, record, previous, now); err != nil {
				return err
			}
		}
		if previous == nil {
			for _, f := range defaults {
				if f.From != nil {
					if err := applyDefault(c, f, record, now); err != nil {
						return err
					}
				}
			}
		}
		for _, f := range list {
			e, err := ontology.FormulaExpr(o.Fields, f)
			if err != nil {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
			}
			s := ruleSpec(o, ontology.Action{}, o.Reads)
			schema, err := ruleprotocol.RuleSchema(e, s, lookup, c.Rules())
			if f.Formula != "" {
				refs := map[string]platform.ExprType{}
				for _, field := range o.Fields {
					kind := platform.RuleFieldKind(field.Type)
					if field.Type == "money" {
						kind = "decimal"
					}
					refs[field.Name] = platform.ExprType{Kind: kind}
				}
				schema = platform.ExprSchema{Refs: refs}
				_, err = c.Rules().CompileFrozenFormula(e, schema)
			}
			if err != nil {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
			}
			ctx, err := derivedContext(c, e, s, lookup, record, now)
			if err != nil {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, err.Error())
			}
			if f.Formula != "" {
				for _, field := range o.Fields {
					if field.Type == "money" {
						v := ctx.Refs[field.Name]
						v.Kind = "decimal"
						if v.Status == "value" {
							var amount struct {
								Amount json.RawMessage `json:"amount"`
							}
							if json.Unmarshal(v.Data, &amount) == nil {
								v.Data = amount.Amount
							}
						}
						ctx.Refs[field.Name] = v
					}
				}
			}
			var program platform.ExprProgram
			if f.Formula != "" {
				program, err = c.Rules().CompileFrozenFormula(e, schema)
			} else {
				program, err = c.Rules().CompileExpr(e, schema)
			}
			if err != nil {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
			}
			var result platform.ExprResult
			if f.Formula != "" {
				result, err = program.EvalFrozenFormula(ctx)
			} else {
				result, err = program.Eval(ctx)
			}
			if err != nil {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Field {field}: {reason} / 字段 {field}：{reason}", f.Name, err.Error(), f.Name, err.Error())
			}
			if f.FormulaExpr != nil {
				holder := reflect.ValueOf(record).Elem().FieldByName("RuleSources" + ontology.GoName(f.Name))
				if holder.IsValid() {
					holder.Set(reflect.ValueOf(ctx.Sources))
				}
			}
			if result.Value.Status == "null" {
				reflect.ValueOf(record).Elem().FieldByName(ontology.GoName(f.Name)).SetZero()
				continue
			}
			value, err := ruleprotocol.ExprGoValue(result.Value)
			if err == nil {
				err = assign(reflect.ValueOf(record).Elem().FieldByName(ontology.GoName(f.Name)), value)
			}
			if err != nil {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
			}
		}
		return nil
	}
}

func follow(c platform.Caller, o ontology.Object, f ontology.Field, lookup func(string) (platform.RecordTypeInfo, bool), record, previous any, now time.Time) *platform.Error {
	if c.Replaying || c.SourceProjection() {
		return nil
	}
	target := reflect.ValueOf(record).Elem().FieldByName(ontology.GoName(f.Name))
	if previous == nil && !target.IsZero() {
		return nil
	}
	if previous != nil {
		before := reflect.ValueOf(previous)
		changed := func(ref string) bool {
			name, _, _ := strings.Cut(ref, ".")
			now, then := reflect.ValueOf(record).Elem().FieldByName(ontology.GoName(name)), before.FieldByName(ontology.GoName(name))
			return now.IsValid() && then.IsValid() && !reflect.DeepEqual(now.Interface(), then.Interface())
		}
		if !reflect.DeepEqual(before.FieldByName(ontology.GoName(f.Name)).Interface(), target.Interface()) || !reads(*f.From, changed) {
			return nil
		}
	}
	s := ruleSpec(o, ontology.Action{}, o.Reads)
	s.PriorBalance = o.Ledger
	schema, err := ruleprotocol.RuleSchema(*f.From, s, lookup, c.Rules())
	if err != nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
	}
	ctx, err := derivedContext(c, *f.From, s, lookup, record, now)
	if err != nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, err.Error())
	}
	program, err := c.Rules().CompileExpr(*f.From, schema)
	if err != nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
	}
	result, err := program.Eval(ctx)
	if err != nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Field {field}: {reason} / 字段 {field}：{reason}", f.Name, err.Error(), f.Name, err.Error())
	}
	if result.Value.Status != "value" {
		if f.Required && f.Default == "" {
			return c.RefuseFields([]platform.FieldIssue{{Code: "required", Message: "Enter a value.", Path: []string{f.Name}}})
		}
		target.SetZero()
		return nil
	}
	value, err := ruleprotocol.ExprGoValue(result.Value)
	if err == nil {
		err = assign(target, value)
	}
	if err != nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
	}
	return nil
}

func ownUnlessSeen(c platform.Caller, o ontology.Object, record any) {
	target := reflect.ValueOf(record).Elem().FieldByName(ontology.GoName(o.Scope.Owner))
	if c.ID == "" || strings.HasPrefix(c.ID, "app:") || !target.IsValid() || target.Kind() != reflect.String || target.String() != "" {
		return
	}
	roles := c.RolesIn(o.Type())
	if slices.ContainsFunc(o.Access, func(a ontology.Access) bool { return a.Read == "all" && slices.Contains(roles, a.Role) }) {
		return
	}
	target.SetString(c.ID)
}

func derivedContext(c platform.Caller, e platform.Expr, s platform.RuleReadSpec, lookup func(string) (platform.RecordTypeInfo, bool), record any, now time.Time) (platform.ExprContext, error) {
	reader := platform.ActingCaller(c, platform.Member{ID: "app:" + ID, Tenant: c.Tenant, Markings: c.Markings, AIContext: c.AIContext}, ID, true)
	ctx, err := ruleprotocol.RuleContext(reader, e, s, lookup, record, nil, now)
	if err != nil {
		return ctx, err
	}
	ctx.Refs["caller.id"] = platform.ExprPresent("text", c.ID)
	ctx.Me, ctx.Today = c.ID, c.Today(now)
	if (ctx.Workdays != nil || ctx.Holidays != nil) && c.HasRuntime() {
		calendar := c.Calendar(now)
		ctx.Workdays, ctx.Holidays = calendar.Workdays, calendar.Holidays
	}
	return ctx, nil
}

func applyDefault(c platform.Caller, f ontology.Field, record any, now time.Time) *platform.Error {
	target := reflect.ValueOf(record).Elem().FieldByName(ontology.GoName(f.Name))
	if !target.IsValid() {
		return nil
	}
	if setting, ok := strings.CutPrefix(f.Default, "setting:"); ok {
		v := c.Setting("platform/" + setting)
		if v == "" {
			v = c.Setting(setting)
		}
		if v == "" {
			return nil
		}
		if f.Type == "money" {
			if target.Kind() == reflect.Pointer && !target.IsNil() {
				m := target.Elem().Interface().(platform.Money)
				if m.Currency == "" {
					m.Currency = v
					target.Elem().Set(reflect.ValueOf(m))
				}
			} else if target.Kind() == reflect.Struct {
				m := target.Interface().(platform.Money)
				if m.Currency == "" {
					m.Currency = v
					target.Set(reflect.ValueOf(m))
				}
			}
			return nil
		}
		if !target.IsZero() {
			return nil
		}
		if err := assign(target, v); err != nil {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
		}
		return nil
	}
	if !target.IsZero() {
		return nil
	}
	var value any
	switch f.Default {
	case "member":
		if c.ID == "" || strings.HasPrefix(c.ID, "app:") {
			return nil
		}
		value = c.ID
	case "today":
		value = string(c.Today(now))
	case "now":
		if f.Type == "datetime" {
			value = now.UTC()
		} else {
			value = now.UTC().Format(time.RFC3339)
		}
	default:
		if offset, ok := ontology.NowOffset(f.Default); ok {
			value = now.UTC().Add(offset)
			break
		}
		switch f.Type {
		case "boolean":
			value = f.Default == "true"
		case "integer", "decimal", "float":
			value = json.Number(f.Default)
		default:
			value = f.Default
		}
	}
	if err := assign(target, value); err != nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
	}
	return nil
}

func reads(e platform.Expr, changed func(string) bool) bool {
	return e.Ref != "" && changed(e.Ref) || slices.ContainsFunc(e.Args, func(arg platform.Expr) bool { return reads(arg, changed) }) || e.In != nil && reads(*e.In, changed)
}

func ruleLookup(o ontology.Object, lookup func(string) (platform.RecordTypeInfo, bool)) func(string) (platform.RecordTypeInfo, bool) {
	return ontology.RuleLookup(o, ID, Builder, lookup)
}

func ruleSpec(o ontology.Object, a ontology.Action, read *platform.RuleReadSpec) platform.RuleReadSpec {
	return ontology.RuleSpec(o, ID, a, read)
}

func actionCriteria(o ontology.Object, a ontology.Action, lookup func(string) (platform.RecordTypeInfo, bool)) (*platform.RuleCriteria, error) {
	return ontology.ActionCriteria(o, ID, Builder, a, lookup)
}

func assign(f reflect.Value, x any) error {
	if !f.IsValid() {
		return fmt.Errorf("no such field")
	}
	raw, err := json.Marshal(x)
	if err != nil {
		return err
	}
	target := reflect.New(f.Type())
	if err := json.Unmarshal(raw, target.Interface()); err != nil {
		return fmt.Errorf("%v does not fit a %s", x, f.Type())
	}
	f.Set(target.Elem())
	return nil
}

func (b *Build) normalizeObjectRules(o *ontology.Object) error {
	if err := ontology.NormalizeLedger(o); err != nil {
		return err
	}
	viewFields := make([]publication.ViewField, len(o.Fields))
	for i, f := range o.Fields {
		viewFields[i] = publication.ViewField{Name: f.Name, Type: f.Type, Ref: f.Ref}
	}
	if err := publication.CheckObjectView(o.Type(), viewFields, o.View); err != nil {
		return err
	}
	lookup := ruleLookup(*o, b.conditionLookup)
	for i := range o.Fields {
		f := &o.Fields[i]
		if f.Formula != "" {
			used, parseErr := platform.FormulaFields(f.Formula)
			if parseErr != nil {
				return parseErr
			}
			for _, operand := range o.Fields {
				if operand.Type == "money" && used[operand.Name] {
					return fmt.Errorf("field %s legacy money formula needs an explicit currency-aware Expr", f.Name)
				}
				if operand.Type == "quantity" && used[operand.Name] {
					return fmt.Errorf("field %s legacy quantity formula needs an explicit dimension-aware Expr", f.Name)
				}
			}
			e, err := ontology.FormulaExpr(o.Fields, *f)
			if err != nil {
				return err
			}
			f.FormulaExpr = &e
			f.Formula = ""
		}
	}
	b.populateProtocolCollections(o.Reads)
	for i := range o.Constraints {
		b.populateProtocolCollections(o.Constraints[i].Reads)
	}
	for i := range o.Actions {
		if o.Actions[i].Transaction != nil {
			b.populateProtocolCollections(o.Actions[i].Transaction.Reads)
		}
		if err := ontology.NormalizeTransaction(*o, &o.Actions[i], lookup); err != nil {
			return err
		}
	}
	if o.CreateTransaction != nil {
		b.populateProtocolCollections(o.CreateTransaction.Reads)
		action := ontology.Action{Name: "creation", Transaction: o.CreateTransaction}
		for _, field := range o.Fields {
			action.Inputs = append(action.Inputs, ontology.Input{Name: field.Name, Title: field.Title, Type: field.Type, Dimension: field.Dimension, UnitRef: field.UnitRef, Ref: field.Ref, Choices: field.Choices})
		}
		if err := ontology.NormalizeTransaction(*o, &action, lookup); err != nil {
			return err
		}
	}
	return nil
}

func (b *Build) checkObjectRules(o ontology.Object, engines ...platform.RuleEngine) error {
	if err := b.checkObjectProtocols(o); err != nil {
		return err
	}
	lookup := ruleLookup(o, b.conditionLookup)
	if err := ontology.CheckStoredFormulas(o, lookup); err != nil {
		return err
	}
	if _, err := ontology.FormulaOrder(o.Fields); err != nil {
		return err
	}
	for _, f := range o.Fields {
		if strings.HasPrefix(f.Name, "rulesources") || strings.HasPrefix(f.Name, "aisources") || f.Name == "rulewithheld" {
			return fmt.Errorf("field %s is reserved for rule provenance", f.Name)
		}
	}
	check := func(e platform.Expr, s platform.RuleReadSpec, where string) error {
		if err := b.checkRuleCollections(s, where, lookup); err != nil {
			return err
		}
		_, err := ruleprotocol.RuleSchema(e, s, lookup, engines...)
		if err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		return nil
	}
	for _, f := range o.Fields {
		if f.Live != nil {
			if platform.RuleFieldKind(f.Type) != platform.RuleFieldKind(f.Live.Kind) {
				return fmt.Errorf("field %s live result type differs", f.Name)
			}
			if err := check(*f.Live, ruleSpec(o, ontology.Action{}, o.Reads), "field "+f.Name+" live"); err != nil {
				return err
			}
		}
		if f.FormulaExpr != nil {
			if platform.RuleFieldKind(f.Type) != platform.RuleFieldKind(f.FormulaExpr.Kind) {
				return fmt.Errorf("field %s formula result type differs", f.Name)
			}
			if err := check(*f.FormulaExpr, ruleSpec(o, ontology.Action{}, o.Reads), "field "+f.Name); err != nil {
				return err
			}
		}
		if f.From != nil {
			if f.FormulaExpr != nil || f.Formula != "" || f.ReadOnly || f.AliasOf != "" || platform.RuleFieldKind(f.Type) != platform.RuleFieldKind(f.From.Kind) {
				return fmt.Errorf("field %s follows a rule only as an editable field of the same type", f.Name)
			}
			fromSpec := ruleSpec(o, ontology.Action{}, o.Reads)
			fromSpec.PriorBalance = o.Ledger
			if err := check(*f.From, fromSpec, "field "+f.Name); err != nil {
				return err
			}
		}
	}
	return checkDepletionRules(b, o, lookup, engines...)
}

func (b *Build) resolveProtocolContract(id string) (platform.Protocol, bool) {
	if contract, declared := b.installedContract(id); declared {
		return contract.Protocol(), true
	}
	if b.host != nil {
		return b.host.ProtocolContract(id)
	}
	return platform.Protocol{}, false
}

func (b *Build) populateProtocolCollections(s *platform.RuleReadSpec) {
	if s == nil {
		return
	}
	for name, set := range s.Collections {
		if set.Protocol == "" || len(set.Fields) > 0 {
			continue
		}
		protoID, readName, ok := strings.Cut(set.Protocol, "#")
		if !ok {
			continue
		}
		if contract, found := b.resolveProtocolContract(protoID); found && len(contract.ReadSchemas[readName]) > 0 {
			set.Fields = ruleprotocol.ContractFieldInfos(contract.ReadSchemas[readName])
			s.Collections[name] = set
		}
	}
}

func (b *Build) checkRuleCollections(s platform.RuleReadSpec, where string, lookup func(string) (platform.RecordTypeInfo, bool)) error {
	for name, set := range s.Collections {
		if set.Protocol != "" {
			protoID, readName, ok := strings.Cut(set.Protocol, "#")
			if !ok || protoID == "" || readName == "" || set.Set != "" || set.Query != "" || set.Of != "" || len(set.Fields) == 0 {
				return fmt.Errorf("%s collection %s needs a declared contract read with schema fields", where, name)
			}
			if contract, found := b.resolveProtocolContract(protoID); found {
				if !slices.Contains(contract.Reads, readName) || len(contract.ReadSchemas[readName]) == 0 {
					return fmt.Errorf("%s collection %s contract %s does not declare read schema %s", where, name, protoID, readName)
				}
			}
			continue
		}
		if set.Set != "" {
			info, ok := lookup(s.Object)
			owner := info
			if subField, hasSubField, err := ruleprotocol.RuleCollectionSubjectField(s.Object, set.Of, lookup); err != nil {
				return err
			} else if hasSubField {
				if subField.Type != "reference" {
					return fmt.Errorf("%s collection %s set owner must be a reference field", where, name)
				}
				owner, ok = lookup(subField.Ref)
			} else if set.Of != "" && set.Of != "$subject" {
				return fmt.Errorf("%s collection %s must bind a declared set of its object", where, name)
			}
			if !ok || set.App != owner.App || set.Query != "" || !slices.ContainsFunc(owner.Sets, func(declaration platform.RecordSet) bool {
				return declaration.Name == set.Set && declaration.Object == set.Object
			}) {
				return fmt.Errorf("%s collection %s must bind a declared set of its object", where, name)
			}
			continue
		}
		if b.host == nil {
			return fmt.Errorf("%s collection %s is unavailable", where, name)
		}
		if set.Of != "" && set.Of != "$subject" {
			_, selected, err := ruleprotocol.RuleCollectionSubjectField(s.Object, set.Of, lookup)
			if err != nil {
				return err
			}
			if _, ok := s.Inputs[set.Of]; !ok && !selected {
				return fmt.Errorf("%s collection %s needs a declared input", where, name)
			}
		}
		q, version, ok := b.host.RuleQuery(set.App, set.Query, set.Version)
		if set.App == ID {
			if _, selected := b.jointDeclarations[platform.AssetRef{App: set.App, Kind: platform.AssetQuery, Name: set.Query}]; selected {
				q, version, ok = b.queries.Definition(set.Query, set.Version)
			}
		}
		if !ok || version != set.Version || q.Object != set.Object || (q.By == "") != (set.Of == "") {
			return fmt.Errorf("%s collection %s does not bind its retained query/object/input", where, name)
		}
	}
	return nil
}

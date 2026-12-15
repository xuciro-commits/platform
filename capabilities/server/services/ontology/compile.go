package ontology

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"platformserver/platform"
)

func PropertyBindings(fields []Field) map[string]platform.AssetBinding {
	out := map[string]platform.AssetBinding{}
	for _, f := range fields {
		if f.Property != nil {
			out[f.Name] = *f.Property
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func FieldFormats(fields []Field) map[string][]platform.FormatRule {
	out := map[string][]platform.FormatRule{}
	for _, f := range fields {
		if len(f.Format) > 0 {
			out[f.Name] = f.Format
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func ValueTypeBindings(fields []Field) map[string]platform.AssetBinding {
	out := map[string]platform.AssetBinding{}
	for _, f := range fields {
		if f.ValueType != nil {
			out[f.Name] = *f.ValueType
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func GoName(name string) string {
	return strings.ToUpper(name[:1]) + name[1:]
}

func CompileObjectShape(o Object, app, builderRole string) platform.RecordType {
	fields := []reflect.StructField{{Name: "Record", Type: reflect.TypeFor[platform.Record](), Anonymous: true,
		Tag: reflect.StructTag(fmt.Sprintf(`entity:"%s"`, o.Type()))}}
	markings := derivedFieldMarkings(o.Fields)
	for _, f := range o.Fields {
		isMeasure := o.Ledger && slices.ContainsFunc(o.Balances, func(b Balance) bool { return slices.Contains(b.Measures, f.Name) })
		isPointer := (!f.Required || f.FormulaExpr != nil || f.Live != nil || isMeasure) && (f.Type == "integer" || f.Type == "decimal" || f.Type == "float" || f.Type == "boolean" || f.Type == "datetime" || f.Type == "money" || f.Type == "quantity")
		jsonOpt := "omitempty"
		if f.Type == "decimal" && !isPointer {
			jsonOpt = "omitzero"
		}
		tag := fmt.Sprintf(`json:"%s,%s" title:"%s"`, f.Name, jsonOpt, f.Title)
		if required, ok := markings[f.Name]; ok {
			tag += fmt.Sprintf(` markings:%q`, platform.Raw(required))
		}
		if f.Group != "" {
			tag += fmt.Sprintf(` group:%q`, f.Group)
		}
		if f.Aside {
			tag += ` rail:"true"`
		}
		if f.Knowledge || (o.Knowledge && (f.Type == "text" || f.Type == "longtext") && (f.Search || f.Name == "title" || f.Name == "summary" || f.Name == "body")) {
			tag += ` knowledge:"true"`
		}
		if f.AIInput != nil {
			if *f.AIInput {
				tag += ` ai:"allow"`
			} else {
				tag += ` ai:"deny"`
			}
		}
		if f.SourceType != "" {
			tag += fmt.Sprintf(` source:"%s"`, f.SourceType)
		}
		if f.Live != nil || o.Ledger && f.Name == "reversed" {
			tag += ` provenance:"live"`
		} else if f.Formula != "" || f.FormulaExpr != nil {
			tag += ` provenance:"formula"`
		} else if f.From != nil {
			tag += ` provenance:"from"`
			if f.From.Op == "path" && len(f.From.Args) == 1 && f.From.Args[0].Ref != "" {
				tag += fmt.Sprintf(` from:%q`, f.From.Args[0].Ref)
			}
		}
		if f.Default != "" {
			tag += fmt.Sprintf(` default:%q`, f.Default)
		}
		switch f.Type {
		case "longtext", "date", "datetime", "member", "float":
			tag += fmt.Sprintf(` type:"%s"`, f.Type)
		case "choice":
			tag += fmt.Sprintf(` choices:"%s"`, strings.Join(ValueChoices(f.Choices), ","))
			if titles := ChoiceTitles(f.Choices); titles != nil {
				tag += fmt.Sprintf(` choiceTitles:%q`, strings.Join(titles, ","))
			}
		case "reference":
			tag += fmt.Sprintf(` ref:"%s"`, f.Ref)
			if f.Stereotype != "" {
				tag += fmt.Sprintf(` stereo:"%s"`, f.Stereotype)
			}
			if len(f.Stereotypes) > 0 {
				tag += fmt.Sprintf(` stereos:"%s"`, strings.Join(f.Stereotypes, ","))
			}
			if f.Inverse != "" {
				tag += fmt.Sprintf(` inverse:"%s"`, f.Inverse)
			}
			if f.OneOf != "" {
				tag += fmt.Sprintf(` oneof:%q`, f.OneOf)
			}
		}
		if len(f.RefWhere) > 0 {
			tag += fmt.Sprintf(` refWhere:%q`, platform.Raw(f.RefWhere))
		}
		if f.RefType != "" {
			tag += fmt.Sprintf(` refType:%q`, f.RefType)
		}
		if f.Dimension != "" {
			tag += fmt.Sprintf(` dimension:%q`, f.Dimension)
		}
		if f.UnitRef != "" {
			tag += fmt.Sprintf(` unitRef:%q`, f.UnitRef)
		}
		var marks []string
		if f.Required {
			marks = append(marks, "required")
		}
		if f.Search {
			marks = append(marks, "search")
		}
		if f.Live != nil || f.Formula != "" || f.FormulaExpr != nil || f.ReadOnly || f.AliasOf != "" {
			marks = append(marks, "readonly")
		}
		if slices.ContainsFunc(o.VersionPins, func(pin platform.VersionPinBinding) bool { return pin.Version == f.Name }) && !slices.Contains(marks, "readonly") {
			marks = append(marks, "readonly")
		}
		if len(marks) > 0 {
			tag += fmt.Sprintf(` field:"%s"`, strings.Join(marks, ","))
		}
		if f.AliasOf != "" {
			tag += fmt.Sprintf(` alias:"%s"`, f.AliasOf)
		}
		if f.When != "" {
			tag += fmt.Sprintf(` when:"%s"`, f.When)
		}
		if len(f.Read) > 0 {
			tag += fmt.Sprintf(` read:"%s"`, strings.Join(append([]string{builderRole}, f.Read...), ","))
		}
		if len(f.Write) > 0 {
			tag += fmt.Sprintf(` write:"%s"`, strings.Join(append([]string{builderRole}, f.Write...), ","))
		}
		fieldType := goType(f.Type)
		if isPointer {
			fieldType = reflect.PointerTo(fieldType)
		}
		fields = append(fields, reflect.StructField{Name: GoName(f.Name), Type: fieldType, Tag: reflect.StructTag(tag)})
	}
	var derived []platform.Derivation
	for _, f := range o.Fields {
		if f.SourceType == "generated" {
			name := "aisources" + f.Name
			fields = append(fields, reflect.StructField{Name: "AISources" + GoName(f.Name), Type: reflect.TypeFor[[]string](), Tag: reflect.StructTag(fmt.Sprintf(`json:"%s,omitempty" type:"json" field:"readonly,aside,internal"`, name))})
			derived = append(derived, platform.Derivation{From: name, Fields: []string{f.Name}})
		}
		if f.FormulaExpr != nil {
			name := "rulesources" + f.Name
			fields = append(fields, reflect.StructField{Name: "RuleSources" + GoName(f.Name), Type: reflect.TypeFor[[]string](), Tag: reflect.StructTag(fmt.Sprintf(`json:"%s,omitempty" type:"json" field:"readonly,aside,internal"`, name))})
			derived = append(derived, platform.Derivation{From: name, Fields: []string{f.Name}})
		}
	}
	withheld := ""
	if len(derived) > 0 {
		withheld = "rulewithheld"
		fields = append(fields, reflect.StructField{Name: "RuleWithheld", Type: reflect.TypeFor[bool](), Tag: reflect.StructTag(`json:"rulewithheld,omitempty" field:"readonly,aside,internal"`)})
	}
	if len(o.States) > 0 {
		names := make([]string, 0, len(o.States))
		for _, st := range o.States {
			names = append(names, st.Name)
		}
		fields = append(fields, reflect.StructField{Name: "State", Type: reflect.TypeFor[string](),
			Tag: reflect.StructTag(fmt.Sprintf(`json:"state,omitempty" title:"State" field:"readonly" choices:"%s"`, strings.Join(names, ",")))})
	}
	model := reflect.New(reflect.StructOf(fields)).Elem().Interface()
	display := o.Display
	for _, f := range o.Fields {
		if display == "" && f.Search {
			display = f.Name
		}
	}
	localRules := map[string]platform.Expr{}
	liveRules := map[string]platform.Expr{}
	for _, field := range o.Fields {
		if field.Live != nil {
			liveRules[field.Name] = *field.Live
		}
		if field.FormulaExpr != nil {
			localRules[field.Name] = *field.FormulaExpr
		}
	}
	return platform.RecordType{KnowledgeFiles: o.Knowledge, Ledger: LedgerOf(o), DataSources: slices.Clone(o.DataSources), LocalRules: localRules, LiveRules: liveRules, LiveReads: o.Reads, Type: o.Type(), AuthorityDomain: o.EffectiveAuthorityDomain(), Title: o.Title, Plural: o.Plural, Description: o.Description, Icon: o.Icon, Color: o.Color, Format: FieldFormats(o.Fields), ValueTypeBindings: ValueTypeBindings(o.Fields), PropertyBindings: PropertyBindings(o.Fields), Model: model, Display: display, Naming: o.Naming, ObjectView: o.ObjectView, View: slices.Clone(o.View), Constraints: append(slices.Clone(o.Constraints), OneOfConstraints(o.Fields)...), Sets: o.Sets, Versioning: o.Versioning, VersionPins: o.VersionPins, Implements: slices.Clone(o.Implements), Extends: o.Extends, ExtensionSource: o.ExtensionSource, Derived: derived, Withheld: withheld, EnterpriseUse: o.EnterpriseUse}
}

func derivedFieldMarkings(fields []Field) map[string]platform.MarkingSet {
	markings := map[string]platform.MarkingSet{}
	for _, field := range fields {
		if field.Markings != nil && field.Markings.Guarded() {
			markings[field.Name] = *field.Markings
		}
	}
	if len(markings) == 0 {
		return nil
	}
	for changed := true; changed; {
		changed = false
		for _, field := range fields {
			refs := []string{field.AliasOf}
			if field.Formula != "" {
				if formula, err := FormulaExpr(fields, field); err == nil {
					refs = append(refs, formula.Refs()...)
				}
			}
			for _, rule := range []*platform.Expr{field.FormulaExpr, field.Live, field.From} {
				if rule != nil {
					refs = append(refs, rule.Refs()...)
				}
			}
			prior := markings[field.Name]
			required := prior
			for _, ref := range refs {
				source := markings[ref]
				if platform.MarkingRank(source.Level) > platform.MarkingRank(required.Level) {
					required.Level = source.Level
				}
				required.Compartments = platform.JoinCompartments(required.Compartments, source.Compartments)
			}
			if required.Level != prior.Level || !slices.Equal(required.Compartments, prior.Compartments) {
				markings[field.Name], changed = required, true
			}
		}
	}
	return markings
}

func goType(kind string) reflect.Type {
	switch kind {
	case "integer":
		return reflect.TypeFor[int64]()
	case "decimal":
		return reflect.TypeFor[platform.Decimal]()
	case "float":
		return reflect.TypeFor[float64]()
	case "attachment":
		return reflect.TypeFor[*platform.Attachment]()
	case "money":
		return reflect.TypeFor[platform.Money]()
	case "quantity":
		return reflect.TypeFor[platform.Quantity]()
	case "datetime":
		return reflect.TypeFor[time.Time]()
	case "boolean":
		return reflect.TypeFor[bool]()
	}
	return reflect.TypeFor[string]()
}

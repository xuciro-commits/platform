package ontology

import (
	"fmt"
	"slices"
	"strings"

	"platformserver/platform"
)

func CheckDerivedFieldMarkings(o Object, lookup func(string) (platform.RecordTypeInfo, bool)) error {
	subject, _ := lookup(o.Type())
	for _, field := range o.Fields {
		rule := field.From
		if rule == nil {
			rule = field.FormulaExpr
		}
		if rule == nil {
			rule = field.Live
		}
		if rule == nil {
			continue
		}
		output, _ := subject.Field(field.Name)
		var provided platform.MarkingSet
		if output.Markings != nil {
			provided = *output.Markings
		}
		covers := func(info platform.RecordTypeInfo, path []string) bool {
			for _, name := range path {
				f, ok := info.Field(name)
				if !ok {
					return true
				}
				if f.Markings != nil && !provided.Includes(*f.Markings) {
					return false
				}
				info, _ = lookup(f.Ref)
			}
			return true
		}
		read := func(reference string, path []string, subject, element platform.RecordTypeInfo) bool {
			if name, ok := cutElementField(platform.Expr{Ref: reference}); ok {
				return covers(element, append([]string{name}, path...))
			}
			return covers(subject, append([]string{reference}, path...))
		}
		var check func(platform.Expr, platform.RecordTypeInfo, platform.RecordTypeInfo) bool
		check = func(e platform.Expr, subject, item platform.RecordTypeInfo) bool {
			if e.Agg != nil && o.Reads != nil {
				set := o.Reads.Collections[e.Agg.Source]
				item, _ = lookup(set.Object)
				if set.Protocol != "" {
					item.Fields = set.Fields
				}
				if !covers(item, e.Agg.Field) {
					return false
				}
				owner := subject
				if name, ok := strings.CutPrefix(set.Of, "$subject."); ok {
					if !covers(subject, []string{name}) {
						return false
					}
					ref, _ := subject.Field(name)
					owner, _ = lookup(ref.Ref)
				}
				if i := slices.IndexFunc(owner.Sets, func(candidate platform.RecordSet) bool { return candidate.Name == set.Set }); i >= 0 {
					declared := owner.Sets[i]
					if declared.Direction == "reference" && !covers(owner, []string{declared.From}) {
						return false
					}
					for _, field := range item.Fields {
						if field.Ref == owner.Type && field.Inverse == declared.From && !covers(item, []string{field.Name}) {
							return false
						}
					}
					for _, where := range declared.Where {
						if !check(where, item, platform.RecordTypeInfo{}) {
							return false
						}
					}
					for _, order := range declared.Order {
						if !check(order.Expr, item, platform.RecordTypeInfo{}) {
							return false
						}
					}
				}
			}
			if !read(e.Ref, nil, subject, item) || e.Op == "path" && len(e.Args) == 1 && !read(e.Args[0].Ref, e.Path, subject, item) {
				return false
			}
			for _, arg := range e.Args {
				if !check(arg, subject, item) {
					return false
				}
			}
			return e.In == nil || check(*e.In, subject, item)
		}
		if !check(*rule, subject, platform.RecordTypeInfo{}) {
			return fmt.Errorf("Derived field %s.%s needs its source markings", o.Type(), field.Name)
		}
	}
	return nil
}

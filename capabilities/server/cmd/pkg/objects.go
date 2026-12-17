package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/services/ontology"
	authoring "platformserver/services/resources/authoring"
)

func checkObjectActions(body *object) error {
	var declared ontology.Object
	if err := json.Unmarshal([]byte(stringify(body)), &declared); err != nil {
		return err
	}
	if err := ontology.CheckFields(declared.Fields, nil, declared.States...); err != nil {
		return err
	}
	if err := ontology.CheckReservedActionNames(declared); err != nil {
		return err
	}
	if err := describes(declared); err != nil {
		return err
	}
	if refusal := ontology.CheckReferenceRecords(&declared); refusal != nil {
		return fmt.Errorf("%s: %s", declared.Type(), refusal.Message)
	}
	if err := ontology.CheckWorkRoutes(declared); err != nil {
		return err
	}
	return ontology.CheckProcess(declared, authoring.ID, declared.Type(), authoring.Builder, authoring.User, protocol.FunctionCallType, nil)
}

func describes(declared ontology.Object) (err error) {
	defer func() {
		if failure := recover(); failure != nil {
			err = fmt.Errorf("%v", failure)
		}
	}()
	_, err = records.Describe(authoring.ID, authoring.Entity(declared), func(reflect.Type) string { return "" })
	return err
}

// Compare against released declarations; names alone do not establish business semantics.
func manualTextType(kind string) bool { return kind == "text" || kind == "longtext" }

func checkManualInput(path, kind, ref, dynamic, source string, oldKind, oldRef, oldDynamic string, manual, oldManual bool) error {
	if (oldKind == "reference" || oldRef != "") && kind != "reference" && ref == "" || oldDynamic != "" && dynamic == "" && kind != "reference" && ref == "" || oldKind == "choice" && manualTextType(kind) && ref == "" && dynamic == "" {
		return fmt.Errorf("%s: a released reference or choice cannot be downgraded to %s", path, kind)
	}
	if !manual || oldManual {
		return nil
	}
	if source != "user-input" && source != "external-input" {
		return fmt.Errorf("%s: new writable text must declare sourceType user-input or external-input, or use reference, choice or derivation", path)
	}
	return nil
}

func manualField(f ontology.Field) bool {
	return manualTextType(f.Type) && !f.ReadOnly && f.Live == nil && f.Formula == "" && f.FormulaExpr == nil && f.From == nil && f.AliasOf == "" && f.RefType == ""
}

func checkNewManualText(current ontology.Object, previous *ontology.Object) error {
	writable := len(current.Access) == 0 || slices.ContainsFunc(current.Access, func(a ontology.Access) bool { return a.Create || a.Edit })
	for _, field := range current.Fields {
		var old ontology.Field
		if previous != nil {
			if i := slices.IndexFunc(previous.Fields, func(f ontology.Field) bool { return f.Name == field.Name }); i >= 0 {
				old = previous.Fields[i]
			}
		}
		if err := checkManualInput(current.Type()+"."+field.Name, field.Type, field.Ref, field.RefType, field.SourceType, old.Type, old.Ref, old.RefType, writable && manualField(field), manualField(old)); err != nil {
			return err
		}
	}
	for _, action := range current.Actions {
		var old ontology.Action
		if previous != nil {
			if i := slices.IndexFunc(previous.Actions, func(a ontology.Action) bool { return a.Name == action.Name }); i >= 0 {
				old = previous.Actions[i]
			}
		}
		if err := checkManualAction(current.Type()+"."+action.Name, action, old); err != nil {
			return err
		}
	}
	return nil
}

func checkManualAction(path string, current, previous ontology.Action) error {
	manual := func(p ontology.Input) bool { return manualTextType(p.Type) && p.Ref == "" && p.RefType == "" }
	for _, input := range current.Inputs {
		var old ontology.Input
		if i := slices.IndexFunc(previous.Inputs, func(p ontology.Input) bool { return p.Name == input.Name }); i >= 0 {
			old = previous.Inputs[i]
		}
		if err := checkManualInput(path+"."+input.Name, input.Type, input.Ref, input.RefType, input.SourceType, old.Type, old.Ref, old.RefType, manual(input), manual(old)); err != nil {
			return err
		}
	}
	return nil
}

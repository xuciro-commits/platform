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

// Compare with the released declaration, rather than misclassifying legacy free text by name.
func checkNewManualText(current ontology.Object, previous *ontology.Object) error {
	if len(current.Access) > 0 && !slices.ContainsFunc(current.Access, func(access ontology.Access) bool { return access.Create || access.Edit }) {
		return nil
	}
	for _, field := range current.Fields {
		var old ontology.Field
		if previous != nil {
			for _, candidate := range previous.Fields {
				if candidate.Name == field.Name {
					old = candidate
					break
				}
			}
		}
		if old.Type == "reference" && field.Type != "reference" || old.RefType != "" && field.RefType == "" && field.Type != "reference" || old.Type == "choice" && (field.Type == "text" || field.Type == "longtext") {
			return fmt.Errorf("%s.%s: a released reference or choice cannot be downgraded to %s", current.Type(), field.Name, field.Type)
		}
		if field.Type != "text" && field.Type != "longtext" || field.ReadOnly || field.Live != nil || field.Formula != "" || field.FormulaExpr != nil || field.From != nil || field.AliasOf != "" || field.RefType != "" {
			continue
		}
		if (old.Type == "text" || old.Type == "longtext") && !old.ReadOnly && old.RefType == "" && old.Live == nil && old.Formula == "" && old.FormulaExpr == nil && old.From == nil && old.AliasOf == "" {
			continue
		}
		if field.SourceType != "user-input" && field.SourceType != "external-input" {
			return fmt.Errorf("%s.%s: new writable text must declare sourceType user-input or external-input, or use reference, choice or derivation", current.Type(), field.Name)
		}
	}
	return nil
}

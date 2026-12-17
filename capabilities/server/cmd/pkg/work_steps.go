package main

import "fmt"

func expandWorkStep(step, work *object, scope exprScope, at string) error {
	if !step.has("name") {
		return fmt.Errorf("%s: work steps need an explicit name", at)
	}
	if !step.has("kind") {
		step.set("kind", "work")
	}
	if _, err := stepTarget(step, scope); err != nil {
		return fmt.Errorf("%s step %s: %w", at, text(step, "name"), err)
	}
	for _, field := range []string{"key", "body", "member", "unit", "due"} {
		value, ok := work.values[field].(string)
		if !ok {
			continue // Already compiled, or rejected by the typed object validator.
		}
		kind := "text"
		switch field {
		case "key", "body":
			literal := &object{}
			literal.set("value", value)
			expr := exprObject("", "text")
			expr.set("lit", literal)
			work.set(field, expr)
			continue
		case "member", "unit":
			kind = ""
		case "due":
			kind = "datetime"
		}
		compiled, err := compileAt(value, scope, kind, at+" step "+text(step, "name")+" work "+field)
		if err != nil {
			return err
		}
		work.set(field, compiled)
	}
	return nil
}

package ontology

import (
	"encoding/json"
	"fmt"
	"slices"

	"platformserver/platform"
	"platformserver/services/resources/publication"
)

func CheckWorkRoutes(object Object) error {
	var checkSteps func(Action, []platform.TxnStep, string) error
	checkSteps = func(action Action, steps []platform.TxnStep, loop string) error {
		for _, step := range steps {
			if step.Work != nil && step.Work.Dispatch {
				if err := checkWorkRoute(object, action, step, loop); err != nil {
					return fmt.Errorf("%s.%s: %w", object.Type(), action.Name, err)
				}
			}
			if step.ForEach != nil {
				if err := checkSteps(action, step.ForEach.Steps, "forEach"); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, action := range object.Actions {
		if action.Transaction == nil {
			continue
		}
		if err := checkSteps(action, action.Transaction.Steps, ""); err != nil {
			return err
		}
	}
	return nil
}

func workRouteKey(w *platform.TxnWork) string {
	var key string
	if w != nil && w.Key != nil && w.Key.Kind == "text" && w.Key.Lit != nil && w.Key.Op == "" {
		_ = json.Unmarshal(w.Key.Lit.Value, &key)
	}
	return key
}

func isSubjectWork(step platform.TxnStep, typ string) bool {
	return step.Target == (platform.TxnRef{}) || step.Target == (platform.TxnRef{Type: typ, ID: "$subject"})
}

func checkWorkRoute(object Object, action Action, step platform.TxnStep, loop string) error {
	w := step.Work
	key := workRouteKey(w)
	if loop != "" || !publication.ValidName(key) || !isSubjectWork(step, object.Type()) {
		return fmt.Errorf("dispatch uses one literal duty key on its subject, not an inner loop or another record")
	}
	if w.Close {
		if step.When != nil || len(w.Next) != 0 {
			return fmt.Errorf("a finishing action must close its duty unconditionally on success")
		}
		return nil
	}
	if w.Body != nil && w.Body.Lit == nil {
		return fmt.Errorf("dispatch instructions must not copy record fields; open the authoritative record for values")
	}
	if len(w.Next) == 0 || len(w.Next) > 8 {
		return fmt.Errorf("dispatch needs the business action that can actually finish the duty")
	}
	seen := map[string]bool{}
	for _, next := range w.Next {
		idx := slices.IndexFunc(object.Actions, func(a Action) bool { return a.Name == next })
		if !publication.ValidName(next) || idx < 0 || next == action.Name || seen[next] {
			return fmt.Errorf("dispatch needs distinct, declared follow-up actions; %q is not one", next)
		}
		seen[next] = true
		receiver := object.Actions[idx]
		if receiver.ConfirmationOnly || receiver.Transaction == nil || !slices.ContainsFunc(receiver.Transaction.Steps, func(s platform.TxnStep) bool {
			return s.Kind == "work" && s.Work != nil && s.Work.Dispatch && s.Work.Close && s.When == nil && isSubjectWork(s, object.Type()) && workRouteKey(s.Work) == key
		}) {
			return fmt.Errorf("follow-up %q must close duty %q in the same accepted business action", next, key)
		}
		if w.Structure == "" && w.Role != "" && len(receiver.Roles) > 0 && !slices.Contains(receiver.Roles, w.Role) && !slices.Contains(receiver.Roles, platform.AnyMember) {
			return fmt.Errorf("role %q cannot run its follow-up action %q", w.Role, next)
		}
	}
	return nil
}

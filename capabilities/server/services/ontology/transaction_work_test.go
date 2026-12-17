package ontology

import (
	"strings"
	"testing"

	"platformserver/platform"
)

func TestWorkRouteStaticClosureAndRoleGuards(t *testing.T) {
	lit := func(s string) *platform.Expr {
		return &platform.Expr{Kind: "text", Lit: &platform.ExprLiteral{Value: platform.Raw(s)}}
	}
	validObject := func() Object {
		return Object{
			Namespace: "ops",
			Name:      "ticket",
			Title:     "Ticket",
			Actions: []Action{
				{
					Name:  "dispatch",
					Title: "Dispatch",
					Roles: []string{"dispatcher"},
					Transaction: &platform.BusinessTxn{
						Subject: "ops.ticket",
						Steps: []platform.TxnStep{{
							Name:   "duty",
							Kind:   "work",
							Target: platform.TxnRef{Type: "ops.ticket", ID: "$subject"},
							Work: &platform.TxnWork{
								Dispatch: true,
								Key:      lit("review"),
								Role:     "reviewer",
								Body:     lit("Review the held item"),
								Next:     []string{"finish"},
							},
						}},
					},
				},
				{
					Name:  "finish",
					Title: "Finish",
					Roles: []string{"reviewer"},
					Transaction: &platform.BusinessTxn{
						Subject: "ops.ticket",
						Steps: []platform.TxnStep{{
							Name:   "closeduty",
							Kind:   "work",
							Target: platform.TxnRef{Type: "ops.ticket", ID: "$subject"},
							Work: &platform.TxnWork{
								Dispatch: true,
								Close:    true,
								Key:      lit("review"),
							},
						}},
					},
				},
			},
		}
	}

	if err := CheckWorkRoutes(validObject()); err != nil {
		t.Fatalf("valid routed work object rejected: %v", err)
	}

	missingClose := validObject()
	missingClose.Actions[1].Transaction.Steps = nil
	if err := CheckWorkRoutes(missingClose); err == nil || !strings.Contains(err.Error(), `must close duty "review"`) {
		t.Fatalf("expected missing close rejection, got %v", err)
	}

	conditionalClose := validObject()
	whenExpr := platform.ExprReference("boolean", "flag")
	conditionalClose.Actions[1].Transaction.Steps[0].When = &whenExpr
	if err := CheckWorkRoutes(conditionalClose); err == nil || !strings.Contains(err.Error(), `must close duty "review"`) {
		t.Fatalf("expected conditional follow-up close rejection, got %v", err)
	}
	standaloneConditional := Object{
		Namespace: "ops", Name: "ticket", Title: "Ticket",
		Actions: []Action{conditionalClose.Actions[1]},
	}
	if err := CheckWorkRoutes(standaloneConditional); err == nil || !strings.Contains(err.Error(), "unconditionally") {
		t.Fatalf("expected standalone conditional close rejection, got %v", err)
	}

	roleMismatch := validObject()
	roleMismatch.Actions[1].Roles = []string{"auditor"}
	if err := CheckWorkRoutes(roleMismatch); err == nil || !strings.Contains(err.Error(), `role "reviewer" cannot run`) {
		t.Fatalf("expected role mismatch rejection, got %v", err)
	}

	copiedBody := validObject()
	bodyRef := platform.ExprReference("text", "title")
	copiedBody.Actions[0].Transaction.Steps[0].Work.Body = &bodyRef
	if err := CheckWorkRoutes(copiedBody); err == nil || !strings.Contains(err.Error(), "must not copy record fields") {
		t.Fatalf("expected field-copying body rejection, got %v", err)
	}

	inLoop := validObject()
	step := inLoop.Actions[0].Transaction.Steps[0]
	inLoop.Actions[0].Transaction.Steps = []platform.TxnStep{{
		Name:    "loop",
		Kind:    "foreach",
		ForEach: &platform.TxnForEach{Steps: []platform.TxnStep{step}},
	}}
	if err := CheckWorkRoutes(inLoop); err == nil || !strings.Contains(err.Error(), "inner loop") {
		t.Fatalf("expected inner-loop dispatch rejection, got %v", err)
	}
}

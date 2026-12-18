package transport

import (
	"platformserver/platform"
	"testing"
)

func TestTranslateViewReportsPreservesOpaqueViewKeys(t *testing.T) {
	tr := NewTranslator(
		func() []platform.Service { return nil },
		nil,
		nil,
		platform.Languages{
			"zh-CN": {
				"Chart of accounts": "会计科目表",
				"Account type":      "科目类型",
				"Profit and loss":   "利润表",
				"Income summary":    "损益汇总",
			},
		},
	)
	entity := map[string]any{
		"type":     "sample.account",
		"title":    "Chart of accounts",
		"standard": true,
		"fields":   []any{map[string]any{"name": "kind", "title": "Account type"}},
		"view": map[string]any{
			"group":   "Account type",
			"columns": []any{"name", "kind"},
			"reports": []any{
				map[string]any{
					"name":        "pnl",
					"title":       "Profit and loss",
					"description": "Income summary",
					"group":       "Account type",
				},
			},
		},
	}
	got, _ := tr.TranslateInApp(entity, "sample", "zh-CN").(map[string]any)
	if got["title"] != "会计科目表" {
		t.Fatalf("expected translated entity title, got %#v", got["title"])
	}
	view, _ := got["view"].(map[string]any)
	if view["group"] != "Account type" {
		t.Fatalf("expected opaque view.group to stay untouched, got %#v", view["group"])
	}
	reports, _ := view["reports"].([]any)
	if len(reports) != 1 {
		t.Fatalf("expected 1 report, got %d", len(reports))
	}
	rep, _ := reports[0].(map[string]any)
	if rep["title"] != "利润表" || rep["description"] != "损益汇总" {
		t.Fatalf("expected translated report title/description, got %#v", rep)
	}
	if rep["group"] != "Account type" {
		t.Fatalf("expected structural report.group to stay untouched, got %#v", rep["group"])
	}
}

package main

import (
	"fmt"
	"platformserver/services/ontology"
	"slices"
	"strings"
	"testing"
)

func TestReservedObjectActions(t *testing.T) {
	for _, name := range []string{"create", "edit", "archive", "restore", "reverse", "publish"} {
		t.Run(name, func(t *testing.T) {
			body, err := parseJSON([]byte(fmt.Sprintf(`{"namespace":"sample","name":"entry","title":"Entry","actions":[{"name":%q,"title":"Reserved","transaction":{}}]}`, name)))
			if err != nil {
				t.Fatal(err)
			}
			err = checkObjectActions(asObject(body))
			if err == nil || !strings.Contains(err.Error(), "sample.entry") || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "rename") {
				t.Fatalf("reserved action diagnostic: %v", err)
			}
		})
	}
}

func TestAskObjectActions(t *testing.T) {
	valid, err := parseJSON([]byte(`{
		"namespace":"sample","name":"lead","title":"Lead",
		"fields":[{"name":"title","title":"Title","type":"text","required":true}],
		"states":[{"name":"open","title":"Open"}],
		"access":[{"role":"manager","read":"all","create":true,"edit":true,"archive":true}],
		"ask":{"archive":"Removes from active lists."},
		"actions":[
			{"name":"dial","title":"Call","from":["open"],"ask":"Places an outbound call.","transaction":{"steps":[{"name":"s","kind":"update","target":{"type":"sample.lead","id":"$subject"},"changes":[{"field":"title","expr":{"kind":"text","lit":{"value":"called"}}}]}]}},
			{"name":"ping","title":"Ping","from":["open"],"ask":true,"transaction":{"steps":[{"name":"s","kind":"update","target":{"type":"sample.lead","id":"$subject"},"changes":[{"field":"title","expr":{"kind":"text","lit":{"value":"pinged"}}}]}]}}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := checkObjectActions(asObject(valid)); err != nil {
		t.Fatalf("valid ask rejected: %v", err)
	}

	for _, tc := range []struct {
		name string
		raw  string
		want string
	}{
		{"empty-reason", `{"namespace":"sample","name":"lead","title":"Lead","states":[{"name":"open","title":"Open"}],"actions":[{"name":"dial","title":"Call","from":["open"],"ask":"  ","transaction":{"steps":[]}}]}`, "ask"},
		{"bad-standard-key", `{"namespace":"sample","name":"lead","title":"Lead","access":[{"role":"manager","read":"all","archive":true}],"ask":{"delete":true}}`, "delete"},
		{"disabled-archive", `{"namespace":"sample","name":"lead","title":"Lead","access":[{"role":"manager","read":"all"}],"ask":{"archive":true}}`, "archive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := parseJSON([]byte(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			err = checkObjectActions(asObject(body))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q error, got %v", tc.want, err)
			}
		})
	}
}

func TestManualTextReleaseGate(t *testing.T) {
	old := ontology.Object{Name: "order", Namespace: "sample", Fields: []ontology.Field{
		{Name: "note", Type: "text"}, {Name: "item", Type: "reference", Ref: "item.master"}, {Name: "number", Type: "text", ReadOnly: true},
	}}
	current := old
	current.Fields = slices.Clone(old.Fields)
	if err := checkNewManualText(current, &old); err != nil {
		t.Fatal(err)
	}
	current.Fields = append(current.Fields, ontology.Field{Name: "newnote", Type: "text"})
	if err := checkNewManualText(current, &old); err == nil || !strings.Contains(err.Error(), "newnote") {
		t.Fatalf("unclassified text accepted: %v", err)
	}
	current.Fields[3].SourceType = "user-input"
	if err := checkNewManualText(current, &old); err != nil {
		t.Fatal(err)
	}
	current.Fields[1].Type = "text"
	current.Fields[1].Ref = ""
	current.Fields[1].SourceType = "external-input"
	if err := checkNewManualText(current, &old); err == nil || !strings.Contains(err.Error(), "downgraded") {
		t.Fatalf("reference downgrade accepted: %v", err)
	}
	current.Fields[1] = old.Fields[1]
	current.Fields[2].ReadOnly = false
	if err := checkNewManualText(current, &old); err == nil || !strings.Contains(err.Error(), "number") {
		t.Fatalf("new manual input accepted: %v", err)
	}
}

func TestManualActionReleaseGate(t *testing.T) {
	old := ontology.Object{Name: "entry", Namespace: "sample", Actions: []ontology.Action{{Name: "submit", Inputs: []ontology.Input{{Name: "note", Type: "text"}, {Name: "material", Type: "reference", Ref: "item.master"}}}}}
	current := old
	current.Actions = slices.Clone(old.Actions)
	current.Actions[0].Inputs = slices.Clone(old.Actions[0].Inputs)
	current.Actions[0].Inputs = append(current.Actions[0].Inputs, ontology.Input{Name: "extra", Type: "text"})
	if err := checkNewManualText(current, &old); err == nil || !strings.Contains(err.Error(), "submit.extra") {
		t.Fatalf("new text accepted: %v", err)
	}
	current.Actions[0].Inputs[2].SourceType = "user-input"
	if err := checkNewManualText(current, &old); err != nil {
		t.Fatal(err)
	}
	current.Actions[0].Inputs[1] = ontology.Input{Name: "material", Type: "text", SourceType: "external-input"}
	if err := checkNewManualText(current, &old); err == nil || !strings.Contains(err.Error(), "downgraded") {
		t.Fatalf("reference downgrade accepted: %v", err)
	}
}

func TestManualInputGateRetainsDeclaredReferences(t *testing.T) {
	old := ontology.Object{Name: "entry", Namespace: "sample", Fields: []ontology.Field{{Name: "item", Type: "reference", Ref: "item.master"}}, Actions: []ontology.Action{{Name: "post", Inputs: []ontology.Input{{Name: "item", Type: "text", Ref: "item.master"}}}}}
	current := old
	current.Fields = slices.Clone(old.Fields)
	current.Access = []ontology.Access{{Role: "reader", Read: "all"}}
	current.Fields[0] = ontology.Field{Name: "item", Type: "text", SourceType: "external-input"}
	if err := checkNewManualText(current, &old); err == nil {
		t.Fatal("read-only access bypassed reference downgrade check")
	}
	current.Fields = old.Fields
	current.Actions = slices.Clone(old.Actions)
	current.Actions[0].Inputs = []ontology.Input{{Name: "item", Type: "text", SourceType: "user-input"}}
	if err := checkNewManualText(current, &old); err == nil {
		t.Fatal("action static reference downgraded")
	}
}

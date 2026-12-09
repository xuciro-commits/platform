package actions

import (
	"platformserver/platform"
	"testing"
)

func TestDiscoveryPreservesReferenceSemanticsWithoutMutatingAcceptedPayload(t *testing.T) {
	payload := []platform.Field{
		{Name: "material", Type: "string"},
		{Name: "sourcekind", Type: "string"},
		{Name: "sourceid", Type: "string"},
		{Name: "lines", Type: "lines", Fields: []platform.Field{{Name: "unit", Type: "string"}}},
	}
	fields := []platform.FieldInfo{
		{Name: "material", Type: "reference", Ref: "item.master"},
		{Name: "sourcekind", Type: "text"},
		{Name: "sourceid", Type: "text", RefType: "sourcekind"},
		{Name: "lines", Type: "lines", Fields: []platform.FieldInfo{{Name: "unit", Type: "reference", Ref: "uom.unit"}}},
	}
	visible := describeInputReferences(payload, fields)
	if visible[0].Ref != "item.master" || visible[2].RefType != "sourcekind" || visible[3].Fields[0].Ref != "uom.unit" {
		t.Fatalf("reference semantics lost: %+v", visible)
	}
	if payload[0].Ref != "" || payload[2].RefType != "" || payload[3].Fields[0].Ref != "" {
		t.Fatal("accepted schema mutated")
	}
	schema := platform.ActionInputSchema(platform.Action{Payload: visible}, nil, nil)
	props := schema["properties"].(map[string]any)
	if props["sourceid"].(map[string]any)["x-platform-reference-type-field"] != "sourcekind" || props["material"].(map[string]any)["x-platform-reference"] != "item.master" {
		t.Fatalf("MCP schema lost references: %+v", props)
	}
}

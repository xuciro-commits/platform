package delegation

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
)

type stubAgentHost struct {
	entities map[string]platform.RecordTypeInfo
	records  map[string][]map[string]any
	units    map[string][]string
}

func (s stubAgentHost) Apps() []platform.Service          { return nil }
func (s stubAgentHost) App(string) platform.Service       { return nil }
func (s stubAgentHost) AppIDs() []string                  { return nil }
func (s stubAgentHost) Manifest(string) platform.Manifest { return platform.Manifest{} }
func (s stubAgentHost) Automation(c platform.Caller, _ string) platform.Caller {
	return c
}
func (s stubAgentHost) Member(id string) (platform.Member, bool) {
	return platform.Member{ID: id}, true
}
func (s stubAgentHost) ActiveRelease() string      { return "r1" }
func (s stubAgentHost) AgentSuspended(string) bool { return false }
func (s stubAgentHost) PermittedActions(platform.Member) []string {
	return nil
}
func (s stubAgentHost) LoadDelegationRecords(_ platform.Member, object string, _ json.RawMessage, _ time.Time) []map[string]any {
	return s.records[object]
}
func (s stubAgentHost) Entity(typ string) (platform.RecordTypeInfo, bool) {
	info, ok := s.entities[typ]
	return info, ok
}
func (s stubAgentHost) EventHops() int { return 0 }
func (s stubAgentHost) Units(party, _ string, _ platform.Date) []string {
	return s.units[party]
}

func TestChannelAgentFailClosedD5AndOrgUnit(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	disallowAI := false
	allowAI := true
	host := stubAgentHost{
		entities: map[string]platform.RecordTypeInfo{
			"doc.item": {
				App:  "doc",
				Type: "doc.item",
				Fields: []platform.FieldInfo{
					{Name: "title", Type: "text", AIInput: &allowAI},
					{Name: "secretMargin", Type: "decimal", AIInput: &disallowAI},
				},
			},
		},
		records: map[string][]map[string]any{
			"doc.item": {
				{"id": "ITEM-1", "title": "Widget Batch", "secretMargin": 42.5, "undeclared": "leak"},
			},
			"unknown.kind": {
				{"id": "U-1", "rawToken": "must-never-leak"},
			},
		},
		units: map[string][]string{
			"member:alice": {"ENG-UNIT"},
		},
	}

	member := platform.Member{ID: "alice", Roles: map[string]string{"doc": "user"}}
	unknownClean := SanitizeRecordForAI(host, member, "unknown.kind", map[string]any{"id": "U-1", "rawToken": "must-never-leak"})
	if len(unknownClean) != 1 || unknownClean["id"] != "U-1" {
		t.Fatalf("unknown entity type must fail closed to id only, got %+v", unknownClean)
	}

	privCh := runtimeprotocol.WorkChannel{
		Record:  platform.Record{ID: "ch-eng"},
		Name:    "eng-private",
		Kind:    "private",
		OrgUnit: "ENG-UNIT",
	}
	if !canDelegatorReadChannel(host, privCh, "alice", now) {
		t.Fatal("expected orgUnit member alice to read private channel")
	}
	if canDelegatorReadChannel(host, privCh, "outsider", now) {
		t.Fatal("expected non-orgUnit member outsider to be denied private channel")
	}

	ctxText := FormatChannelAgentContext(host, member, privCh, []runtimeprotocol.WorkMessage{
		{
			Record:  platform.Record{ID: "m-1"},
			Channel: "ch-eng",
			Seq:     1,
			By:      "alice",
			At:      now,
			Body:    "Review #doc.item/ITEM-1 and #unknown.kind/U-1",
			Refs:    []string{"doc.item/ITEM-1", "unknown.kind/U-1"},
		},
	}, now)
	if !strings.HasPrefix(ctxText, "资料:\n") {
		t.Fatalf("expected 资料:\\n prefix, got %q", ctxText)
	}
	if strings.Contains(ctxText, "secretMargin") || strings.Contains(ctxText, "42.5") || strings.Contains(ctxText, "must-never-leak") || strings.Contains(ctxText, "undeclared") {
		t.Fatalf("D5 or unknown field leaked into AI context: %s", ctxText)
	}
	if !strings.Contains(ctxText, "Widget Batch") {
		t.Fatalf("expected readable field title in AI context: %s", ctxText)
	}
}

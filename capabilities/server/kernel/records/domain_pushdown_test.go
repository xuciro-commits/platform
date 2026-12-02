package records

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"platformserver/platform"
)

type pushdownSample struct {
	platform.Record
	State        string `json:"state"`
	DelegationID string `json:"delegationId"`
	Day          string `json:"day"`
}

func TestDomainEqualityAndSetPushdown(t *testing.T) {
	info := platform.RecordTypeInfo{
		Type: "agent.delegation.job",
		Go:   reflect.TypeFor[pushdownSample](),
		Fields: []platform.FieldInfo{
			{Name: "state", Type: "choice", Choices: []string{"queued", "claimed", "done"}, Index: []int{1}},
			{Name: "delegationId", Type: "text", Index: []int{2}},
			{Name: "day", Type: "text", Index: []int{3}},
		},
	}

	eqFilter, err := CompileDomain(info, json.RawMessage(`[["delegationId","=","DLG-1"],["day","=","2026-10-25"]]`))
	if err != nil {
		t.Fatalf("CompileDomain equality failed: %v", err)
	}
	if got := eqFilter.Pushdown(); len(got) != 2 ||
		!slices.Equal(got[0].Path, []string{"value", "day"}) || !slices.Equal(got[0].Values, []string{"2026-10-25"}) ||
		!slices.Equal(got[1].Path, []string{"value", "delegationId"}) || !slices.Equal(got[1].Values, []string{"DLG-1"}) {
		t.Fatalf("expected 2 SQL pushdown filters for text equality, got %+v", got)
	}

	inFilter, err := CompileDomain(info, json.RawMessage(`[["state","in",["claimed","queued"]]]`))
	if err != nil {
		t.Fatalf("CompileDomain in failed: %v", err)
	}
	if got := inFilter.Pushdown(); len(got) != 1 ||
		!slices.Equal(got[0].Path, []string{"value", "state"}) || !slices.Equal(got[0].Values, []string{"claimed", "queued"}) {
		t.Fatalf("expected SQL pushdown filter for choice in-set, got %+v", got)
	}
}

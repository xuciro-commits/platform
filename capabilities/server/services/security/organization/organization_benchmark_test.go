package organization

import (
	"bytes"
	"strconv"
	"testing"
)

func BenchmarkEnterpriseFork1000(b *testing.B) {
	e := &Enterprise{model: Model{UAF: "UAF"}}
	for i := 0; i < 1000; i++ {
		id := strconv.Itoa(i)
		e.model.Elements = append(e.model.Elements, Element{ID: id, Name: "Element " + id, Properties: map[string]any{"category": "group", "nested": map[string]any{"value": float64(i)}}})
	}
	want, err := e.AcceptedState()
	if err != nil {
		b.Fatal(err)
	}
	check, err := e.Fork(nil)
	if err != nil {
		b.Fatal(err)
	}
	fork := check.(*Enterprise)
	got, err := fork.AcceptedState()
	if err != nil || !bytes.Equal(want, got) {
		b.Fatal("fork bytes differ", err)
	}
	fork.model.Elements[0].Properties["nested"].(map[string]any)["value"] = float64(-1)
	actual, err := e.AcceptedState()
	if err != nil || !bytes.Equal(want, actual) {
		b.Fatal("fork mutated source", err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := e.Fork(nil); err != nil {
			b.Fatal(err)
		}
	}
}

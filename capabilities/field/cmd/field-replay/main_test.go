package main

import (
	"bytes"
	"encoding/json"
	"os"
	"platformfield"
	"testing"
)

func TestReplay(t *testing.T) {
	data, err := os.ReadFile("../../testdata/dock.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(data, []byte("\n"))
	for _, tt := range []struct {
		name   string
		input  []byte
		state  field.State
		reason field.Reason
	}{
		{"stable", data, field.Captured, ""},
		{"incomplete", bytes.Join(lines[:4], nil), field.Collecting, ""},
		{"gap", bytes.Replace(data, lines[3], nil, 1), field.Review, field.MissingSamples},
		{"missing value", bytes.Replace(data, []byte(`"value":"49995",`), nil, 1), "", ""},
		{"invalid header", []byte("{}"), "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			err := replay(bytes.NewReader(tt.input), &out)
			if tt.state == "" {
				if err == nil || out.Len() != 0 {
					t.Fatal("invalid input produced evidence")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var r field.Result
			if err := json.Unmarshal(out.Bytes(), &r); err != nil {
				t.Fatal(err)
			}
			if r.State != tt.state || r.Reason != tt.reason {
				t.Fatalf("unexpected replay result: %+v", r)
			}
			if r.State == field.Captured && (r.Last.Value != 50000 || r.Count != 4) {
				t.Fatalf("bad capture: %+v", r)
			}
		})
	}
}

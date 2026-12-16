package expr

import (
	"testing"
	"time"
)

func TestDiffMillis(t *testing.T) {
	p, err := Compile(Expr{Kind: "integer", Op: "diff-millis", Args: []Expr{{Ref: "end", Kind: "datetime"}, {Ref: "start", Kind: "datetime"}}}, Schema{Refs: map[string]Type{"start": {Kind: "datetime"}, "end": {Kind: "datetime"}}})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Unix(1800000000, 999900000)
	for delta, want := range map[time.Duration]string{299999 * time.Microsecond: "299", 300 * time.Millisecond: "300", -299999 * time.Microsecond: "-299"} {
		r, err := p.Eval(Context{Refs: map[string]Value{"start": TimeValue(start), "end": TimeValue(start.Add(delta))}})
		if err != nil || string(r.Value.Data) != want {
			t.Fatalf("%v: %s, %v", delta, r.Value.Data, err)
		}
	}
}

package packages

import "testing"

func TestFieldReviewComparesChoiceValues(t *testing.T) {
	before := []byte(`{"fields":[{"name":"kind","type":"choice","choices":"one:A & B,two:C","title":"A & B"}]}`)
	escaped := []byte(`{"fields":[{"name":"kind","type":"choice","choices":"one:A \u0026 B,two:C","title":"A \u0026 B"}]}`)
	if got := diffObjectFields("test", before, escaped, true); len(got) != 0 {
		t.Fatalf("equivalent JSON blocked the upgrade: %+v", got)
	}
	removed := []byte(`{"fields":[{"name":"kind","type":"choice","choices":"two:C","title":"A & B"}]}`)
	if got := diffObjectFields("test", before, removed, true); len(got) != 1 || !got[0].Incompatible {
		t.Fatalf("removed option was not reported: %+v", got)
	}
}

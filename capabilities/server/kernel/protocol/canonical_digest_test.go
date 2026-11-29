package protocol

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

// referenceDigest is the definition the accepted format's digests were written with:
// encoding/json re-encodes the decoded value with sorted keys and literal numbers.
func referenceDigest(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	var normalized any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&normalized); err != nil {
		return "", err
	}
	canonical, err := json.Marshal(normalized)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func TestCanonicalDigestMatchesReference(t *testing.T) {
	for _, raw := range []string{
		`{"z":1,"a":"hello","m":[true,false,null,3.14]}`,
		`{"b": 2, "a": "A<>&", "b": 99, "nested": {"y": [1e10, -0, 0.00010], "x": ""}}`,
		`{"emoji":"🚀","lineSep":"  ","escaped":"quote\"slash\\tab\t"}`,
		`{"version":8,"kind":"record-batch","raw":{"z":[3,2,1],"a":{"k2":"v2","k1":"v1"}}}`,
		`[1E+2,-1.5e-7,12345678901234567890123]`, `"\xff\xfe"`, `{"":"","a\"b":"\\/"}`, `[]`, `{}`,
	} {
		got, err := CanonicalDigest(json.RawMessage(raw))
		want, wantErr := referenceDigest(json.RawMessage(raw))
		if (err != nil) != (wantErr != nil) || got != want {
			t.Fatalf("%q: got (%q, %v), want (%q, %v)", raw, got, err, want, wantErr)
		}
	}
}

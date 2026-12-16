package control

import (
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"strings"
	"testing"
	"time"
)

type testSessions struct {
	protocol.IdentitySessions
	tokens map[string]*Token
}

func (s testSessions) Minted(id, member string, now time.Time) (string, bool) {
	t := s.tokens[id]
	return id, t != nil && t.Member == member
}
func (s testSessions) MemberByToken(id string, now time.Time) (platform.Member, bool) {
	t := s.tokens[id]
	if t == nil {
		return platform.Member{}, false
	}
	return platform.Member{ID: t.Member, Scopes: t.Scopes}, true
}
func TestFieldLink(t *testing.T) {
	UseTokenKey([]byte(strings.Repeat("t", 32)))
	defer UseTokenKey(nil)
	at := time.Unix(1800000000, 0)
	d := testSessions{tokens: make(map[string]*Token)}
	d.tokens["t"] = &Token{ID: "t", Member: "device", Issued: at, Change: "one", Scopes: []string{"field.measurement.capture", "field.binding:B1"}}
	pairs := NewFieldPairs()
	code, err := pairs.Start(d, "acme", platform.Member{ID: "device"}, "t", "B1", at)
	if err != nil {
		t.Fatal(err)
	}
	if pairs.Take("other", code, at) != "" {
		t.Fatal("cross tenant")
	}
	secret := pairs.Take("acme", code, at.Add(179*time.Second))
	if secret == "" || pairs.Take("acme", code, at) != "" {
		t.Fatal("code not single use")
	}
	if _, ok := d.MemberByToken(secret, at); ok {
		t.Fatal("device can use general API")
	}
	if m, ok := FieldMember(d, "acme", secret, at); !ok || m.ID != "device" {
		t.Fatal("device rejected")
	}
	delete(d.tokens, "t")
	if _, ok := FieldMember(d, "acme", secret, at); ok {
		t.Fatal("revoked device")
	}
	d.tokens["t2"] = &Token{ID: "t2", Member: "device", Issued: at, Change: "two", Scopes: []string{"field.measurement.capture", "field.binding:B1"}}
	code, err = pairs.Start(d, "acme", platform.Member{ID: "device"}, "t2", "B1", at)
	if err != nil || pairs.Take("acme", code, at.Add(180*time.Second)) != "" {
		t.Fatal("expiry", err)
	}
}

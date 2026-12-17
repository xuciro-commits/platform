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

func TestFieldGrantHasNoIncidentReviewAuthority(t *testing.T) {
	UseTokenKey([]byte(strings.Repeat("m", 32)))
	defer UseTokenKey(nil)
	now := time.Unix(1800000000, 0)
	m := platform.Member{ID: "meter"}
	token := &Token{ID: "scope", Member: m.ID, Issued: now, Scopes: []string{"field.measurement.capture", "field.binding:WP", "field.incident.create", "field.incident.recoverlink"}}
	sessions := testSessions{tokens: map[string]*Token{token.ID: token}}
	pairs := NewFieldPairs()
	code, err := pairs.Start(sessions, "plant", m, token.ID, "WP", now)
	if err != nil {
		t.Fatal(err)
	}
	credential := pairs.Take("plant", code, now)
	bound, ok := FieldMember(sessions, "plant", credential, now)
	if !ok || !bound.InScope("field.incident.create") || bound.InScope("field.incident.inspect") || bound.InScope("field.incident.verify") {
		t.Fatal("instrument scope")
	}
	for _, scope := range []string{"field.incident.verify", "field.incident.*", "*"} {
		token.Scopes[3] = scope
		if _, err := pairs.Start(sessions, "plant", m, token.ID, "WP", now); err == nil {
			t.Fatal("unsafe additional scope", scope)
		}
	}
}

func TestActuatorGrantHasNoHumanOrMeterPrivileges(t *testing.T) {
	UseTokenKey([]byte(strings.Repeat("x", 32)))
	defer UseTokenKey(nil)
	now := time.Unix(1800000000, 0)
	actor := platform.Member{ID: "terminal"}
	tkn := &Token{ID: "T", Member: actor.ID, Issued: now, Scopes: []string{"field.execution.take", "field.endpoint:A", "field.execution.rejectjob", "field.execution.result", "field.execution.scan"}}
	sessions := testSessions{tokens: map[string]*Token{"T": tkn}}
	pairs := NewFieldPairs()
	if _, err := pairs.Start(sessions, "plant", actor, "T", "endpoint:B", now); err == nil {
		t.Fatal("paired another device")
	}
	if _, err := pairs.Start(sessions, "plant", actor, "T", "A", now); err == nil {
		t.Fatal("actuator paired as a meter")
	}
	code, err := pairs.Start(sessions, "plant", actor, "T", "endpoint:A", now)
	if err != nil {
		t.Fatal(err)
	}
	grant := pairs.Take("plant", code, now)
	m, ok := FieldMember(sessions, "plant", grant, now)
	if !ok || m.InScope("field.execution.inspect") || m.InScope("field.measurement.capture") || m.InScope("field.endpoint.enable") || m.PairedDevice {
		t.Fatal("wrong device scope")
	}
	tkn.Scopes[4] = "field.execution.inspect"
	if _, err := pairs.Start(sessions, "plant", actor, "T", "endpoint:A", now); err == nil {
		t.Fatal("inspection role in actuator grant")
	}
}

package actions

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"slices"
	"strings"
	"sync"
	"time"
)

const IdentityMailID = "host:identity-mail"

var (
	defaultIdentityMailMu sync.RWMutex
	defaultIdentityMail   protocol.MailChannel
)

func SetDefaultIdentityMail(ch protocol.MailChannel) {
	defaultIdentityMailMu.Lock()
	defaultIdentityMail = ch
	defaultIdentityMailMu.Unlock()
}

func IdentityMailEndpoint() (Endpoint, bool) {
	raw := os.Getenv("PLATFORM_IDENTITY_SMTP_URL")
	from := os.Getenv("PLATFORM_IDENTITY_SMTP_FROM")
	if raw == "" {
		defaultIdentityMailMu.RLock()
		fallback := defaultIdentityMail
		defaultIdentityMailMu.RUnlock()
		if fallback.URL == "" {
			return Endpoint{}, false
		}
		return Endpoint{
			ID:            IdentityMailID,
			Kind:          "email",
			URL:           fallback.URL,
			From:          cmp.Or(fallback.From, "noreply@platform.local"),
			Secret:        fallback.Secret,
			Notifications: []string{"platform"},
			AllowPrivate:  fallback.AllowPrivate,
			OperatorOwned: true,
		}, true
	}
	u, err := url.Parse(raw)
	address, addressErr := mail.ParseAddress(from)
	if err != nil || u.Scheme != "smtp" || u.Hostname() == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || addressErr != nil || address.Address != from {
		return Endpoint{}, false
	}
	if u.User != nil {
		if _, ok := u.User.Password(); ok || u.User.Username() == "" || os.Getenv("PLATFORM_IDENTITY_SMTP_PASSWORD") == "" {
			return Endpoint{}, false
		}
	}
	return Endpoint{ID: IdentityMailID, Kind: "email", URL: raw, From: from, Notifications: []string{"platform"}, AllowPrivate: os.Getenv("PLATFORM_IDENTITY_SMTP_ALLOW_PRIVATE") == "1", OperatorOwned: true}, true
}

func InvitationMail(app, key string) bool {
	return app == "platform" && strings.HasPrefix(key, "invite:")
}

func IdentityMailEndpoints(existing []Endpoint) []Endpoint {
	out := slices.DeleteFunc(slices.Clone(existing), func(ep Endpoint) bool { return ep.ID == IdentityMailID })
	if ep, ok := IdentityMailEndpoint(); ok {
		return append(out, ep)
	}
	return out
}

func invitationAddress(subjects []string) string {
	for _, subject := range subjects {
		if email, ok := strings.CutPrefix(subject, "user:"); ok {
			return email
		}
	}
	return ""
}

func IdentityMailReach(n platform.Notification, to protocol.Reach, owner protocol.IdentityProfile) protocol.Reach {
	if InvitationMail(n.App, n.Key) && owner != nil {
		to.Address = invitationAddress(owner.Account(n.Member).Subjects)
	}
	return to
}

type onboardingNoCredentials struct{}

func (onboardingNoCredentials) CredentialValue(string, string, string) ([]byte, bool) {
	return nil, false
}
func (onboardingNoCredentials) CredentialHeader(string, string, string) ([]byte, bool) {
	return nil, false
}

func SendOnboardingMail(ch protocol.MailChannel, send func(*http.Request, bool) (*http.Response, error), to, subject, text, id string, now time.Time) error {
	if ch.URL == "" {
		return nil
	}
	raw, _ := json.Marshal(Letter{To: to, Subject: subject, Text: text})
	ep := Endpoint{ID: "idp-mail", Kind: "email", URL: ch.URL, From: cmp.Or(ch.From, "noreply@platform.local"), Secret: ch.Secret, AllowPrivate: ch.AllowPrivate, OperatorOwned: true}
	out := (Transport{Credentials: onboardingNoCredentials{}, Send: send}).Mail(ep, platform.Effect{ID: id, Body: string(raw), At: now}, now)
	if out.Result != "delivered" {
		return fmt.Errorf("%s", cmp.Or(out.Detail, out.Result))
	}
	return nil
}

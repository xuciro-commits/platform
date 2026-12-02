package actions

import (
	"encoding/json"
	"fmt"
	"platformserver/kernel/protocol"
	"slices"
	"strconv"
	"strings"
	"time"

	"platformserver/platform"
)

type DigestWindow struct {
	Kind     string    `json:"kind"`
	Tenant   string    `json:"tenant"`
	Member   string    `json:"member"`
	To       string    `json:"to"`
	Language string    `json:"language,omitempty"`
	Digest   string    `json:"digest"`
	InApp    bool      `json:"inApp,omitempty"`
	Since    time.Time `json:"since"`
	Due      time.Time `json:"due"`
}

func sayOr(say func(lang, s string) string, lang, text string) string {
	if say == nil || text == "" {
		return text
	}
	return say(lang, text)
}

func formatNoticeLetter(tenant, lang string, n platform.Notification, to string, say func(lang, s string) string) Letter {
	text := sayOr(say, lang, n.Body)
	if n.Ref != "" {
		text += "\n\n" + sayOr(say, lang, "About") + ": " + n.Ref
	}
	return Letter{
		To:      to,
		Subject: sayOr(say, lang, n.Title),
		Text:    strings.TrimSpace(text) + "\n\n— " + tenant + " · " + n.App,
	}
}

func PlanMailNotice(tenant string, n platform.Notification, to protocol.Reach, endpoints func() []Endpoint, say func(lang, s string) string, queued func(id string) (Queued, bool)) []platform.Effect {
	var effects []platform.Effect
	address, lang := to.Address, to.Language
	selected := slices.DeleteFunc(slices.Clone(endpoints()), func(ep Endpoint) bool { return ep.ID == IdentityMailID })
	invitation := InvitationMail(n.App, n.Key)
	if invitation {
		to.Mail = true
		if ep, ok := IdentityMailEndpoint(); ok {
			selected = []Endpoint{ep}
		}
	}
	if address == "" || !to.Mail {
		return effects
	}
	due := to.Due(n.At)
	if invitation {
		due = n.At
	}
	batched := !invitation && (to.Digest == "hourly" || to.Digest == "daily") && n.Member != ""
	for _, ep := range selected {
		if ep.Kind != "email" || !slices.Contains(ep.Notifications, n.App) {
			continue
		}
		if batched {
			base := fmt.Sprintf("%s:digest:%s:%s:%d:%s", tenant, n.Member, to.Digest, due.Unix(), ep.ID)
			candidate := base
			covered := false
			if queued != nil {
				for seq := 1; ; seq++ {
					if seq > 1 {
						candidate = fmt.Sprintf("%s#%d", base, seq)
					}
					q, found := queued(candidate)
					if !found {
						break
					}
					var win DigestWindow
					if !q.Sending && !protocol.EffectSettled(q.State) && q.State != "held" &&
						json.Unmarshal([]byte(q.Body), &win) == nil && win.Kind == "digest" && !n.At.Before(win.Since) {
						covered = true
						break
					}
				}
			}
			if covered {
				continue
			}
			body, _ := json.Marshal(DigestWindow{
				Kind:     "digest",
				Tenant:   tenant,
				Member:   n.Member,
				To:       address,
				Language: lang,
				Digest:   to.Digest,
				InApp:    to.InApp,
				Since:    n.At,
				Due:      due,
			})
			effects = append(effects, platform.Effect{
				ID:       candidate,
				App:      "platform",
				Endpoint: ep.ID,
				Event:    "platform/notification-digest",
				Target:   "platform.member/" + n.Member,
				Key:      fmt.Sprintf("%s:%s:%d", n.Member, to.Digest, due.Unix()),
				At:       n.At,
				State:    "pending",
				Due:      due,
				Body:     string(body),
			})
			continue
		}
		letter := formatNoticeLetter(tenant, lang, n, address, say)
		body, _ := json.Marshal(letter)
		effects = append(effects, platform.Effect{
			ID:       fmt.Sprintf("%s:notice:%s:%s", tenant, n.ID, ep.ID),
			Endpoint: ep.ID,
			Event:    n.App + "/notification",
			Target:   n.Ref,
			At:       n.At,
			State:    "pending",
			Due:      due,
			Body:     string(body),
		})
	}
	return effects
}

func resolveMailLetter(ep Endpoint, body string, say func(lang, s string) string, unread func(member string, apps []string, since, due, now time.Time, ignoreBoardRead bool) []platform.Notification, now time.Time) (Letter, bool, error) {
	var probe struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal([]byte(body), &probe) == nil && probe.Kind == "digest" {
		var win DigestWindow
		if err := json.Unmarshal([]byte(body), &win); err != nil || win.To == "" || win.Member == "" || unread == nil {
			return Letter{}, false, fmt.Errorf("invalid digest window")
		}
		candidates := unread(win.Member, ep.Notifications, win.Since, win.Due, now, !win.InApp)
		kept := make([]platform.Notification, 0, len(candidates))
		for _, item := range candidates {
			if !InvitationMail(item.App, item.Key) {
				kept = append(kept, item)
			}
		}
		if len(kept) == 0 {
			return Letter{}, true, nil
		}
		head := sayOr(say, win.Language, "Unread notifications digest")
		subject := head + " (" + strconv.Itoa(len(kept)) + ") — " + win.Tenant
		lines := make([]string, 0, len(kept)+2)
		lines = append(lines, head+" ("+strconv.Itoa(len(kept))+")")
		for i, item := range kept {
			entry := strconv.Itoa(i+1) + ". [" + item.App + "] " + sayOr(say, win.Language, item.Title)
			if detail := strings.TrimSpace(sayOr(say, win.Language, item.Body)); detail != "" {
				entry += "\n   " + detail
			}
			if item.Ref != "" {
				entry += "\n   " + sayOr(say, win.Language, "About") + ": " + item.Ref
			}
			lines = append(lines, entry)
		}
		lines = append(lines, "— "+win.Tenant)
		return Letter{To: win.To, Subject: subject, Text: strings.Join(lines, "\n\n")}, false, nil
	}
	var letter Letter
	if err := json.Unmarshal([]byte(body), &letter); err != nil {
		return Letter{}, false, err
	}
	return letter, false, nil
}

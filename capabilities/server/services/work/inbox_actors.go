package work

import (
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"strings"
)

// Provenance is a read projection of authorized source records. Historical notices
// are immutable; a missing or unreadable source falls back to the application.
func (s InboxSources) enrichActors(items []InboxListItem) {
	type origin struct {
		index   int
		typ, id string
	}
	groups := map[string][]origin{}
	for i, item := range items {
		if item.Note != nil && item.Note.Withheld || item.Task != nil && item.Task.Withheld {
			continue
		}
		typ, id := "", ""
		if item.Task != nil {
			switch item.Intent {
			case "question", "approval":
				typ, id, _ = strings.Cut(item.Ref, "/")
			}
		} else if item.Note != nil && item.Note.Category == protocol.NotificationMention {
			key := item.Note.Key
			if strings.HasPrefix(key, "mention:") || strings.HasPrefix(key, "comment:") {
				_, id, _ = strings.Cut(key, ":")
				typ = protocol.CommentType
			}
		}
		if typ != "" && id != "" {
			groups[typ] = append(groups[typ], origin{index: i, typ: typ, id: id})
		}
	}
	// A page has at most 100 items; each source type is fetched at most once.
	for _, typ := range []string{protocol.CommentType, QuestionType, ApprovalType} {
		origins := groups[typ]
		if len(origins) == 0 {
			continue
		}
		ids := []string{}
		for _, o := range origins {
			ids = append(ids, o.id)
		}
		page, err := s.Records(typ, platform.Query{Domain: platform.Raw([]any{[]any{"id", "in", ids}}), Limit: len(ids)})
		if err != nil {
			continue
		}
		byID := map[string]any{}
		for _, record := range page.Records {
			head, e := inboxDecode[platform.Record](record)
			if e == nil {
				byID[head.ID] = record
			}
		}
		for _, o := range origins {
			raw, ok := byID[o.id]
			if !ok {
				continue
			}
			item := &items[o.index]
			switch typ {
			case protocol.CommentType:
				c, e := inboxDecode[protocol.RecordComment](raw)
				if e == nil && c.Target == item.Ref && c.By != "" && !strings.HasPrefix(c.By, "app:") {
					item.ActorMember = c.By
				}
			case ApprovalType:
				a, e := inboxDecode[protocol.ApprovalRequest](raw)
				if e == nil && a.Requester != "" && !strings.HasPrefix(a.Requester, "app:") {
					item.ActorMember = a.Requester
				}
			case QuestionType:
				q, e := inboxDecode[protocol.AgentQuestion](raw)
				if e == nil && q.Caller != nil && q.Caller.Kind != "" {
					item.ActorKind = "ai"
					item.ActorName = q.Caller.Name
				}
			}
		}
	}
}

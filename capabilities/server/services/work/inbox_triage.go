package work

import (
	"cmp"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
)

const (
	InboxStateType    = "work.inboxstate"
	SchemaInboxTriage = "work.inbox.triage"
	maxInboxItems     = 2000
)

var allowedMutedIntents = []string{"mention", "comment", "watched", "assignment", "system", "alert"}

type InboxItemState struct {
	Key          string    `json:"key"`
	UnreadState  string    `json:"unreadState,omitempty"`
	Archived     bool      `json:"archived,omitempty"`
	SnoozedUntil time.Time `json:"snoozedUntil,omitzero"`
	UpdatedAt    time.Time `json:"updatedAt,omitzero"`
}

type InboxState struct {
	platform.Record
	Member            string           `json:"member"`
	ReadBefore        time.Time        `json:"readBefore,omitzero"`
	ArchiveReadBefore time.Time        `json:"archiveReadBefore,omitzero"`
	Muted             []string         `json:"muted,omitempty"`
	Items             []InboxItemState `json:"items,omitempty"`
}

func inboxStateEntity() platform.RecordType {
	return platform.RecordType{
		Type:  InboxStateType,
		Title: "Inbox state",
		Model: InboxState{},
		Scope: platform.Scope{
			Default:      platform.ScopeOwn,
			Owner:        "member",
			Participants: func(record any) []string { return []string{record.(InboxState).Member} },
		},
	}
}

func inboxTriageActions() []platform.Action {
	return []platform.Action{{
		Schema:      SchemaInboxTriage,
		Target:      InboxStateType,
		New:         true,
		Capability:  "tasks",
		Title:       "Triage inbox",
		Description: "Mark inbox items read or unread, archive or restore them, snooze them until a time, mark all notifications read, or mute passive categories.",
		Roles:       []string{platform.AnyMember},
		Payload: []platform.Field{
			{Name: "item", Type: "string", Description: "Target inbox key (<kind>:<id>)"},
			{Name: "unread", Type: "boolean", Description: "Explicit unread state override"},
			{Name: "archived", Type: "boolean", Description: "Archive or restore the item"},
			{Name: "snoozeUntil", Type: "string", Description: "RFC 3339 wake-up instant, or empty to clear snooze"},
			{Name: "markAllRead", Type: "boolean", Description: "Mark all current notifications as read"},
			{Name: "archiveRead", Type: "boolean", Description: "Archive all currently read notifications"},
			{Name: "muted", Type: "string[]", Description: "Notification intents muted from personal attention"},
		},
	}}
}

func (w *Work) triageInbox(c platform.Caller, s *pb.Submission, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	if s.GetTarget().GetId() != c.ID && !c.Replaying {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	var fields map[string]json.RawMessage
	var input struct {
		Item        string   `json:"item"`
		Unread      *bool    `json:"unread"`
		Archived    *bool    `json:"archived"`
		SnoozeUntil string   `json:"snoozeUntil"`
		MarkAllRead bool     `json:"markAllRead"`
		ArchiveRead bool     `json:"archiveRead"`
		Muted       []string `json:"muted"`
	}
	if json.Unmarshal(s.GetPayload(), &fields) != nil || json.Unmarshal(s.GetPayload(), &input) != nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	_, hasSnooze := fields["snoozeUntil"]
	_, hasMuted := fields["muted"]
	if input.Item == "" && !input.MarkAllRead && !input.ArchiveRead && !hasMuted {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	var snoozeAt time.Time
	if hasSnooze && strings.TrimSpace(input.SnoozeUntil) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(input.SnoozeUntil))
		if err != nil {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		snoozeAt = parsed.UTC()
	}
	if hasMuted {
		for _, intent := range input.Muted {
			if !slices.Contains(allowedMutedIntents, intent) {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
			}
		}
	}

	at := now.UTC()
	id := s.GetTarget().GetId()
	state, _ := platform.Get[InboxState](c, id)
	state.ID, state.Member, state.Archived = id, id, false
	items := make(map[string]InboxItemState, len(state.Items))
	for _, entry := range state.Items {
		if entry.Key != "" {
			items[entry.Key] = entry
		}
	}

	if input.MarkAllRead {
		state.ReadBefore = at
		for k, v := range items {
			if v.UnreadState == "unread" {
				v.UnreadState = "read"
				v.UpdatedAt = at
				items[k] = v
			}
		}
	}
	if input.ArchiveRead {
		state.ArchiveReadBefore = at
	}
	if hasMuted {
		muted := slices.Clone(input.Muted)
		slices.Sort(muted)
		state.Muted = slices.Compact(muted)
	}
	if key := strings.TrimSpace(input.Item); key != "" {
		if !strings.Contains(key, ":") {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		entry := items[key]
		entry.Key = key
		entry.UpdatedAt = at
		if input.Unread != nil {
			if *input.Unread {
				entry.UnreadState = "unread"
				entry.Archived = false
				entry.SnoozedUntil = time.Time{}
			} else {
				entry.UnreadState = "read"
			}
		}
		if input.Archived != nil {
			entry.Archived = *input.Archived
			if entry.Archived {
				entry.UnreadState = "read"
				entry.SnoozedUntil = time.Time{}
			}
		}
		if hasSnooze {
			entry.SnoozedUntil = snoozeAt
			if !snoozeAt.IsZero() {
				entry.Archived = false
				entry.UnreadState = "read"
			}
		}
		if entry.UnreadState == "" && !entry.Archived && entry.SnoozedUntil.IsZero() {
			delete(items, key)
		} else {
			items[key] = entry
		}
	}
	state.Items = packInboxItems(items)
	if err := c.Check(state); err != nil {
		return nil, err
	}
	return func(r *pb.ChangeRecord) { c.Put(r, state) }, nil
}

func packInboxItems(items map[string]InboxItemState) []InboxItemState {
	if len(items) == 0 {
		return nil
	}
	all := make([]InboxItemState, 0, len(items))
	for _, entry := range items {
		all = append(all, entry)
	}
	slices.SortFunc(all, func(a, b InboxItemState) int {
		if order := a.UpdatedAt.Compare(b.UpdatedAt); order != 0 {
			return order
		}
		return cmp.Compare(a.Key, b.Key)
	})
	if len(all) > maxInboxItems {
		all = all[len(all)-maxInboxItems:]
	}
	return all
}

func inboxStateMap(state InboxState) map[string]InboxItemState {
	if len(state.Items) == 0 {
		return nil
	}
	out := make(map[string]InboxItemState, len(state.Items))
	for _, entry := range state.Items {
		if entry.Key != "" {
			out[entry.Key] = entry
		}
	}
	return out
}

func inboxStateFromStore(store *records.Store, member string) (InboxState, bool) {
	if store == nil || member == "" {
		return InboxState{}, false
	}
	if et := store.Type(InboxStateType); et != nil {
		if row := et.Rows().Get(member); row != nil && !records.Header(row.Value).Archived {
			return reflect.Indirect(row.Value).Interface().(InboxState), true
		}
	}
	return InboxState{}, false
}

func noticeIntentOf(n platform.Notification) string {
	switch {
	case n.App == "monitoring" || strings.HasPrefix(n.Ref, "monitoring.alert/"):
		return "alert"
	case n.Category == protocol.NotificationMention && strings.HasPrefix(n.Key, "comment:"):
		return "comment"
	case n.Category == protocol.NotificationMention:
		return "mention"
	case strings.HasPrefix(n.Key, "change:"):
		return "watched"
	case strings.HasPrefix(n.Key, "task-closed:"):
		return "task-result"
	case n.Category != "":
		return n.Category
	default:
		return protocol.NotificationSystem
	}
}

func applyItemTriage(item *InboxListItem, state InboxState, byKey map[string]InboxItemState, hasState bool, now time.Time) {
	if item.Kind == "notification" && item.Intent == "alert" && !item.Unread {
		item.Open = false
	}
	if !hasState {
		return
	}
	at := now.UTC()
	if at.IsZero() {
		at = time.Now().UTC()
	}
	key := inboxKey(*item)
	entry, hasEntry := byKey[key]

	if item.Kind == "notification" || item.Note != nil || directWorkItem(*item) {
		if !state.ReadBefore.IsZero() && !item.At.After(state.ReadBefore) {
			item.Unread = false
		}
	}
	mutedIntent := item.Intent
	if directWorkItem(*item) {
		mutedIntent = "assignment"
	}
	if item.Note != nil {
		mutedIntent = noticeIntentOf(*item.Note)
	}
	if slices.Contains(state.Muted, mutedIntent) && (item.Kind == "notification" || item.Intent == "alert" || item.Note != nil || directWorkItem(*item)) {
		item.Unread = false
		if item.Kind == "notification" || item.Intent == "alert" {
			item.Open = false
		}
	}
	if hasEntry {
		switch entry.UnreadState {
		case "unread":
			if state.ReadBefore.IsZero() || entry.UpdatedAt.After(state.ReadBefore) {
				item.Unread = true
				if item.Kind == "notification" {
					item.Open = true
				}
			}
		case "read":
			item.Unread = false
		}
		if !entry.SnoozedUntil.IsZero() {
			if entry.SnoozedUntil.After(at) {
				until := entry.SnoozedUntil
				item.SnoozedUntil = &until
				item.Unread = false
				item.Open = false
				return
			}
			if !entry.Archived && (state.ReadBefore.IsZero() || entry.SnoozedUntil.After(state.ReadBefore)) && (entry.UnreadState == "" || entry.UpdatedAt.Before(entry.SnoozedUntil)) {
				item.Unread = true
				if item.Kind == "notification" {
					item.Open = true
				}
				if entry.SnoozedUntil.After(item.At) {
					item.At = entry.SnoozedUntil
				}
			}
		}
		if entry.Archived {
			item.Archived = true
			item.Unread = false
			item.Open = false
			return
		}
	}
	if item.Kind == "notification" && !item.Unread && !state.ArchiveReadBefore.IsZero() && !item.At.After(state.ArchiveReadBefore) {
		if !hasEntry || entry.UpdatedAt.Before(state.ArchiveReadBefore) {
			item.Archived = true
			item.Open = false
		}
	}
	if item.Kind == "notification" && item.Intent == "alert" && !item.Unread {
		item.Open = false
	}
}

func SummaryFor(store *records.Store, member string, notes []platform.Notification, now time.Time) InboxSummary {
	state, hasState := inboxStateFromStore(store, member)
	if !hasState {
		out := UnreadSummary(notes)
		for _, n := range notes {
			if !n.Read && noticeIntentOf(n) == "alert" {
				out.Alerts++
			}
		}
		return out
	}
	byKey := inboxStateMap(state)
	out := InboxSummary{Muted: slices.Clone(state.Muted)}
	for _, n := range notes {
		item := InboxListItem{
			ID:     n.ID,
			Kind:   "notification",
			Intent: noticeIntentOf(n),
			At:     n.At,
			Unread: !n.Read,
			Open:   true,
			Note:   &n,
		}
		if strings.HasPrefix(n.Key, "task:") {
			item.ID = strings.TrimPrefix(n.Key, "task:")
			item.Kind = "task"
			item.Intent = "task"
		}
		applyItemTriage(&item, state, byKey, true, now)
		if item.Unread {
			out.Unread++
			if item.Intent == "alert" {
				out.Alerts++
			}
		}
	}
	return out
}

func UnreadDigest(store *records.Store, member string, board []platform.Notification, apps []string, since, due, now time.Time, ignoreBoardRead bool) []platform.Notification {
	state, hasState := inboxStateFromStore(store, member)
	byKey := inboxStateMap(state)
	var out []platform.Notification
	for i := len(board) - 1; i >= 0; i-- {
		n := board[i]
		if len(apps) > 0 && !slices.Contains(apps, n.App) {
			continue
		}
		if !since.IsZero() && n.At.Before(since) {
			continue
		}
		if !due.IsZero() && !n.At.Before(due) {
			continue
		}
		item := InboxListItem{
			ID:     n.ID,
			Kind:   "notification",
			Intent: noticeIntentOf(n),
			At:     n.At,
			Unread: ignoreBoardRead || !n.Read,
			Open:   true,
			Note:   &n,
		}
		if strings.HasPrefix(n.Key, "task:") {
			item.ID = strings.TrimPrefix(n.Key, "task:")
			item.Kind = "task"
			item.Intent = "task"
		}
		applyItemTriage(&item, state, byKey, hasState, now)
		if item.Unread {
			out = append(out, n)
		}
	}
	return out
}

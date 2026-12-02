package work

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
)

type InboxFollowUp struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Due  string `json:"due"`
}

type InboxItemTask struct {
	protocol.WorkTask
	AnswerTitles []string `json:"answerTitles,omitempty"`
}

type InboxListItem struct {
	ID          string                 `json:"id"`
	Kind        string                 `json:"kind"`
	Title       string                 `json:"title"`
	Body        string                 `json:"body,omitempty"`
	Ref         string                 `json:"ref,omitempty"`
	From        string                 `json:"from"`
	SourceApp   string                 `json:"sourceApp"`
	ActorKind   string                 `json:"actorKind,omitempty"`
	ActorName   string                 `json:"actorName,omitempty"`
	ActorMember string                 `json:"actorMember,omitempty"`
	Intent      string                 `json:"intent"`
	ContextBody string                 `json:"contextBody,omitempty"`
	At          time.Time              `json:"at"`
	Unread      bool                   `json:"unread"`
	Open        bool                   `json:"open"`
	Task        *InboxItemTask         `json:"task,omitempty"`
	Note        *platform.Notification `json:"note,omitempty"`
	Record      *InboxFollowUp         `json:"record,omitempty"`
	Occurrences int                    `json:"occurrences,omitempty"`
}

type InboxSummary struct {
	Unread int `json:"unread"`
}

type InboxListPage struct {
	Items      []InboxListItem `json:"items"`
	NextCursor string          `json:"nextCursor,omitempty"`
	Unread     map[string]int  `json:"unread"`
}

type inboxCursor struct {
	At  time.Time
	Key string
}

func inboxKey(item InboxListItem) string { return item.Kind + ":" + item.ID }

func inboxCompare(a, b InboxListItem) int {
	if order := b.At.Compare(a.At); order != 0 {
		return order
	}
	return cmp.Compare(inboxKey(b), inboxKey(a))
}

func inboxTab(item InboxListItem, tab string) bool {
	switch tab {
	case "all":
		return item.Open
	case "todo":
		return item.Kind != "notification" && item.Open
	case "mentions":
		return item.Kind == "notification" && item.Note != nil && item.Note.Category == protocol.NotificationMention
	case "notifications":
		return item.Kind == "notification"
	case "closed":
		return item.Kind == "task" && !item.Open
	}
	return false
}

func inboxPage(items []InboxListItem, tab string, cursor inboxCursor, limit int) InboxListPage {
	slices.SortFunc(items, inboxCompare)
	out := InboxListPage{Items: []InboxListItem{}, Unread: map[string]int{}}
	for _, item := range items {
		if !inboxTab(item, tab) {
			continue
		}
		if cursor.Key != "" && (item.At.After(cursor.At) || (item.At.Equal(cursor.At) && inboxKey(item) >= cursor.Key)) {
			continue
		}
		if len(out.Items) == limit {
			last := out.Items[len(out.Items)-1]
			raw, _ := json.Marshal(inboxCursor{At: last.At, Key: inboxKey(last)})
			out.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
			break
		}
		out.Items = append(out.Items, item)
	}
	// Counts must cover the complete set, not just the current cursor window.
	for _, item := range items {
		if !item.Unread {
			continue
		}
		for _, name := range []string{"all", "todo", "mentions", "notifications", "closed"} {
			if inboxTab(item, name) {
				out.Unread[name]++
			}
		}
	}
	return out
}

// Group only read operational notices. An unread notice keeps its own action target,
// so grouping never implicitly acknowledges another event or changes durable history.
func inboxNotices(notes []platform.Notification, known map[string]bool) []InboxListItem {
	out := []InboxListItem{}
	groups := map[string]int{}
	for _, n := range notes {
		if known[n.Key] {
			continue
		}
		item := InboxListItem{ID: n.ID, Kind: "notification", Title: cmp.Or(strings.TrimSpace(n.Title), n.Ref, n.ID), Body: n.Body, Ref: n.Ref, From: n.App, SourceApp: n.App, Intent: n.Category, At: n.At, Unread: !n.Read, Open: true, Note: &n}
		if n.App == "monitoring" {
			item.Intent = "alert"
		}
		if n.Read && n.App == "monitoring" && strings.HasPrefix(n.Ref, "monitoring.alert/") {
			if i, ok := groups[n.Ref]; ok {
				previous := out[i]
				if item.At.After(previous.At) {
					item.Occurrences = previous.Occurrences + 1
					out[i] = item
				} else {
					out[i].Occurrences++
				}
				continue
			}
			groups[n.Ref] = len(out)
			item.Occurrences = 1
		}
		out = append(out, item)
	}
	return out
}

func inboxDecode[T any](v any) (T, *platform.Error) {
	var out T
	raw, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		return out, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Inbox source could not be decoded")
	}
	return out, nil
}

type InboxRecords struct {
	Records []any
	Total   int
}
type InboxSources struct {
	Member, Today string
	Read          func(string) (any, *platform.Error)
	Records       func(string, platform.Query) (InboxRecords, *platform.Error)
	Entities      func() []platform.RecordTypeInfo
	Say           func(string) string
}

func (s InboxSources) items() ([]InboxListItem, *platform.Error) {
	raw, refusal := s.Read("notifications")
	if refusal != nil {
		return nil, refusal
	}
	notes, refusal := inboxDecode[[]platform.Notification](raw)
	if refusal != nil {
		return nil, refusal
	}
	raw, refusal = s.Read("inbox")
	if refusal != nil {
		return nil, refusal
	}
	tasks, refusal := inboxDecode[[]InboxItemTask](raw)
	if refusal != nil {
		return nil, refusal
	}
	// Use the same authorized record-selection path as the record list.
	domain := platform.Raw([]any{[]any{"state", "!=", "open"}})
	for offset := 0; ; {
		page, err := s.Records("work.task", platform.Query{Domain: domain, Offset: offset, Limit: 500})
		if err != nil {
			return nil, err
		}
		more, err := inboxDecode[[]InboxItemTask](page.Records)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, more...)
		offset += len(page.Records)
		if offset >= page.Total || len(page.Records) == 0 {
			break
		}
	}
	byKey := map[string]platform.Notification{}
	for _, note := range notes {
		if _, ok := byKey[note.Key]; !ok {
			byKey[note.Key] = note
		}
	}
	known := map[string]bool{}
	items := []InboxListItem{}
	for _, task := range tasks {
		key := "task:" + task.ID
		if known[key] {
			continue
		}
		known[key] = true
		item := InboxListItem{ID: task.ID, Kind: "task", Title: cmp.Or(strings.TrimSpace(task.Title), task.Ref, task.ID), Body: task.Body, Ref: task.Ref, From: cmp.Or(task.Created.By, task.App), SourceApp: task.App, Intent: "task", At: task.Changed.At, Open: task.State == "open", Task: &task}
		switch {
		case strings.HasPrefix(task.Ref, QuestionType+"/"):
			item.Intent = "question"
		case strings.HasPrefix(task.Ref, ApprovalType+"/"):
			item.Intent = "approval"
		case task.Ref == "read:access-requests":
			item.Intent = "access"
		default:
			if !task.Withheld && task.Created.By != "" && !strings.HasPrefix(task.Created.By, "app:") {
				item.ActorMember = task.Created.By
			}
		}
		if task.Withheld && strings.TrimSpace(task.Title) == "" {
			item.Title = s.Say("Restricted item")
		}
		if note, ok := byKey[key]; ok {
			item.Note = &note
			item.Unread = !note.Read
			if item.At.IsZero() {
				item.At = note.At
			}
		}
		items = append(items, item)
	}
	notices := inboxNotices(notes, known)
	// Restore task context only from already-authorized records. Never infer a
	// sender from the text or use the recipient as the actor.
	taskByID := map[string]InboxItemTask{}
	for _, task := range tasks {
		taskByID[task.ID] = task
	}
	for i := range notices {
		n := &notices[i]
		if n.Note != nil && !n.Note.Withheld && strings.HasPrefix(n.Note.Key, "task-closed:") {
			if task, ok := taskByID[strings.TrimPrefix(n.Note.Key, "task-closed:")]; ok && !task.Withheld {
				n.ContextBody = task.Body
				n.Intent = "task-result"
				if task.Changed.At.Equal(n.At) && task.Changed.By != "" && !strings.HasPrefix(task.Changed.By, "app:") {
					n.ActorMember = task.Changed.By
				}
			}
		}
	}
	items = append(items, notices...)
	// Follow-ups are declared by types, never by application-specific inbox code.
	for _, entity := range s.Entities() {
		var view struct {
			Inbox struct {
				Member string
				Due    string
				Open   map[string][]string
			}
		}
		if json.Unmarshal(entity.View, &view) != nil || view.Inbox.Member == "" || view.Inbox.Due == "" {
			continue
		}
		follow := view.Inbox
		conditions := []any{[]any{follow.Member, "=", s.Member}, []any{follow.Due, "<=", s.Today}}
		keys := []string{}
		for field := range follow.Open {
			keys = append(keys, field)
		}
		slices.Sort(keys)
		for _, field := range keys {
			conditions = append(conditions, []any{field, "in", follow.Open[field]})
		}
		for offset := 0; ; {
			page, err := s.Records(entity.Type, platform.Query{Domain: platform.Raw(conditions), Offset: offset, Limit: 500})
			if err != nil {
				return nil, err
			}
			for _, row := range page.Records {
				values, err := inboxDecode[map[string]any](row)
				if err != nil {
					return nil, err
				}
				head, err := inboxDecode[platform.Record](row)
				if err != nil {
					return nil, err
				}
				title := head.ID
				if v := values[entity.Display]; v != nil {
					title = fmt.Sprint(v)
				}
				due := ""
				if v := values[follow.Due]; v != nil {
					due = fmt.Sprint(v)
				}
				items = append(items, InboxListItem{ID: entity.Type + "/" + head.ID, Kind: "record", Title: title, Ref: entity.Type + "/" + head.ID, From: cmp.Or(head.Created.By, entity.Title), SourceApp: entity.App, Intent: "follow-up", At: head.Changed.At, Open: true, Record: &InboxFollowUp{Type: entity.Type, ID: head.ID, Kind: entity.Title, Due: due}})
			}
			offset += len(page.Records)
			if offset >= page.Total || len(page.Records) == 0 {
				break
			}
		}
	}
	return items, nil
}

func UnreadSummary(notes []platform.Notification) InboxSummary {
	out := InboxSummary{}
	for _, n := range notes {
		if !n.Read {
			out.Unread++
		}
	}
	return out
}

func (s InboxSources) Page(q url.Values) (InboxListPage, *platform.Error) {
	tab := cmp.Or(q.Get("tab"), "all")
	limit := 40
	var cursor inboxCursor
	bad := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	if !slices.Contains([]string{"all", "todo", "mentions", "notifications", "closed"}, tab) {
		return InboxListPage{}, bad
	}
	if q.Has("limit") {
		n, e := strconv.Atoi(q.Get("limit"))
		if e != nil || n < 1 || n > 100 {
			return InboxListPage{}, bad
		}
		limit = n
	}
	if c := q.Get("cursor"); c != "" {
		raw, e := base64.RawURLEncoding.DecodeString(c)
		if e != nil || json.Unmarshal(raw, &cursor) != nil || cursor.Key == "" {
			return InboxListPage{}, bad
		}
	}
	items, err := s.items()
	if err != nil {
		return InboxListPage{}, err
	}
	var out InboxListPage
	if key := q.Get("item"); key != "" {
		out = InboxListPage{Items: []InboxListItem{}, Unread: map[string]int{}}
		for _, item := range items {
			if inboxKey(item) == key {
				out.Items = append(out.Items, item)
				break
			}
		}
		if len(out.Items) == 0 {
			return out, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
	} else {
		out = inboxPage(items, tab, cursor, limit)
	}
	s.enrichActors(out.Items)
	for i := range out.Items {
		item := &out.Items[i]
		if item.Kind == "notification" || item.Kind == "task" {
			item.Title = s.Say(item.Title)
			item.Body = s.Say(item.Body)
		}
		if item.Task != nil {
			for _, answer := range item.Task.Answers {
				item.Task.AnswerTitles = append(item.Task.AnswerTitles, s.Say(answer))
			}
		}
	}
	return out, nil
}

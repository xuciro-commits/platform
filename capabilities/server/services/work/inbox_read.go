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
	"platformserver/kernel/records"
	"platformserver/platform"
)

var inboxTabNames = []string{"all", "todo", "mentions", "notifications", "alerts", "closed"}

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
	ID           string                 `json:"id"`
	Kind         string                 `json:"kind"`
	Title        string                 `json:"title"`
	Body         string                 `json:"body,omitempty"`
	Ref          string                 `json:"ref,omitempty"`
	From         string                 `json:"from"`
	SourceApp    string                 `json:"sourceApp"`
	ActorKind    string                 `json:"actorKind,omitempty"`
	ActorName    string                 `json:"actorName,omitempty"`
	ActorMember  string                 `json:"actorMember,omitempty"`
	Intent       string                 `json:"intent"`
	ContextBody  string                 `json:"contextBody,omitempty"`
	At           time.Time              `json:"at"`
	Unread       bool                   `json:"unread"`
	Open         bool                   `json:"open"`
	Archived     bool                   `json:"archived,omitempty"`
	SnoozedUntil *time.Time             `json:"snoozedUntil,omitempty"`
	Task         *InboxItemTask         `json:"task,omitempty"`
	Note         *platform.Notification `json:"note,omitempty"`
	Record       *InboxFollowUp         `json:"record,omitempty"`
	Occurrences  int                    `json:"occurrences,omitempty"`
}

type InboxSummary struct {
	Unread int      `json:"unread"`
	Alerts int      `json:"alerts,omitempty"`
	Muted  []string `json:"muted,omitempty"`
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
		return !item.Archived && item.SnoozedUntil == nil && item.Open
	case "todo":
		return item.Kind != "notification" && item.Open && !item.Archived && item.SnoozedUntil == nil
	case "mentions":
		return item.Kind == "notification" && !item.Archived && item.SnoozedUntil == nil && item.Note != nil && item.Note.Category == protocol.NotificationMention
	case "notifications":
		return item.Kind == "notification" && !item.Archived && item.SnoozedUntil == nil && item.Intent != "alert"
	case "alerts":
		return item.Kind == "notification" && !item.Archived && item.SnoozedUntil == nil && item.Intent == "alert"
	case "closed":
		return item.SnoozedUntil != nil || item.Archived || (item.Kind == "task" && !item.Open)
	}
	return false
}

func inboxMatchesFilter(item InboxListItem, unreadOnly bool, needle string, say func(string) string) bool {
	if unreadOnly && !item.Unread {
		return false
	}
	if needle == "" {
		return true
	}
	title := item.Title
	body := item.Body
	if say != nil && (item.Kind == "notification" || item.Kind == "task") {
		title = say(title)
		body = say(body)
	}
	for _, field := range []string{title, body, item.Ref, item.From, item.SourceApp, item.ActorName, item.Intent} {
		if field != "" && strings.Contains(strings.ToLower(field), needle) {
			return true
		}
	}
	return false
}

func inboxPage(items []InboxListItem, tab string, cursor inboxCursor, limit int) InboxListPage {
	return inboxFilteredPage(items, tab, cursor, limit, false, "", nil)
}

func inboxFilteredPage(items []InboxListItem, tab string, cursor inboxCursor, limit int, unreadOnly bool, needle string, say func(string) string) InboxListPage {
	slices.SortFunc(items, inboxCompare)
	out := InboxListPage{Items: []InboxListItem{}, Unread: map[string]int{}}
	for _, item := range items {
		if !inboxTab(item, tab) || !inboxMatchesFilter(item, unreadOnly, needle, say) {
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
	for _, item := range items {
		if !item.Unread {
			continue
		}
		for _, name := range inboxTabNames {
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
		intent := noticeIntentOf(n)
		item := InboxListItem{ID: n.ID, Kind: "notification", Title: cmp.Or(strings.TrimSpace(n.Title), n.Ref, n.ID), Body: n.Body, Ref: n.Ref, From: n.App, SourceApp: n.App, Intent: intent, At: n.At, Unread: !n.Read, Open: true, Note: &n}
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
	Now           time.Time
	Store         *records.Store
	Read          func(string) (any, *platform.Error)
	Records       func(string, platform.Query) (InboxRecords, *platform.Error)
	Entities      func() []platform.RecordTypeInfo
	HoldsRole     func(objectType string, roles []string) bool
	Say           func(string) string
}

func (s InboxSources) closedTasks(notes []platform.Notification, state InboxState, fullClosed bool) ([]InboxItemTask, *platform.Error) {
	if fullClosed {
		var out []InboxItemTask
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
			out = append(out, more...)
			offset += len(page.Records)
			if offset >= page.Total || len(page.Records) == 0 {
				break
			}
		}
		return out, nil
	}
	wanted := []string{}
	for _, n := range notes {
		if id, ok := strings.CutPrefix(n.Key, "task-closed:"); ok && id != "" {
			wanted = append(wanted, id)
		}
	}
	for _, entry := range state.Items {
		if id, ok := strings.CutPrefix(entry.Key, "task:"); ok && id != "" {
			wanted = append(wanted, id)
		}
	}
	slices.Sort(wanted)
	wanted = slices.Compact(wanted)
	if len(wanted) == 0 {
		return nil, nil
	}
	var out []InboxItemTask
	for start := 0; start < len(wanted); start += 200 {
		batch := wanted[start:min(start+200, len(wanted))]
		domain := platform.Raw([]any{[]any{"id", "in", batch}})
		page, err := s.Records("work.task", platform.Query{Domain: domain, Limit: len(batch)})
		if err != nil {
			return nil, err
		}
		more, err := inboxDecode[[]InboxItemTask](page.Records)
		if err != nil {
			return nil, err
		}
		out = append(out, more...)
	}
	return out, nil
}

func (s InboxSources) items(fullClosed bool) ([]InboxListItem, *platform.Error) {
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
	triageState, hasTriage := inboxStateFromStore(s.Store, s.Member)
	closedTasks, refusal := s.closedTasks(notes, triageState, fullClosed)
	if refusal != nil {
		return nil, refusal
	}
	tasks = append(tasks, closedTasks...)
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
		case strings.HasPrefix(task.Ref, "read:proposal:"):
			item.Intent = "proposal"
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
	for _, entity := range s.Entities() {
		var view struct {
			Inbox struct {
				Member   string              `json:"member"`
				Roles    []string            `json:"roles"`
				Due      string              `json:"due"`
				Open     map[string][]string `json:"open"`
				Disabled bool                `json:"disabled"`
			} `json:"inbox"`
		}
		if json.Unmarshal(entity.View, &view) != nil || view.Inbox.Disabled || (view.Inbox.Member == "" && len(view.Inbox.Roles) == 0) {
			continue
		}
		follow := view.Inbox
		if follow.Due == "" && len(follow.Open) == 0 {
			continue
		}
		if follow.Member == "" && (s.HoldsRole == nil || !s.HoldsRole(entity.Type, follow.Roles)) {
			continue
		}
		warningStates := map[string]bool{}
		lifecycleField := ""
		if entity.Lifecycle != nil {
			lifecycleField = cmp.Or(entity.Lifecycle.Field, "state")
			for _, st := range entity.Lifecycle.States {
				if st.Tone == "warning" {
					warningStates[st.Name] = true
				}
			}
		}
		hasOpenWarning := false
		if len(warningStates) > 0 {
			if allowed, ok := follow.Open[lifecycleField]; ok {
				for _, st := range allowed {
					if warningStates[st] {
						hasOpenWarning = true
						break
					}
				}
			}
		}
		conditions := []any{}
		if follow.Member != "" {
			conditions = append(conditions, []any{follow.Member, "=", s.Member})
		}
		if follow.Due != "" && !hasOpenWarning {
			conditions = append(conditions, []any{follow.Due, "<=", s.Today})
		}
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
				due := ""
				if follow.Due != "" {
					if v := values[follow.Due]; v != nil {
						due = fmt.Sprint(v)
					}
				}
				if follow.Due != "" && hasOpenWarning {
					stateVal := ""
					if lifecycleField != "" && values[lifecycleField] != nil {
						stateVal = fmt.Sprint(values[lifecycleField])
					}
					dueDay := due
					if len(s.Today) == 10 && len(dueDay) >= 10 {
						dueDay = dueDay[:10]
					}
					if !warningStates[stateVal] && (dueDay == "" || dueDay > s.Today) {
						continue
					}
				}
				title := head.ID
				if v := values[entity.Display]; v != nil {
					title = fmt.Sprint(v)
				}
				items = append(items, InboxListItem{ID: entity.Type + "/" + head.ID, Kind: "record", Title: title, Ref: entity.Type + "/" + head.ID, From: cmp.Or(head.Created.By, entity.Title), SourceApp: entity.App, Intent: "follow-up", At: head.Changed.At, Open: true, Record: &InboxFollowUp{Type: entity.Type, ID: head.ID, Kind: entity.Title, Due: due}})
			}
			offset += len(page.Records)
			if offset >= page.Total || len(page.Records) == 0 {
				break
			}
		}
	}
	triageByKey := inboxStateMap(triageState)
	for i := range items {
		applyItemTriage(&items[i], triageState, triageByKey, hasTriage, s.Now)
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
	if !slices.Contains(inboxTabNames, tab) {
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
	unreadOnly := q.Get("unread") == "1" || q.Get("unread") == "true"
	needle := strings.ToLower(strings.TrimSpace(q.Get("q")))
	targetKey := q.Get("item")
	fullClosed := tab == "closed" || strings.HasPrefix(targetKey, "task:")
	items, err := s.items(fullClosed)
	if err != nil {
		return InboxListPage{}, err
	}
	var out InboxListPage
	if targetKey != "" {
		out = InboxListPage{Items: []InboxListItem{}, Unread: map[string]int{}}
		for _, item := range items {
			if inboxKey(item) == targetKey {
				out.Items = append(out.Items, item)
				break
			}
		}
		if len(out.Items) == 0 {
			return out, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
	} else {
		out = inboxFilteredPage(items, tab, cursor, limit, unreadOnly, needle, s.Say)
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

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

var inboxTabNames = []string{"all", "todo", "available", "mentions", "notifications", "alerts", "closed", "routing"}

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
	Delivery     string                 `json:"delivery,omitempty"`
	RouteReason  string                 `json:"routeReason,omitempty"`
	Occurrences  int                    `json:"occurrences,omitempty"`
	deadline     time.Time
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

type modelWorkItem struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
	Title  string `json:"title"`
	Reason string `json:"reason,omitempty"`
	Due    string `json:"due,omitempty"`
}

type modelWorkPage struct {
	Items      []modelWorkItem `json:"items"`
	NextCursor string          `json:"nextCursor,omitempty"`
}

// A model needs the business reference and why it is on the list, not notification
// state or full task bodies (which can contain copies of fields hidden from AI).
func (page InboxListPage) ForModel() modelWorkPage {
	out := modelWorkPage{Items: []modelWorkItem{}, NextCursor: page.NextCursor}
	for _, item := range page.Items {
		v := modelWorkItem{Kind: item.Intent, Target: item.Ref, Title: item.Title}
		if item.Record != nil {
			v.Reason, v.Due = item.Body, item.Record.Due
		} else if item.Task != nil {
			if item.Task.Withheld {
				v.Target = ""
			}
			if !item.Task.Due.IsZero() {
				v.Due = item.Task.Due.Format(time.RFC3339)
			}
		}
		out.Items = append(out.Items, v)
	}
	return out
}

type inboxCursor struct {
	At  time.Time
	Key string
	Due time.Time `json:",omitzero"`
}

func inboxKey(item InboxListItem) string { return item.Kind + ":" + item.ID }

func inboxPosition(item InboxListItem, tab string) inboxCursor {
	pos := inboxCursor{At: item.At, Key: inboxKey(item)}
	if tab == "todo" || tab == "available" || tab == "routing" {
		pos.Due = item.deadline
	}
	return pos
}

func inboxDeadline(item InboxListItem, location *time.Location) time.Time {
	if item.Record != nil && item.Record.Due != "" {
		value := item.Record.Due
		if date, err := time.ParseInLocation(time.DateOnly, value, location); err == nil {
			return date.AddDate(0, 0, 1).Add(-time.Nanosecond)
		}
		t, _ := time.Parse(time.RFC3339Nano, value)
		return t
	}
	if item.Task != nil {
		return item.Task.Due
	}
	return time.Time{}
}

func inboxCompare(a, b inboxCursor) int {
	// Undated work remains in the queue, after work with an explicit deadline.
	if a.Due.IsZero() != b.Due.IsZero() {
		if a.Due.IsZero() {
			return 1
		}
		return -1
	}
	if order := a.Due.Compare(b.Due); order != 0 {
		return order
	}
	if order := b.At.Compare(a.At); order != 0 {
		return order
	}
	return cmp.Compare(b.Key, a.Key)
}

func inboxTab(item InboxListItem, tab string) bool {
	if item.Intent == "available" || item.Intent == "routing" {
		return tab == item.Intent
	}
	switch tab {
	case "all":
		return !item.Archived && item.SnoozedUntil == nil && item.Open
	case "todo":
		return item.Kind != "notification" && item.Open && !item.Archived && item.SnoozedUntil == nil
	case "mentions":
		return item.Kind == "notification" && !item.Archived && item.SnoozedUntil == nil && item.Note != nil && item.Note.Category == protocol.NotificationMention
	case "notifications":
		return (item.Kind == "notification" || directWorkItem(item)) && !item.Archived && item.SnoozedUntil == nil && item.Intent != "alert"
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
	for _, field := range []string{title, body, item.Ref, item.From, item.SourceApp, item.ActorName, item.Intent, item.Delivery, item.RouteReason, routeSearch(item)} {
		if field != "" && strings.Contains(strings.ToLower(field), needle) {
			return true
		}
	}
	return false
}

func inboxPage(items []InboxListItem, tab string, cursor inboxCursor, limit int) InboxListPage {
	return inboxFilteredPage(items, tab, cursor, limit, false, "", nil, time.UTC)
}

func inboxFilteredPage(items []InboxListItem, tab string, cursor inboxCursor, limit int, unreadOnly bool, needle string, say func(string) string, location *time.Location) InboxListPage {
	if tab == "todo" || tab == "available" || tab == "routing" {
		if location == nil {
			location = time.UTC
		}
		for i, item := range items {
			items[i].deadline = inboxDeadline(item, location)
		}
	}
	slices.SortFunc(items, func(a, b InboxListItem) int { return inboxCompare(inboxPosition(a, tab), inboxPosition(b, tab)) })
	out := InboxListPage{Items: []InboxListItem{}, Unread: map[string]int{}}
	for _, item := range items {
		if !inboxTab(item, tab) || !inboxMatchesFilter(item, unreadOnly, needle, say) {
			continue
		}
		if cursor.Key != "" && inboxCompare(inboxPosition(item, tab), cursor) <= 0 {
			continue
		}
		if len(out.Items) == limit {
			last := out.Items[len(out.Items)-1]
			raw, _ := json.Marshal(inboxPosition(last, tab))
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
	ForModel      bool
	Location      *time.Location
	Member, Today string
	Now           time.Time
	Store         *records.Store
	Read          func(string) (any, *platform.Error)
	Records       func(string, platform.Query) (InboxRecords, *platform.Error)
	Entities      func() []platform.RecordTypeInfo
	Roles         func(objectType string) []string
	Readable      func(ref string) bool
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

func (s InboxSources) today() string {
	if s.Today != "" {
		return s.Today
	}
	return s.Now.In(cmp.Or(s.Location, time.UTC)).Format(time.DateOnly)
}

func (s InboxSources) holdsRole(typ string, allowed []string) bool {
	if s.Roles == nil {
		return false
	}
	held := s.Roles(typ)
	return slices.ContainsFunc(allowed, func(role string) bool { return slices.Contains(held, role) })
}

func (s InboxSources) ModelPage(allowed bool, limit int, cursor string) (json.RawMessage, *platform.Error) {
	if !allowed {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Your to-do queue is not available")
	}
	page, err := s.Page(url.Values{"tab": {"todo"}, "limit": {strconv.Itoa(limit)}, "cursor": {cursor}})
	if err != nil {
		return nil, err
	}
	return platform.Raw(page.ForModel()), nil
}

type inboxScope struct {
	app     string
	objects []string
}

func (scope inboxScope) active() bool { return scope.app != "" || len(scope.objects) > 0 }

func (scope inboxScope) matches(app, typ string) bool {
	return scope.app != "" && app == scope.app || slices.Contains(scope.objects, typ)
}

// A task's app is its source, not necessarily the app that owns its record.
// For an object queue, resolve approval targets through the authorized read
// path. An approval for a hidden object remains in the complete inbox only.
func (s InboxSources) scopeItems(items []InboxListItem, scope inboxScope) ([]InboxListItem, *platform.Error) {
	if !scope.active() {
		return items, nil
	}
	var approvals []string
	if len(scope.objects) > 0 {
		for _, item := range items {
			if item.Intent == "approval" && !scope.matches(item.SourceApp, "") && inboxTab(item, "todo") && !item.Task.Withheld {
				approvals = append(approvals, strings.TrimPrefix(item.Ref, ApprovalType+"/"))
			}
		}
	}
	targets := map[string]string{}
	const batchSize = 200
	for batch := range slices.Chunk(approvals, batchSize) {
		page, err := s.Records(ApprovalType, platform.Query{Domain: platform.Raw([]any{[]any{"id", "in", batch}}), Limit: len(batch)})
		if err != nil {
			if err.Code == pb.ErrorCode_ERROR_CODE_POLICY_DENIED || err.Code == pb.ErrorCode_ERROR_CODE_NOT_FOUND {
				break
			}
			return nil, err
		}
		records, err := inboxDecode[[]protocol.ApprovalRequest](page.Records)
		if err != nil {
			return nil, err
		}
		for _, approval := range records {
			targets[ApprovalType+"/"+approval.ID] = approval.Target
		}
	}
	out := items[:0]
	for _, item := range items {
		if !inboxTab(item, "todo") {
			continue
		}
		if scope.matches(item.SourceApp, "") || item.Record != nil && scope.matches("", item.Record.Type) {
			out = append(out, item)
			continue
		}
		if item.Task == nil || item.Task.Withheld || s.Readable == nil {
			continue
		}
		ref := item.Ref
		if item.Intent == "approval" {
			ref = targets[ref]
		} else if item.Intent != "task" {
			continue
		}
		typ, id, ok := strings.Cut(ref, "/")
		if ok && id != "" && scope.matches("", typ) && s.Readable(ref) {
			out = append(out, item)
		}
	}
	return out, nil
}

func (s InboxSources) items(fullClosed bool, scope inboxScope) ([]InboxListItem, *platform.Error) {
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
	raw, refusal = s.Read("work-direct")
	if refusal != nil {
		return nil, refusal
	}
	routed, refusal := inboxDecode[[]InboxItemTask](raw)
	if refusal != nil {
		return nil, refusal
	}
	tasks = append(tasks, routed...)
	triageState, hasTriage := inboxStateFromStore(s.Store, s.Member)
	if !scope.active() {
		closedTasks, refusal := s.closedTasks(notes, triageState, fullClosed)
		if refusal != nil {
			return nil, refusal
		}
		tasks = append(tasks, closedTasks...)
	}
	byKey := map[string]platform.Notification{}
	for _, note := range notes {
		if _, ok := byKey[note.Key]; !ok {
			byKey[note.Key] = note
		}
	}
	known := map[string]bool{}
	managed := map[string]bool{}
	items := []InboxListItem{}
	for _, task := range tasks {
		key := "task:" + task.ID
		if known[key] {
			continue
		}
		known[key] = true
		item := taskItem(task)
		if task.Dispatch != nil && item.Open {
			managed[task.Ref] = true
		}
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
	if !scope.active() {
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
	}
	for _, entity := range s.Entities() {
		if scope.active() && !scope.matches(entity.App, entity.Type) {
			continue
		}
		follow := declaredInbox(entity.View)
		if follow.Disabled || (follow.Member == "" && len(follow.Roles) == 0) || (follow.Due == "" && len(follow.Open) == 0) {
			continue
		}
		if follow.Member == "" && !s.holdsRole(entity.Type, follow.Roles) {
			continue
		}
		if s.ForModel && !follow.modelCanSeeDuty(entity) {
			continue
		}
		conditions := []any{}
		if follow.Member != "" {
			conditions = append(conditions, []any{follow.Member, "=", s.Member})
		}
		if follow.Due != "" && !(follow.Immediate && len(follow.Open) > 0) {
			cutoff := s.today()
			if f, ok := entity.Field(follow.Due); ok && f.Type == "datetime" {
				cutoff = s.Now.UTC().Format(time.RFC3339Nano)
			}
			conditions = append(conditions, []any{follow.Due, "<=", cutoff})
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
				if managed[entity.Type+"/"+head.ID] {
					continue
				}
				due := ""
				if follow.Due != "" {
					if v := values[follow.Due]; v != nil {
						due = fmt.Sprint(v)
					}
				}
				title := head.ID
				if v := values[entity.Display]; v != nil && !(s.ForModel && hiddenFromModel(entity, entity.Display)) {
					title = fmt.Sprint(v)
				}
				items = append(items, InboxListItem{ID: entity.Type + "/" + head.ID, Kind: "record", Title: title, Body: s.inboxReason(entity, follow.Reason, values), Ref: entity.Type + "/" + head.ID, From: cmp.Or(head.Created.By, entity.Title), SourceApp: entity.App, Intent: "follow-up", At: head.Changed.At, Open: true, Record: &InboxFollowUp{Type: entity.Type, ID: head.ID, Kind: entity.Title, Due: due}})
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

func (rule inboxRule) modelCanSeeDuty(entity platform.RecordTypeInfo) bool {
	if hiddenFromModel(entity, rule.Member) || hiddenFromModel(entity, rule.Due) {
		return false
	}
	for field := range rule.Open {
		if hiddenFromModel(entity, field) {
			return false
		}
	}
	return true
}

func hiddenFromModel(entity platform.RecordTypeInfo, name string) bool {
	f, ok := entity.Field(name)
	return name != "" && (!ok || (f.AIInput != nil && !*f.AIInput))
}

func (s InboxSources) inboxReason(entity platform.RecordTypeInfo, field string, values map[string]any) string {
	text, ok := values[field].(string)
	if !ok || field == "" || (s.ForModel && hiddenFromModel(entity, field)) {
		return ""
	}
	i := slices.IndexFunc(entity.Fields, func(f platform.FieldInfo) bool { return f.Name == field })
	if i < 0 {
		return ""
	}
	f := entity.Fields[i]
	switch f.Type {
	case "string", "text", "longtext":
	case "choice":
		if i := slices.Index(f.Choices, text); i >= 0 && i < len(f.ChoiceTitles) {
			return s.Say(f.ChoiceTitles[i])
		}
		return ""
	default:
		return ""
	}
	text = strings.Join(strings.Fields(text), " ")
	if runes := []rune(text); len(runes) > 180 {
		return string(runes[:179]) + "…"
	}
	return text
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
	scope := inboxScope{app: q.Get("app"), objects: q["object"]}
	if scope.active() && (tab != "todo" || targetKey != "" || len(scope.objects) > 128 || len(scope.app) > 160 ||
		slices.ContainsFunc(scope.objects, func(typ string) bool { return typ == "" || len(typ) > 160 })) {
		return InboxListPage{}, bad
	}
	fullClosed := tab == "closed" || strings.HasPrefix(targetKey, "task:")
	var items []InboxListItem
	var err *platform.Error
	if tab == "available" || tab == "routing" {
		if s.ForModel || targetKey != "" {
			return InboxListPage{}, bad
		}
		items, err = s.dispatchItems(tab)
	} else {
		items, err = s.items(fullClosed, scope)
	}
	if err != nil {
		return InboxListPage{}, err
	}
	items, err = s.scopeItems(items, scope)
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
		out = inboxFilteredPage(items, tab, cursor, limit, unreadOnly, needle, s.Say, s.Location)
	}
	s.enrichActors(out.Items)
	for i := range out.Items {
		item := &out.Items[i]
		if item.Kind == "notification" || item.Kind == "task" {
			item.Title = s.Say(item.Title)
			item.Body = s.Say(item.Body)
			item.RouteReason = s.Say(item.RouteReason)
		}
		if item.Task != nil {
			for _, answer := range item.Task.Answers {
				item.Task.AnswerTitles = append(item.Task.AnswerTitles, s.Say(answer))
			}
		}
	}
	return out, nil
}

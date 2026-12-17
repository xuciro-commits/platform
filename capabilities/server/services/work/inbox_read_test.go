package work

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"slices"
	"testing"
	"time"
)

func TestInboxCursorAndGrouping(t *testing.T) {
	now := time.Now().UTC()
	for _, n := range []int{1000, 10000, 100000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			items := make([]InboxListItem, n)
			for i := range items {
				items[i] = InboxListItem{ID: fmt.Sprintf("n-%08d", i), Kind: "notification", At: now.Add(time.Duration(i/4) * time.Second), Open: true, Unread: i%2 == 0}
			}
			first := inboxPage(items, "all", inboxCursor{}, 40)
			if len(first.Items) != 40 || first.Unread["all"] != n/2 || first.NextCursor == "" {
				t.Fatalf("bad first page: %d %v", len(first.Items), first.Unread)
			}
			raw, _ := base64.RawURLEncoding.DecodeString(first.NextCursor)
			var cursor inboxCursor
			if err := json.Unmarshal(raw, &cursor); err != nil {
				t.Fatal(err)
			}
			items = append(items, InboxListItem{ID: "new", Kind: "notification", At: now.Add(24 * time.Hour), Open: true})
			next := inboxPage(items, "all", cursor, 40)
			if len(next.Items) != 40 || next.Items[0].ID != fmt.Sprintf("n-%08d", n-41) {
				t.Fatalf("cursor skipped or repeated item: %+v", next.Items[0])
			}
		})
	}
	notes := []platform.Notification{
		{ID: "old", App: "monitoring", Ref: "monitoring.alert/lane-hold", At: now, Read: true},
		{ID: "latest", App: "monitoring", Ref: "monitoring.alert/lane-hold", At: now.Add(time.Second), Read: true},
		{ID: "unread", App: "monitoring", Ref: "monitoring.alert/lane-hold", At: now.Add(2 * time.Second)},
		{ID: "mention", App: "work", Category: protocol.NotificationMention, At: now},
	}
	grouped := inboxNotices(notes, nil)
	if len(grouped) != 3 || grouped[0].ID != "latest" || grouped[0].Occurrences != 2 || !grouped[1].Unread {
		t.Fatalf("unexpected groups: %+v", grouped)
	}
}

func TestInboxActorProjection(t *testing.T) {
	items := []InboxListItem{
		{ID: "mention", Ref: "x/1", Kind: "notification", Note: &platform.Notification{Category: protocol.NotificationMention, Key: "mention:c1"}},
		{ID: "private", Ref: "x/2", Kind: "notification", Note: &platform.Notification{Category: protocol.NotificationMention, Key: "mention:c2", Withheld: true}},
		{ID: "question:q", Ref: QuestionType + "/q", Intent: "question", Task: &InboxItemTask{}},
		{ID: "approval", Ref: ApprovalType + "/a", Intent: "approval", Task: &InboxItemTask{}},
		{ID: "legacy", Ref: "x/3", Kind: "notification", Note: &platform.Notification{Title: "alice mentioned you"}},
	}
	calls := map[string]int{}
	source := InboxSources{Records: func(typ string, q platform.Query) (InboxRecords, *platform.Error) {
		calls[typ]++
		switch typ {
		case protocol.CommentType:
			return InboxRecords{Records: []any{protocol.RecordComment{Record: platform.Record{ID: "c1"}, Target: "x/1", By: "member-a"}, protocol.RecordComment{Record: platform.Record{ID: "c2"}, Target: "x/2", By: "private"}}}, nil
		case QuestionType:
			return InboxRecords{Records: []any{protocol.AgentQuestion{Record: platform.Record{ID: "q"}, Caller: &protocol.AICaller{Kind: "mcp", Name: "Agent"}}}}, nil
		case ApprovalType:
			return InboxRecords{Records: []any{protocol.ApprovalRequest{Record: platform.Record{ID: "a"}, Requester: "member-b"}}}, nil
		}
		return InboxRecords{}, nil
	}}
	source.enrichActors(items)
	if items[0].ActorMember != "member-a" || items[1].ActorMember != "" || items[2].ActorKind != "ai" || items[2].ActorName != "Agent" || items[3].ActorMember != "member-b" || items[4].ActorMember != "" {
		t.Fatalf("invalid actor projection: %+v", items)
	}
	if calls[protocol.CommentType] != 1 || calls[QuestionType] != 1 || calls[ApprovalType] != 1 {
		t.Fatalf("unbounded source reads: %v", calls)
	}
}

func TestInboxEnterpriseTriageShardingAndSearch(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	later := now.Add(3 * time.Hour)
	past := now.Add(-1 * time.Hour)

	state := InboxState{
		Record:     platform.Record{ID: "admin-1"},
		Member:     "admin-1",
		ReadBefore: now.Add(-10 * time.Minute),
		Muted:      []string{"watched"},
		Items: []InboxItemState{
			{Key: "notification:n-read-reopened", UnreadState: "unread", UpdatedAt: now},
			{Key: "notification:n-archived", Archived: true, UnreadState: "read", UpdatedAt: now},
			{Key: "notification:n-snoozed", SnoozedUntil: later, UnreadState: "read", UpdatedAt: now},
			{Key: "notification:n-woke", SnoozedUntil: past, UnreadState: "read", UpdatedAt: now.Add(-2 * time.Hour)},
		},
	}
	byKey := inboxStateMap(state)

	notes := []platform.Notification{
		{ID: "n-old-unread", App: "work", Category: protocol.NotificationSystem, Title: "Old notice", At: now.Add(-30 * time.Minute), Read: false},
		{ID: "n-read-reopened", App: "relations", Category: protocol.NotificationMention, Key: "mention:c1", Title: "Mentioned on contract", At: now.Add(-20 * time.Minute), Read: true},
		{ID: "n-comment", App: "relations", Category: protocol.NotificationMention, Key: "comment:c2", Title: "Comment on order", At: now.Add(-5 * time.Minute), Read: false},
		{ID: "n-watched", App: "relations", Category: protocol.NotificationSystem, Key: "change:sales/1", Title: "Watched record changed", At: now.Add(-2 * time.Minute), Read: false},
		{ID: "n-alert-open", App: "monitoring", Category: protocol.NotificationSystem, Ref: "monitoring.alert/disk-free", Title: "Disk low", At: now.Add(-1 * time.Minute), Read: false},
		{ID: "n-alert-resolved", App: "monitoring", Category: protocol.NotificationSystem, Ref: "monitoring.alert/lane-hold", Title: "Lane hold", At: now.Add(-3 * time.Minute), Read: true},
		{ID: "n-archived", App: "work", Category: protocol.NotificationSystem, Title: "Archived update", At: now.Add(-4 * time.Minute), Read: false},
		{ID: "n-snoozed", App: "work", Category: protocol.NotificationSystem, Title: "Snoozed update", At: now.Add(-4 * time.Minute), Read: false},
		{ID: "n-woke", App: "work", Category: protocol.NotificationSystem, Title: "Woken reminder", At: now.Add(-2 * time.Hour), Read: true},
	}

	items := inboxNotices(notes, nil)
	for i := range items {
		applyItemTriage(&items[i], state, byKey, true, now)
	}

	allPage := inboxFilteredPage(items, "all", inboxCursor{}, 40, false, "", nil)
	for _, it := range allPage.Items {
		if it.ID == "n-archived" || it.ID == "n-snoozed" || it.ID == "n-watched" || it.ID == "n-alert-resolved" {
			t.Fatalf("unexpected item in active all shard: %+v", it)
		}
	}
	if allPage.Unread["mentions"] != 2 {
		t.Fatalf("expected 2 unread mentions (reopened mention + fresh comment), got %d (%+v)", allPage.Unread["mentions"], allPage.Unread)
	}
	if allPage.Unread["alerts"] != 1 {
		t.Fatalf("expected 1 unread alert, got %d (%+v)", allPage.Unread["alerts"], allPage.Unread)
	}

	alertsPage := inboxFilteredPage(items, "alerts", inboxCursor{}, 40, false, "", nil)
	if len(alertsPage.Items) != 2 {
		t.Fatalf("expected 2 alert items in alerts shard, got %d", len(alertsPage.Items))
	}
	notifPage := inboxFilteredPage(items, "notifications", inboxCursor{}, 40, false, "", nil)
	for _, it := range notifPage.Items {
		if it.Intent == "alert" {
			t.Fatalf("operational alert leaked into personal notifications shard: %+v", it)
		}
	}
	closedPage := inboxFilteredPage(items, "closed", inboxCursor{}, 40, false, "", nil)
	if len(closedPage.Items) != 2 {
		t.Fatalf("expected archived + snoozed items in closed shard, got %d (%+v)", len(closedPage.Items), closedPage.Items)
	}
	unreadSearch := inboxFilteredPage(items, "all", inboxCursor{}, 40, true, "contract", nil)
	if len(unreadSearch.Items) != 1 || unreadSearch.Items[0].ID != "n-read-reopened" {
		t.Fatalf("expected unread search to match reopened contract mention, got %+v", unreadSearch.Items)
	}
}

func TestInboxUnifiedEntityDutyAndWarningStates(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	today := "2026-12-16"

	entities := []platform.RecordTypeInfo{
		{
			Type:    "ops.holditem",
			Title:   "Hold item",
			App:     "ops",
			Display: "title",
			View:    json.RawMessage(`{"inbox":{"member":"owner","due":"dueon","open":{"state":["onhold","active"]}}}`),
			Lifecycle: &platform.LifecycleInfo{
				Field: "state",
				States: []platform.State{
					{Name: "onhold", Title: "On hold", Tone: "warning"},
					{Name: "active", Title: "Active", Tone: "info"},
					{Name: "done", Title: "Done", Tone: "success"},
				},
			},
		},
		{
			Type:    "ops.directqueue",
			Title:   "Direct queue",
			App:     "ops",
			Display: "title",
			View:    json.RawMessage(`{"inbox":{"member":"assignee","open":{"state":["open"]}}}`),
			Lifecycle: &platform.LifecycleInfo{
				Field: "state",
				States: []platform.State{
					{Name: "open", Title: "Open", Tone: "warning"},
					{Name: "resolved", Title: "Resolved", Tone: "success"},
				},
			},
		},
	}

	allRows := map[string][]map[string]any{
		"ops.holditem": {
			{"id": "H-WARN-FUTURE", "title": "Held batch due in 2 days", "owner": "sup-a", "state": "onhold", "dueon": "2026-12-18", "changed": map[string]any{"at": now}},
			{"id": "H-INFO-FUTURE", "title": "Normal active item due next year", "owner": "sup-a", "state": "active", "dueon": "2027-02-15", "changed": map[string]any{"at": now}},
			{"id": "H-INFO-DUE", "title": "Active item due today", "owner": "sup-a", "state": "active", "dueon": "2026-12-16", "changed": map[string]any{"at": now}},
			{"id": "H-OTHER-OWNER", "title": "Held batch owned by sup-b", "owner": "sup-b", "state": "onhold", "dueon": "2026-12-16", "changed": map[string]any{"at": now}},
		},
		"ops.directqueue": {
			{"id": "Q-OPEN-A", "title": "Open queue item for sup-a", "assignee": "sup-a", "state": "open", "changed": map[string]any{"at": now}},
			{"id": "Q-DONE-A", "title": "Resolved item for sup-a", "assignee": "sup-a", "state": "resolved", "changed": map[string]any{"at": now}},
			{"id": "Q-OPEN-B", "title": "Open queue item for sup-b", "assignee": "sup-b", "state": "open", "changed": map[string]any{"at": now}},
		},
	}

	matchDomain := func(row map[string]any, rawDomain json.RawMessage) bool {
		var clauses [][]any
		if err := json.Unmarshal(rawDomain, &clauses); err != nil {
			return false
		}
		for _, c := range clauses {
			field := fmt.Sprint(c[0])
			op := fmt.Sprint(c[1])
			val := fmt.Sprint(row[field])
			switch op {
			case "=":
				if val != fmt.Sprint(c[2]) {
					return false
				}
			case "<=":
				if val > fmt.Sprint(c[2]) {
					return false
				}
			case "in":
				allowed, _ := c[2].([]any)
				hit := false
				for _, a := range allowed {
					if val == fmt.Sprint(a) {
						hit = true
						break
					}
				}
				if !hit {
					return false
				}
			}
		}
		return true
	}

	queryFor := func(member string) []string {
		src := InboxSources{
			Member:   member,
			Today:    today,
			Now:      now,
			Entities: func() []platform.RecordTypeInfo { return entities },
			Read: func(name string) (any, *platform.Error) {
				return []any{}, nil
			},
			Records: func(typ string, q platform.Query) (InboxRecords, *platform.Error) {
				var matched []any
				for _, row := range allRows[typ] {
					if matchDomain(row, q.Domain) {
						matched = append(matched, row)
					}
				}
				return InboxRecords{Records: matched, Total: len(matched)}, nil
			},
			Say: func(s string) string { return s },
		}
		page, err := src.Page(url.Values{"tab": []string{"todo"}})
		if err != nil {
			t.Fatalf("unexpected error for %s: %v", member, err)
		}
		var ids []string
		for _, it := range page.Items {
			ids = append(ids, it.ID)
		}
		slices.Sort(ids)
		return ids
	}

	supA := queryFor("sup-a")
	wantA := []string{"ops.directqueue/Q-OPEN-A", "ops.holditem/H-INFO-DUE", "ops.holditem/H-WARN-FUTURE"}
	if !slices.Equal(supA, wantA) {
		t.Fatalf("sup-a todo mismatch: got %v, want %v", supA, wantA)
	}

	supB := queryFor("sup-b")
	wantB := []string{"ops.directqueue/Q-OPEN-B", "ops.holditem/H-OTHER-OWNER"}
	if !slices.Equal(supB, wantB) {
		t.Fatalf("sup-b todo mismatch: got %v, want %v", supB, wantB)
	}

	clerk := queryFor("clerk-1")
	if len(clerk) != 0 {
		t.Fatalf("unassigned clerk should have 0 todos, got %v", clerk)
	}
}

func TestInboxAutoDerivationAndPolicyOverride(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	today := "2026-12-16"

	onboarding := platform.RecordTypeInfo{
		Type:    "ops.onboarding",
		Title:   "Onboarding",
		App:     "build",
		Display: "title",
		Fields: []platform.FieldInfo{
			{Name: "title", Type: "string"},
			{Name: "applicant", Type: "member"},
		},
		Lifecycle: &platform.LifecycleInfo{
			Field:   "state",
			Initial: "draft",
			States: []platform.State{
				{Name: "draft", Title: "Draft", Tone: "neutral"},
				{Name: "inprogress", Title: "In progress", Tone: "info"},
				{Name: "completed", Title: "Completed", Tone: "success"},
				{Name: "cancelled", Title: "Cancelled", Tone: "neutral"},
			},
			Transitions: []platform.TransitionInfo{
				{Name: "begin", Schema: "build.ops.onboarding.begin", From: []string{"draft"}, To: []string{"inprogress"}},
				{Name: "complete", Schema: "build.ops.onboarding.complete", From: []string{"inprogress"}, To: []string{"completed"}},
				{Name: "cancel", Schema: "build.ops.onboarding.cancel", From: []string{"draft", "inprogress"}, To: []string{"cancelled"}},
			},
		},
	}

	nonconformance := platform.RecordTypeInfo{
		Type:    "ops.issue",
		Title:   "Issue",
		App:     "build",
		Display: "title",
		Fields: []platform.FieldInfo{
			{Name: "title", Type: "string"},
			{Name: "reportedby", Type: "member", ReadOnly: true},
			{Name: "owner", Type: "member"},
		},
		Lifecycle: &platform.LifecycleInfo{
			Field:   "state",
			Initial: "open",
			States: []platform.State{
				{Name: "open", Title: "Open", Tone: "warning"},
				{Name: "investigating", Title: "Investigating", Tone: "info"},
				{Name: "resolved", Title: "Resolved", Tone: "success"},
			},
			Transitions: []platform.TransitionInfo{
				{Name: "investigate", Schema: "build.ops.issue.investigate", From: []string{"open"}, To: []string{"investigating"}},
				{Name: "resolve", Schema: "build.ops.issue.resolve", From: []string{"open", "investigating"}, To: []string{"resolved"}},
			},
		},
	}

	actionRoles := map[string][]string{
		"build.ops.onboarding.begin":    {"coordinator"},
		"build.ops.onboarding.complete": {"coordinator"},
		"build.ops.onboarding.cancel":   {"coordinator"},
		"build.ops.issue.investigate":   {"supervisor"},
		"build.ops.issue.resolve":       {"supervisor"},
	}

	autoOnboarding := ApplyEffectiveInboxView(onboarding, "ops-pkg", actionRoles, nil)
	var obView struct {
		Lanes string `json:"lanes"`
		Inbox struct {
			Member string              `json:"member"`
			Roles  []string            `json:"roles"`
			Open   map[string][]string `json:"open"`
			Source string              `json:"source"`
		} `json:"inbox"`
	}
	if err := json.Unmarshal(autoOnboarding.View, &obView); err != nil {
		t.Fatalf("unmarshal auto onboarding view: %v", err)
	}
	if obView.Inbox.Member != "" || !slices.Equal(obView.Inbox.Roles, []string{"coordinator"}) || !slices.Equal(obView.Inbox.Open["state"], []string{"inprogress"}) || obView.Lanes != "state" || obView.Inbox.Source != "auto" {
		t.Fatalf("unexpected auto onboarding inbox derivation: %+v", obView)
	}

	autoIssue := ApplyEffectiveInboxView(nonconformance, "ops-pkg", actionRoles, nil)
	var issueView struct {
		Inbox struct {
			Member string              `json:"member"`
			Roles  []string            `json:"roles"`
			Open   map[string][]string `json:"open"`
		} `json:"inbox"`
	}
	if err := json.Unmarshal(autoIssue.View, &issueView); err != nil {
		t.Fatalf("unmarshal auto issue view: %v", err)
	}
	if issueView.Inbox.Member != "owner" || len(issueView.Inbox.Roles) != 0 || !slices.Equal(issueView.Inbox.Open["state"], []string{"open", "investigating"}) {
		t.Fatalf("unexpected auto issue inbox derivation: %+v", issueView)
	}

	disabled := ApplyEffectiveInboxView(onboarding, "ops-pkg", actionRoles, &InboxPolicy{App: "ops", Object: "ops.onboarding", Enabled: false})
	var disView struct {
		Inbox struct {
			Disabled bool `json:"disabled"`
		} `json:"inbox"`
	}
	_ = json.Unmarshal(disabled.View, &disView)
	if !disView.Inbox.Disabled {
		t.Fatalf("expected disabled policy override to mark disabled=true, got %s", string(disabled.View))
	}

	customOverride := ApplyEffectiveInboxView(onboarding, "ops-pkg", actionRoles, &InboxPolicy{
		App:        "ops",
		Object:     "ops.onboarding",
		Enabled:    true,
		Roles:      []string{"director"},
		OpenStates: []string{"draft", "inprogress"},
	})

	rowsByType := map[string][]map[string]any{
		"ops.onboarding": {
			{"id": "OB-DRAFT", "title": "Draft onboarding", "state": "draft", "changed": map[string]any{"at": now}},
			{"id": "OB-ACTIVE", "title": "Active onboarding", "state": "inprogress", "changed": map[string]any{"at": now}},
			{"id": "OB-DONE", "title": "Completed onboarding", "state": "completed", "changed": map[string]any{"at": now}},
		},
		"ops.issue": {
			{"id": "IS-1", "title": "Assigned issue", "owner": "coord-1", "state": "open", "changed": map[string]any{"at": now}},
		},
	}

	matchDomain := func(row map[string]any, rawDomain json.RawMessage) bool {
		var clauses [][]any
		if err := json.Unmarshal(rawDomain, &clauses); err != nil {
			return false
		}
		for _, c := range clauses {
			field, op, val := fmt.Sprint(c[0]), fmt.Sprint(c[1]), fmt.Sprint(row[fmt.Sprint(c[0])])
			_ = field
			switch op {
			case "=":
				if val != fmt.Sprint(c[2]) {
					return false
				}
			case "in":
				allowed, _ := c[2].([]any)
				hit := false
				for _, a := range allowed {
					if val == fmt.Sprint(a) {
						hit = true
						break
					}
				}
				if !hit {
					return false
				}
			}
		}
		return true
	}

	queryMember := func(member string, roleSet []string, ents []platform.RecordTypeInfo) []string {
		src := InboxSources{
			Member:   member,
			Today:    today,
			Now:      now,
			Entities: func() []platform.RecordTypeInfo { return ents },
			HoldsRole: func(_ string, roles []string) bool {
				for _, r := range roles {
					if slices.Contains(roleSet, r) {
						return true
					}
				}
				return false
			},
			Read: func(string) (any, *platform.Error) { return []any{}, nil },
			Records: func(typ string, q platform.Query) (InboxRecords, *platform.Error) {
				var matched []any
				for _, r := range rowsByType[typ] {
					if matchDomain(r, q.Domain) {
						matched = append(matched, r)
					}
				}
				return InboxRecords{Records: matched, Total: len(matched)}, nil
			},
			Say: func(s string) string { return s },
		}
		page, err := src.Page(url.Values{"tab": []string{"todo"}})
		if err != nil {
			t.Fatalf("Page error: %v", err)
		}
		var ids []string
		for _, it := range page.Items {
			ids = append(ids, it.ID)
		}
		slices.Sort(ids)
		return ids
	}

	coordTodos := queryMember("coord-1", []string{"coordinator"}, []platform.RecordTypeInfo{autoOnboarding, autoIssue})
	if !slices.Equal(coordTodos, []string{"ops.issue/IS-1", "ops.onboarding/OB-ACTIVE"}) {
		t.Fatalf("coordinator todos mismatch: got %v", coordTodos)
	}

	staffTodos := queryMember("staff-1", []string{"staff"}, []platform.RecordTypeInfo{autoOnboarding, autoIssue})
	if len(staffTodos) != 0 {
		t.Fatalf("ordinary staff reader should not receive role-pool todos, got %v", staffTodos)
	}

	directorTodos := queryMember("dir-1", []string{"director"}, []platform.RecordTypeInfo{customOverride})
	if !slices.Equal(directorTodos, []string{"ops.onboarding/OB-ACTIVE", "ops.onboarding/OB-DRAFT"}) {
		t.Fatalf("director custom policy override todos mismatch: got %v", directorTodos)
	}
}

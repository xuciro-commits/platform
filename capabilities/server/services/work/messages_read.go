package work

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
)

const ephemeralTTL = 10 * time.Second

type ephemeralEntry struct {
	kind      string
	expiresAt time.Time
}

type EphemeralHub struct {
	mu      sync.Mutex
	buckets map[string]map[string]ephemeralEntry
}

var DefaultEphemeralHub = &EphemeralHub{buckets: map[string]map[string]ephemeralEntry{}}

func ephemeralKey(tenant, channel string) string {
	return tenant + "\x00" + channel
}

func (h *EphemeralHub) Record(tenant, channel, member, kind string, now time.Time) {
	if tenant == "" || channel == "" || member == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	key := ephemeralKey(tenant, channel)
	room := h.buckets[key]
	if room == nil {
		room = map[string]ephemeralEntry{}
		h.buckets[key] = room
	}
	for id, entry := range room {
		if !now.Before(entry.expiresAt) {
			delete(room, id)
		}
	}
	room[member] = ephemeralEntry{kind: kind, expiresAt: now.Add(ephemeralTTL)}
}

func (h *EphemeralHub) Typing(tenant, channel string, now time.Time) []string {
	if tenant == "" || channel == "" {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	key := ephemeralKey(tenant, channel)
	room := h.buckets[key]
	if len(room) == 0 {
		return nil
	}
	var out []string
	for member, entry := range room {
		if !now.Before(entry.expiresAt) {
			delete(room, member)
			continue
		}
		if entry.kind == "typing" {
			out = append(out, member)
		}
	}
	if len(room) == 0 {
		delete(h.buckets, key)
	}
	slices.Sort(out)
	return out
}

type MessagesSources struct {
	Tenant      string
	Member      string
	Now         time.Time
	Store       *records.Store
	Ephemeral   *EphemeralHub
	MemberName  func(id string) string
	Directory   func() []protocol.MessageMemberEntry
	InOrgUnit   func(memberID, orgUnit string) bool
	InspectCard func(ref string) protocol.ObjectCardItem
	SearchSQL   func(ctx context.Context, channels []string, q string, filesOnly bool, limit int) ([]string, bool)
	WakeScope   func(scope string)
}

func (s MessagesSources) hub() *EphemeralHub {
	if s.Ephemeral != nil {
		return s.Ephemeral
	}
	return DefaultEphemeralHub
}

func storeRowsWithArchived[T any](store *records.Store, typ string, includeArchived bool) []T {
	if store == nil {
		return nil
	}
	store.Lock()
	et := store.Type(typ)
	if et == nil {
		store.Unlock()
		return nil
	}
	rows := et.Rows()
	out := make([]T, 0, rows.Len())
	for _, r := range rows.All() {
		if includeArchived || !reflect.Indirect(r.Value).Field(0).Interface().(platform.Record).Archived {
			out = append(out, reflect.Indirect(r.Value).Interface().(T))
		}
	}
	store.Unlock()
	return out
}

func storeRows[T any](store *records.Store, typ string) []T {
	return storeRowsWithArchived[T](store, typ, false)
}

func storeGetWithArchived[T any](store *records.Store, typ, id string, includeArchived bool) (T, bool) {
	var zero T
	if store == nil || id == "" {
		return zero, false
	}
	store.Lock()
	defer store.Unlock()
	et := store.Type(typ)
	if et == nil {
		return zero, false
	}
	row := et.Rows().Get(id)
	if row == nil || (!includeArchived && reflect.Indirect(row.Value).Field(0).Interface().(platform.Record).Archived) {
		return zero, false
	}
	return reflect.Indirect(row.Value).Interface().(T), true
}

func storeGet[T any](store *records.Store, typ, id string) (T, bool) {
	return storeGetWithArchived[T](store, typ, id, false)
}

func storeAgentIdentities(store *records.Store) ([]protocol.MessageMemberEntry, map[string]string) {
	names := map[string]string{
		"assistant":      "Assistant",
		"app:ai":         "Assistant",
		"app:agent":      "Assistant",
		"app:automate":   "Automation",
		"app:monitoring": "Monitoring",
	}
	agents := []protocol.MessageMemberEntry{
		{ID: "assistant", Name: "Assistant", Agent: true, Online: true},
	}
	if store != nil {
		store.Lock()
		if et := store.Type(protocol.DelegationType); et != nil {
			for _, r := range et.Rows().All() {
				v := reflect.Indirect(r.Value)
				if v.Kind() != reflect.Struct || v.Field(0).Interface().(platform.Record).Archived {
					continue
				}
				nameField := v.FieldByName("Name")
				titleField := v.FieldByName("Title")
				stateField := v.FieldByName("State")
				if !nameField.IsValid() || !stateField.IsValid() {
					continue
				}
				name := strings.TrimSpace(nameField.String())
				if name == "" {
					continue
				}
				label := name
				if titleField.IsValid() && strings.TrimSpace(titleField.String()) != "" {
					label = strings.TrimSpace(titleField.String())
				}
				handle := "agent:" + name
				names[handle] = label
				if _, exists := names[name]; !exists {
					names[name] = label
				}
				if stateField.String() == "active" {
					agents = append(agents, protocol.MessageMemberEntry{
						ID:     handle,
						Name:   label,
						Agent:  true,
						Online: true,
					})
				}
			}
		}
		store.Unlock()
	}
	return agents, names
}

func (s MessagesSources) resolvePeople(ids []string) map[string]string {
	clean := normalizeMembers(ids)
	if len(clean) == 0 {
		return nil
	}
	out := make(map[string]string, len(clean))
	_, agentNames := storeAgentIdentities(s.Store)
	for _, id := range clean {
		if s.MemberName != nil {
			if name := s.MemberName(id); name != "" {
				out[id] = name
			}
		}
		if out[id] == "" {
			if label, ok := agentNames[id]; ok {
				out[id] = label
			} else if visitor, ok := strings.CutPrefix(id, "visitor:"); ok && strings.TrimSpace(visitor) != "" {
				out[id] = strings.TrimSpace(visitor)
			}
		}
	}
	return out
}

func (s MessagesSources) canRead(ch WorkChannel) bool {
	if s.Member == "" {
		return false
	}
	switch ch.Kind {
	case "open", "public":
		return true
	case "self":
		return ch.Creator == s.Member || slices.Contains(ch.Participants, s.Member)
	case "direct":
		return slices.Contains(ch.Participants, s.Member)
	case "private":
		if slices.Contains(ch.Participants, s.Member) {
			return true
		}
		return ch.OrgUnit != "" && s.InOrgUnit != nil && s.InOrgUnit(s.Member, ch.OrgUnit)
	}
	return false
}

func (s MessagesSources) isJoined(ch WorkChannel) bool {
	switch ch.Kind {
	case "open", "self", "direct":
		return s.canRead(ch)
	case "public":
		return slices.Contains(ch.Participants, s.Member)
	case "private":
		return s.canRead(ch)
	}
	return false
}

func (s MessagesSources) memberPrefsByChannel() map[string]WorkChannelMember {
	all := storeRows[WorkChannelMember](s.Store, ChannelMemberType)
	out := map[string]WorkChannelMember{}
	for _, pref := range all {
		if pref.Member == s.Member {
			out[pref.Channel] = pref
		}
	}
	return out
}

func isGroupDirectChannel(ch WorkChannel) bool {
	return ch.Kind == "direct" && (len(ch.Participants) > 2 || strings.HasPrefix(ch.ID, "GDM-"))
}

func resolveGroupDirectTitle(ch WorkChannel, viewer string, resolveName func(string) string) string {
	var peers []string
	for _, p := range ch.Participants {
		if p != viewer {
			peers = append(peers, p)
		}
	}
	rawDefault := strings.Join(peers, ", ")
	if ch.Name != "" && ch.Name != rawDefault {
		return ch.Name
	}
	var names []string
	for _, p := range peers {
		label := resolveName(p)
		if label == "" {
			if p == "assistant" {
				label = "Assistant"
			} else {
				label = p
			}
		}
		names = append(names, label)
	}
	if len(names) > 0 {
		return strings.Join(names, ", ")
	}
	return cmp.Or(ch.Name, ch.ID)
}

func effectiveReadSeq(pref WorkChannelMember) int {
	if pref.UnreadOverrideSeq > 0 && pref.UnreadOverrideSeq <= pref.LastReadSeq {
		return pref.UnreadOverrideSeq - 1
	}
	return pref.LastReadSeq
}

func (s MessagesSources) channelUnreadCounts(channels []WorkChannel, prefs map[string]WorkChannelMember, allMessages []WorkMessage) (map[string]int, map[string]int) {
	unreadByCh := map[string]int{}
	mentionsByCh := map[string]int{}
	joinedSet := map[string]int{}
	overrideSet := map[string]int{}
	mutedSet := map[string]bool{}
	for _, ch := range channels {
		if !s.isJoined(ch) {
			continue
		}
		pref := prefs[ch.ID]
		joinedSet[ch.ID] = effectiveReadSeq(pref)
		overrideSet[ch.ID] = pref.UnreadOverrideSeq
		mutedSet[ch.ID] = pref.Muted
	}
	for _, m := range allMessages {
		readSeq, tracked := joinedSet[m.Channel]
		if !tracked || !m.RetractedAt.IsZero() {
			continue
		}
		manualUnread := overrideSet[m.Channel] > 0 && m.Seq >= overrideSet[m.Channel]
		if m.By == s.Member && !manualUnread {
			continue
		}
		if m.ThreadRoot == "" && m.Seq > readSeq {
			if !mutedSet[m.Channel] || manualUnread {
				unreadByCh[m.Channel]++
			}
			if m.By != s.Member && slices.Contains(m.Mentions, s.Member) {
				mentionsByCh[m.Channel]++
			}
		} else if m.ThreadRoot != "" && m.Seq > readSeq && m.By != s.Member && slices.Contains(m.Mentions, s.Member) {
			mentionsByCh[m.Channel]++
		}
	}
	return unreadByCh, mentionsByCh
}

func toChannelNav(ch WorkChannel, pref WorkChannelMember, joined bool, unread, mentions int) protocol.ChannelNavItem {
	var lastAt *time.Time
	if !ch.LastMessageAt.IsZero() {
		at := ch.LastMessageAt
		lastAt = &at
	}
	return protocol.ChannelNavItem{
		ID:             ch.ID,
		Name:           ch.Name,
		Description:    ch.Description,
		Kind:           ch.Kind,
		OrgUnit:        ch.OrgUnit,
		Archived:       ch.Archived,
		Pinned:         pref.Pinned,
		Muted:          pref.Muted,
		Group:          pref.Group,
		Joined:         joined,
		UnreadCount:    unread,
		MentionCount:   mentions,
		LastMainSeq:    ch.LastMainSeq,
		LastMessageAt:  lastAt,
		LastPreview:    ch.LastPreview,
		Participants:   slices.Clone(ch.Participants),
		PinnedMessages: slices.Clone(ch.PinnedMessages),
	}
}

func (s MessagesSources) Summary() protocol.MessagesSummaryView {
	channels := storeRows[WorkChannel](s.Store, ChannelType)
	prefs := s.memberPrefsByChannel()
	messages := storeRows[WorkMessage](s.Store, MessageType)
	unreadByCh, mentionsByCh := s.channelUnreadCounts(channels, prefs, messages)
	var out protocol.MessagesSummaryView
	for _, ch := range channels {
		if !s.isJoined(ch) {
			continue
		}
		out.UnreadMentions += mentionsByCh[ch.ID]
		if ch.Kind == "direct" {
			out.UnreadDirect += unreadByCh[ch.ID]
		} else if ch.Kind != "self" {
			out.UnreadChannels += unreadByCh[ch.ID]
		}
	}
	return out
}

func (s MessagesSources) Sidebar() protocol.MessagesSidebarView {
	channels := storeRows[WorkChannel](s.Store, ChannelType)
	prefs := s.memberPrefsByChannel()
	messages := storeRows[WorkMessage](s.Store, MessageType)
	unreadByCh, mentionsByCh := s.channelUnreadCounts(channels, prefs, messages)

	directoryByID := map[string]protocol.MessageMemberEntry{}
	storeAgents, agentNames := storeAgentIdentities(s.Store)
	for _, ag := range storeAgents {
		directoryByID[ag.ID] = ag
	}
	if s.Directory != nil {
		for _, entry := range s.Directory() {
			directoryByID[entry.ID] = entry
		}
	}
	var agentsOut []protocol.MessageMemberEntry
	for _, entry := range directoryByID {
		if entry.Agent && entry.ID != s.Member {
			agentsOut = append(agentsOut, entry)
		}
	}
	slices.SortFunc(agentsOut, func(a, b protocol.MessageMemberEntry) int {
		if (a.ID == "assistant") != (b.ID == "assistant") {
			if a.ID == "assistant" {
				return -1
			}
			return 1
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})

	var navChannels []protocol.ChannelNavItem
	var directs []protocol.DirectNavItem
	for _, ch := range channels {
		if !s.canRead(ch) || ch.Kind == "self" {
			continue
		}
		pref := prefs[ch.ID]
		if ch.Kind == "direct" {
			if isGroupDirectChannel(ch) {
				groupName := resolveGroupDirectTitle(ch, s.Member, func(id string) string {
					return cmp.Or(directoryByID[id].Name, agentNames[id])
				})
				directs = append(directs, protocol.DirectNavItem{
					ChannelID:    ch.ID,
					Name:         groupName,
					UnreadCount:  unreadByCh[ch.ID],
					IsGroup:      true,
					Participants: slices.Clone(ch.Participants),
					MemberCount:  len(ch.Participants),
				})
				continue
			}
			peerID := s.Member
			for _, p := range ch.Participants {
				if p != s.Member {
					peerID = p
					break
				}
			}
			meta, hasMeta := directoryByID[peerID]
			name := cmp.Or(meta.Name, agentNames[peerID], ch.Name)
			isAgent := (hasMeta && meta.Agent) || peerID == "assistant" || strings.HasPrefix(peerID, "agent:")
			directs = append(directs, protocol.DirectNavItem{
				ChannelID:    ch.ID,
				MemberID:     peerID,
				Name:         name,
				Avatar:       meta.Avatar,
				Agent:        isAgent,
				Online:       meta.Online || isAgent,
				StatusText:   meta.StatusText,
				StatusTone:   meta.StatusTone,
				StatusUntil:  meta.StatusUntil,
				QuietActive:  meta.QuietActive,
				UnreadCount:  unreadByCh[ch.ID],
				Participants: slices.Clone(ch.Participants),
				MemberCount:  len(ch.Participants),
			})
			continue
		}
		navChannels = append(navChannels, toChannelNav(ch, pref, s.isJoined(ch), unreadByCh[ch.ID], mentionsByCh[ch.ID]))
	}

	slices.SortFunc(navChannels, func(a, b protocol.ChannelNavItem) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	slices.SortFunc(directs, func(a, b protocol.DirectNavItem) int {
		if a.UnreadCount != b.UnreadCount {
			return cmp.Compare(b.UnreadCount, a.UnreadCount)
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})

	if navChannels == nil {
		navChannels = []protocol.ChannelNavItem{}
	}
	if directs == nil {
		directs = []protocol.DirectNavItem{}
	}
	return protocol.MessagesSidebarView{
		SelfChannelID: selfChannelIDFor(s.Member),
		Channels:      navChannels,
		Directs:       directs,
		Agents:        agentsOut,
	}
}

func toMessageItemView(m WorkMessage, byID map[string]WorkMessage) protocol.MessageItemView {
	var lastReply *time.Time
	if !m.LastReplyAt.IsZero() {
		t := m.LastReplyAt
		lastReply = &t
	}
	var edited *time.Time
	if !m.EditedAt.IsZero() {
		t := m.EditedAt
		edited = &t
	}
	var retracted *time.Time
	if !m.RetractedAt.IsZero() {
		t := m.RetractedAt
		retracted = &t
	}
	var preview *protocol.MessageReplyPreview
	if m.ReplyTo != "" {
		if target, ok := byID[m.ReplyTo]; ok && target.RetractedAt.IsZero() {
			preview = &protocol.MessageReplyPreview{By: target.By, Body: previewText(target.Body)}
		}
	}
	return protocol.MessageItemView{
		ID:           m.ID,
		Channel:      m.Channel,
		Seq:          m.Seq,
		By:           m.By,
		At:           m.At,
		Kind:         m.Kind,
		Body:         m.Body,
		ReplyTo:      m.ReplyTo,
		ReplyPreview: preview,
		ThreadRoot:   m.ThreadRoot,
		ThreadTopic:  m.ThreadTopic,
		ReplyCount:   m.ReplyCount,
		LastReplyAt:  lastReply,
		Repliers:     slices.Clone(m.Repliers),
		Refs:         slices.Clone(m.Refs),
		Mentions:     slices.Clone(m.Mentions),
		Attachments:  slices.Clone(m.Attachments),
		Reactions:    m.Reactions,
		PollID:       m.PollID,
		QuestionID:   m.QuestionID,
		Caller:       m.Caller,
		EditedAt:     edited,
		RetractedAt:  retracted,
		Pinned:       m.Pinned,
	}
}

func toPollView(poll WorkPoll, viewer string, now time.Time) protocol.PollView {
	closed := poll.Closed || (!poll.ClosesAt.IsZero() && !now.Before(poll.ClosesAt))
	counts := map[string]int{}
	votersByOpt := map[string][]string{}
	totalVotes := 0
	for voter, choices := range poll.Votes {
		if len(choices) > 0 {
			totalVotes++
		}
		for _, optID := range choices {
			counts[optID]++
			if !poll.Anonymous {
				votersByOpt[optID] = append(votersByOpt[optID], voter)
			}
		}
	}
	opts := make([]protocol.PollOptionView, 0, len(poll.Options))
	for _, opt := range poll.Options {
		voters := votersByOpt[opt.ID]
		slices.Sort(voters)
		opts = append(opts, protocol.PollOptionView{
			ID:     opt.ID,
			Label:  opt.Label,
			Count:  counts[opt.ID],
			Voters: voters,
		})
	}
	var closesAt *time.Time
	if !poll.ClosesAt.IsZero() {
		t := poll.ClosesAt
		closesAt = &t
	}
	return protocol.PollView{
		ID:         poll.ID,
		Channel:    poll.Channel,
		MessageID:  poll.MessageID,
		Question:   poll.Question,
		Options:    opts,
		MaxChoices: poll.MaxChoices,
		Anonymous:  poll.Anonymous,
		ClosesAt:   closesAt,
		Closed:     closed,
		TotalVotes: totalVotes,
		MyVotes:    slices.Clone(poll.Votes[viewer]),
	}
}

func (s MessagesSources) Stream(q url.Values) (protocol.MessageStreamView, *platform.Error) {
	bad := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	notFound := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}

	channelID := strings.TrimSpace(q.Get("channel"))
	if channelID == "" {
		return protocol.MessageStreamView{}, bad
	}
	limit := 50
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > 200 {
			return protocol.MessageStreamView{}, bad
		}
		limit = n
	}
	beforeSeq := 0
	if q.Has("before") {
		n, err := strconv.Atoi(q.Get("before"))
		if err != nil || n < 0 {
			return protocol.MessageStreamView{}, bad
		}
		beforeSeq = n
	}
	afterSeq := 0
	if q.Has("after") {
		n, err := strconv.Atoi(q.Get("after"))
		if err != nil || n < 0 {
			return protocol.MessageStreamView{}, bad
		}
		afterSeq = n
	}
	threadRoot := strings.TrimSpace(q.Get("thread"))

	ch, exists := storeGetWithArchived[WorkChannel](s.Store, ChannelType, channelID, true)
	if !exists && channelID == selfChannelIDFor(s.Member) {
		ch = WorkChannel{
			Record:       platform.Record{ID: channelID},
			Name:         "Saved messages",
			Kind:         "self",
			Creator:      s.Member,
			Participants: []string{s.Member},
		}
		exists = true
	}
	if !exists || !s.canRead(ch) {
		return protocol.MessageStreamView{}, notFound
	}

	pref, hasPref := storeGet[WorkChannelMember](s.Store, ChannelMemberType, channelMemberID(channelID, s.Member))
	var prefView *protocol.ChannelMemberPref
	if hasPref {
		prefView = &protocol.ChannelMemberPref{
			Role:              pref.Role,
			LastReadSeq:       pref.LastReadSeq,
			UnreadOverrideSeq: pref.UnreadOverrideSeq,
			Muted:             pref.Muted,
			Pinned:            pref.Pinned,
			Group:             pref.Group,
		}
	} else if ch.Creator == s.Member {
		prefView = &protocol.ChannelMemberPref{Role: "owner"}
	}

	allMessages := storeRows[WorkMessage](s.Store, MessageType)
	byID := make(map[string]WorkMessage, len(allMessages))
	var scoped []WorkMessage
	for _, m := range allMessages {
		if m.Channel != channelID {
			continue
		}
		byID[m.ID] = m
		if threadRoot != "" {
			if m.ID != threadRoot && m.ThreadRoot != threadRoot {
				continue
			}
		} else if m.ThreadRoot != "" {
			continue
		}
		if beforeSeq > 0 && m.Seq >= beforeSeq {
			continue
		}
		if afterSeq > 0 && m.Seq <= afterSeq {
			continue
		}
		scoped = append(scoped, m)
	}

	slices.SortFunc(scoped, func(a, b WorkMessage) int {
		if a.Seq != b.Seq {
			return cmp.Compare(a.Seq, b.Seq)
		}
		if order := a.At.Compare(b.At); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})

	hasOlder := false
	if len(scoped) > limit {
		hasOlder = true
		scoped = scoped[len(scoped)-limit:]
	}

	views := make([]protocol.MessageItemView, 0, len(scoped))
	memberIDs := slices.Clone(ch.Participants)
	pollIDs := []string{}
	for _, m := range scoped {
		views = append(views, toMessageItemView(m, byID))
		memberIDs = append(memberIDs, m.By)
		memberIDs = append(memberIDs, m.Repliers...)
		if m.PollID != "" {
			pollIDs = append(pollIDs, m.PollID)
		}
	}

	pollsOut := map[string]protocol.PollView{}
	for _, pid := range pollIDs {
		if poll, ok := storeGet[WorkPoll](s.Store, PollType, pid); ok {
			pv := toPollView(poll, s.Member, s.Now)
			pollsOut[pid] = pv
			for _, opt := range pv.Options {
				memberIDs = append(memberIDs, opt.Voters...)
			}
		}
	}
	typing := s.hub().Typing(s.Tenant, channelID, s.Now)
	memberIDs = append(memberIDs, typing...)

	var scheduledOut []protocol.ScheduledMessageView
	if threadRoot == "" && beforeSeq == 0 && afterSeq == 0 {
		for _, sm := range storeRows[WorkScheduledMessage](s.Store, ScheduledMessageType) {
			if sm.Channel != channelID || sm.By != s.Member || sm.State != "pending" {
				continue
			}
			scheduledOut = append(scheduledOut, protocol.ScheduledMessageView{
				ID:          sm.ID,
				Channel:     sm.Channel,
				Body:        sm.Body,
				Refs:        slices.Clone(sm.Refs),
				Attachments: slices.Clone(sm.Attachments),
				SendAt:      sm.SendAt,
			})
		}
		slices.SortFunc(scheduledOut, func(a, b protocol.ScheduledMessageView) int {
			if order := a.SendAt.Compare(b.SendAt); order != 0 {
				return order
			}
			return cmp.Compare(a.ID, b.ID)
		})
	}

	people := s.resolvePeople(memberIDs)

	navCh := toChannelNav(ch, pref, s.isJoined(ch), 0, 0)
	if isGroupDirectChannel(ch) {
		navCh.Name = resolveGroupDirectTitle(ch, s.Member, func(id string) string {
			return people[id]
		})
	}

	return protocol.MessageStreamView{
		Channel:     navCh,
		Member:      prefView,
		LastReadSeq: effectiveReadSeq(pref),
		Messages:    views,
		Scheduled:   scheduledOut,
		Polls:       pollsOut,
		People:      people,
		Typing:      typing,
		HasOlder:    hasOlder,
	}, nil
}

type feedCursor struct {
	At time.Time `json:"at"`
	ID string    `json:"id"`
}

func (s MessagesSources) Feed(q url.Values) (protocol.MessageFeedPage, *platform.Error) {
	bad := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	tab := cmp.Or(strings.TrimSpace(q.Get("tab")), "unreads")
	if tab != "unreads" && tab != "threads" {
		return protocol.MessageFeedPage{}, bad
	}
	limit := 50
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > 100 {
			return protocol.MessageFeedPage{}, bad
		}
		limit = n
	}
	var cursor feedCursor
	if rawCursor := strings.TrimSpace(q.Get("cursor")); rawCursor != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(rawCursor)
		if err != nil || json.Unmarshal(decoded, &cursor) != nil || cursor.ID == "" {
			return protocol.MessageFeedPage{}, bad
		}
	}

	channels := storeRows[WorkChannel](s.Store, ChannelType)
	chByID := map[string]WorkChannel{}
	for _, ch := range channels {
		if s.canRead(ch) {
			chByID[ch.ID] = ch
		}
	}
	prefs := s.memberPrefsByChannel()
	allMessages := storeRows[WorkMessage](s.Store, MessageType)
	byID := make(map[string]WorkMessage, len(allMessages))
	for _, m := range allMessages {
		byID[m.ID] = m
	}

	var matched []protocol.MessageFeedItem
	for _, m := range allMessages {
		if !m.RetractedAt.IsZero() {
			continue
		}
		ch, readable := chByID[m.Channel]
		if !readable || ch.Kind == "self" {
			continue
		}
		pref := prefs[ch.ID]
		readSeq := effectiveReadSeq(pref)
		if tab == "unreads" {
			manualUnread := pref.UnreadOverrideSeq > 0 && m.Seq >= pref.UnreadOverrideSeq
			if !s.isJoined(ch) || (m.By == s.Member && !manualUnread) {
				continue
			}
			isMention := m.By != s.Member && slices.Contains(m.Mentions, s.Member)
			isUnreadMain := m.ThreadRoot == "" && m.Seq > readSeq && (!pref.Muted || manualUnread)
			if !isUnreadMain && !(isMention && m.Seq > readSeq) {
				continue
			}
			matched = append(matched, protocol.MessageFeedItem{
				ID:          m.ID,
				Channel:     ch.ID,
				ChannelName: ch.Name,
				ChannelKind: ch.Kind,
				Message:     toMessageItemView(m, byID),
				Unread:      true,
			})
		} else {
			if m.ThreadRoot != "" || (m.ReplyCount == 0 && m.ThreadTopic == "") {
				continue
			}
			participated := m.By == s.Member || slices.Contains(m.Repliers, s.Member) || slices.Contains(m.Mentions, s.Member)
			if !participated {
				continue
			}
			matched = append(matched, protocol.MessageFeedItem{
				ID:          m.ID,
				Channel:     ch.ID,
				ChannelName: ch.Name,
				ChannelKind: ch.Kind,
				Message:     toMessageItemView(m, byID),
				Unread:      m.Seq > readSeq,
			})
		}
	}

	slices.SortFunc(matched, func(a, b protocol.MessageFeedItem) int {
		if order := b.Message.At.Compare(a.Message.At); order != 0 {
			return order
		}
		return cmp.Compare(b.ID, a.ID)
	})

	var page []protocol.MessageFeedItem
	var nextCursor string
	var memberIDs []string
	for _, item := range matched {
		if cursor.ID != "" && (item.Message.At.After(cursor.At) || (item.Message.At.Equal(cursor.At) && item.ID >= cursor.ID)) {
			continue
		}
		if len(page) == limit {
			last := page[len(page)-1]
			raw, _ := json.Marshal(feedCursor{At: last.Message.At, ID: last.ID})
			nextCursor = base64.RawURLEncoding.EncodeToString(raw)
			break
		}
		page = append(page, item)
		memberIDs = append(memberIDs, item.Message.By)
	}

	people := s.resolvePeople(memberIDs)

	return protocol.MessageFeedPage{
		Items:      nonNilSlice(page),
		People:     people,
		NextCursor: nextCursor,
	}, nil
}

func (s MessagesSources) ObjectCards(refs []string) (protocol.ObjectCardsAnswer, *platform.Error) {
	if len(refs) > 100 {
		return protocol.ObjectCardsAnswer{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	clean := normalizeRefs(refs)
	cards := make(map[string]protocol.ObjectCardItem, len(clean))
	for _, ref := range clean {
		typ, id, _ := strings.Cut(ref, "/")
		if s.InspectCard == nil {
			cards[ref] = protocol.ObjectCardItem{Ref: ref, Type: typ, ID: id, Readable: false}
			continue
		}
		card := s.InspectCard(ref)
		card.Ref, card.Type, card.ID = ref, typ, id
		if !card.Readable {
			card.Values = nil
			card.Refs = nil
			card.Actions = nil
		}
		cards[ref] = card
	}
	return protocol.ObjectCardsAnswer{Cards: cards}, nil
}

func (s MessagesSources) Search(q url.Values) ([]protocol.MessageSearchHit, *platform.Error) {
	needle := strings.ToLower(strings.TrimSpace(q.Get("q")))
	channelFilter := strings.TrimSpace(q.Get("channel"))
	filesOnly := q.Get("files") == "1" || q.Get("files") == "true"
	if needle == "" && !filesOnly {
		return []protocol.MessageSearchHit{}, nil
	}

	channels := storeRowsWithArchived[WorkChannel](s.Store, ChannelType, true)
	readableByID := map[string]WorkChannel{}
	var readableIDs []string
	for _, ch := range channels {
		if !s.canRead(ch) {
			continue
		}
		if channelFilter != "" && ch.ID != channelFilter {
			continue
		}
		readableByID[ch.ID] = ch
		readableIDs = append(readableIDs, ch.ID)
	}
	if len(readableIDs) == 0 {
		return []protocol.MessageSearchHit{}, nil
	}

	allMessages := storeRows[WorkMessage](s.Store, MessageType)
	var allowedSQL map[string]bool
	if s.SearchSQL != nil {
		if ids, ok := s.SearchSQL(context.Background(), readableIDs, needle, filesOnly, 50); ok {
			allowedSQL = make(map[string]bool, len(ids))
			for _, id := range ids {
				allowedSQL[id] = true
			}
		}
	}

	var hits []protocol.MessageSearchHit
	for _, m := range allMessages {
		if !m.RetractedAt.IsZero() {
			continue
		}
		ch, ok := readableByID[m.Channel]
		if !ok {
			continue
		}
		if filesOnly && len(m.Attachments) == 0 {
			continue
		}
		if allowedSQL != nil {
			if !allowedSQL[m.ID] {
				continue
			}
		} else if needle != "" {
			matched := strings.Contains(strings.ToLower(m.Body), needle) || strings.Contains(strings.ToLower(m.ThreadTopic), needle)
			if !matched {
				for _, att := range m.Attachments {
					if strings.Contains(strings.ToLower(att.Name), needle) {
						matched = true
						break
					}
				}
			}
			if !matched {
				for _, ref := range m.Refs {
					if strings.Contains(strings.ToLower(ref), needle) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}
		hits = append(hits, protocol.MessageSearchHit{
			ID:          m.ID,
			Channel:     ch.ID,
			ChannelName: ch.Name,
			ThreadRoot:  m.ThreadRoot,
			By:          m.By,
			At:          m.At,
			Body:        m.Body,
		})
	}
	slices.SortFunc(hits, func(a, b protocol.MessageSearchHit) int {
		if order := b.At.Compare(a.At); order != 0 {
			return order
		}
		return cmp.Compare(b.ID, a.ID)
	})
	if len(hits) > 50 {
		hits = hits[:50]
	}
	return nonNilSlice(hits), nil
}

func (s MessagesSources) RecordMentions(ref string) ([]protocol.MentionEntry, map[string]string) {
	clean := strings.TrimSpace(ref)
	if clean == "" {
		return []protocol.MentionEntry{}, nil
	}
	channels := storeRowsWithArchived[WorkChannel](s.Store, ChannelType, true)
	readableByID := map[string]WorkChannel{}
	for _, ch := range channels {
		if s.canRead(ch) && ch.Kind != "self" {
			readableByID[ch.ID] = ch
		}
	}
	allMessages := storeRows[WorkMessage](s.Store, MessageType)
	var out []protocol.MentionEntry
	var memberIDs []string
	for _, m := range allMessages {
		if !m.RetractedAt.IsZero() || !slices.Contains(m.Refs, clean) {
			continue
		}
		ch, ok := readableByID[m.Channel]
		if !ok {
			continue
		}
		out = append(out, protocol.MentionEntry{
			ID:          m.ID,
			Channel:     ch.ID,
			ChannelName: ch.Name,
			ThreadRoot:  m.ThreadRoot,
			By:          m.By,
			At:          m.At,
			Body:        m.Body,
		})
		memberIDs = append(memberIDs, m.By)
	}
	slices.SortFunc(out, func(a, b protocol.MentionEntry) int {
		if order := b.At.Compare(a.At); order != 0 {
			return order
		}
		return cmp.Compare(b.ID, a.ID)
	})
	people := s.resolvePeople(memberIDs)
	return nonNilSlice(out), people
}

func (s MessagesSources) Attachment(id string) (protocol.MessageAttachment, *platform.Error) {
	notFound := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	clean := strings.TrimSpace(id)
	if clean == "" || s.Member == "" {
		return protocol.MessageAttachment{}, notFound
	}
	channels := storeRowsWithArchived[WorkChannel](s.Store, ChannelType, true)
	readableByID := map[string]bool{
		selfChannelIDFor(s.Member): true,
	}
	for _, ch := range channels {
		if s.canRead(ch) {
			readableByID[ch.ID] = true
		}
	}
	match := func(items []protocol.MessageAttachment) (protocol.MessageAttachment, bool) {
		for _, att := range items {
			if att.ID == clean || att.Hash == clean || att.Item == clean {
				hash := cmp.Or(att.Hash, att.Item, att.ID)
				if hash != "" {
					att.Hash = hash
					return att, true
				}
			}
		}
		return protocol.MessageAttachment{}, false
	}
	for _, m := range storeRows[WorkMessage](s.Store, MessageType) {
		if !m.RetractedAt.IsZero() || !readableByID[m.Channel] {
			continue
		}
		if att, ok := match(m.Attachments); ok {
			return att, nil
		}
	}
	for _, sm := range storeRows[WorkScheduledMessage](s.Store, ScheduledMessageType) {
		if sm.By != s.Member || sm.State != "pending" || !readableByID[sm.Channel] {
			continue
		}
		if att, ok := match(sm.Attachments); ok {
			return att, nil
		}
	}
	return protocol.MessageAttachment{}, notFound
}

func (s MessagesSources) PostEphemeral(channel, kind string) *platform.Error {
	bad := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	notFound := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}

	channelID := strings.TrimSpace(channel)
	if channelID == "" || (kind != "typing" && kind != "viewing") {
		return bad
	}
	ch, exists := storeGet[WorkChannel](s.Store, ChannelType, channelID)
	if !exists && channelID == selfChannelIDFor(s.Member) {
		exists = true
		ch = WorkChannel{Record: platform.Record{ID: channelID}, Kind: "self", Creator: s.Member, Participants: []string{s.Member}}
	}
	if !exists || !s.canRead(ch) {
		return notFound
	}
	s.hub().Record(s.Tenant, channelID, s.Member, kind, s.Now)
	if s.WakeScope != nil {
		s.WakeScope("channel:" + channelID)
	}
	return nil
}

func nonNilSlice[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}

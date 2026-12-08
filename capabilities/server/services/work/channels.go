package work

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
)

const (
	ChannelType          = runtimeprotocol.WorkChannelType
	ChannelMemberType    = runtimeprotocol.WorkChannelMemberType
	MessageType          = runtimeprotocol.WorkMessageType
	PollType             = runtimeprotocol.WorkPollType
	ScheduledMessageType = runtimeprotocol.WorkScheduledMessageType
)

type WorkChannel = runtimeprotocol.WorkChannel
type WorkChannelMember = runtimeprotocol.WorkChannelMember
type WorkMessage = runtimeprotocol.WorkMessage
type WorkPoll = runtimeprotocol.WorkPoll
type WorkScheduledMessage = runtimeprotocol.WorkScheduledMessage

var allowedChannelKinds = []string{"open", "public", "private", "direct", "self"}

func channelMemberID(channelID, memberID string) string {
	return channelID + "@" + memberID
}

func selfChannelIDFor(memberID string) string {
	return "SELF-" + memberID
}

func directChannelIDFor(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return "DM-" + a + "--" + b
}

func normalizeMembers(ids []string) []string {
	var out []string
	for _, id := range ids {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" && !slices.Contains(out, trimmed) {
			out = append(out, trimmed)
		}
	}
	slices.Sort(out)
	return out
}

func (w *Work) memberInOrgUnit(memberID, orgUnit string, now time.Time) bool {
	if orgUnit == "" || memberID == "" || w.host == nil {
		return false
	}
	day := now.UTC().Format(time.DateOnly)
	return slices.Contains(w.host.Units("member:"+memberID, "", day), orgUnit)
}

func (w *Work) canReadChannel(ch WorkChannel, memberID string, now time.Time) bool {
	if memberID == "" {
		return false
	}
	switch ch.Kind {
	case "open", "public":
		return true
	case "self":
		return ch.Creator == memberID || slices.Contains(ch.Participants, memberID)
	case "direct":
		return slices.Contains(ch.Participants, memberID)
	case "private":
		return slices.Contains(ch.Participants, memberID) || w.memberInOrgUnit(memberID, ch.OrgUnit, now)
	}
	return false
}

func (w *Work) canPostToChannel(ch WorkChannel, memberID string, now time.Time) bool {
	if ch.Archived || memberID == "" {
		return false
	}
	switch ch.Kind {
	case "open":
		return true
	case "public":
		return slices.Contains(ch.Participants, memberID)
	case "self":
		return ch.Creator == memberID || slices.Contains(ch.Participants, memberID)
	case "direct":
		return slices.Contains(ch.Participants, memberID)
	case "private":
		return slices.Contains(ch.Participants, memberID) || w.memberInOrgUnit(memberID, ch.OrgUnit, now)
	}
	return false
}

func (w *Work) channelEntities() []platform.RecordType {
	return []platform.RecordType{
		{
			Type:    ChannelType,
			Title:   "Channel",
			Display: "name",
			Model:   WorkChannel{},
			Scope: platform.Scope{
				Participants: func(record any) []string {
					ch := record.(WorkChannel)
					return append([]string{ch.Creator}, ch.Participants...)
				},
				Share: func(record any, member string) (bool, string) {
					return w.canReadChannel(record.(WorkChannel), member, time.Now()), ""
				},
			},
		},
		{
			Type:  ChannelMemberType,
			Title: "Channel membership",
			Model: WorkChannelMember{},
			Scope: platform.Scope{
				Default:      platform.ScopeOwn,
				Owner:        "member",
				Participants: func(record any) []string { return []string{record.(WorkChannelMember).Member} },
			},
		},
	}
}

func channelActions() []platform.Action {
	any := []string{platform.AnyMember}
	return []platform.Action{
		{
			Schema:      runtimeprotocol.SchemaChannelCreate,
			Target:      ChannelType,
			New:         true,
			Capability:  "messages",
			Title:       "Create channel",
			Description: "Create an open, public, private, direct, or personal channel.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "name", Type: "string", Required: true, Description: "Channel name"},
				{Name: "description", Type: "longtext", Description: "Purpose of the channel"},
				{Name: "kind", Type: "string", Choices: allowedChannelKinds, Description: "Visibility model"},
				{Name: "orgUnit", Type: "string", Description: "Optional organization unit synced for membership"},
				{Name: "participants", Type: "member[]", Description: "Initial channel participants"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaChannelEdit,
			Target:      ChannelType,
			Capability:  "messages",
			Title:       "Edit channel",
			Description: "Rename or update the description and organization unit of a channel.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "name", Type: "string", Description: "Channel name"},
				{Name: "description", Type: "longtext", Description: "Channel description"},
				{Name: "orgUnit", Type: "string", Description: "Synced organization unit"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaChannelJoin,
			Target:      ChannelType,
			New:         true,
			Capability:  "messages",
			Title:       "Join channel",
			Description: "Join a public or open channel.",
			Roles:       any,
			Payload:     []platform.Field{},
		},
		{
			Schema:      runtimeprotocol.SchemaChannelLeave,
			Target:      ChannelType,
			Capability:  "messages",
			Title:       "Leave channel",
			Description: "Leave a public or private channel.",
			Roles:       any,
			Payload:     []platform.Field{},
		},
		{
			Schema:      runtimeprotocol.SchemaChannelInvite,
			Target:      ChannelType,
			Capability:  "messages",
			Title:       "Invite members",
			Description: "Add workspace members to a channel.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "members", Type: "member[]", Required: true, Description: "Members to add"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaChannelRemoveMember,
			Target:      ChannelType,
			Capability:  "messages",
			Title:       "Remove member",
			Description: "Remove a member from a channel.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "member", Type: "member", Required: true, Description: "Member to remove"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaChannelArchive,
			Target:      ChannelType,
			Capability:  "messages",
			Title:       "Archive channel",
			Description: "Archive a channel so no new messages are posted.",
			Roles:       any,
			Payload:     []platform.Field{},
		},
		{
			Schema:      runtimeprotocol.SchemaChannelPinMessage,
			Target:      ChannelType,
			Capability:  "messages",
			Title:       "Pin message",
			Description: "Pin or unpin a message in a channel.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "messageId", Type: "string", Required: true, Description: "Message ID"},
				{Name: "pinned", Type: "boolean", Description: "Whether the message stays pinned"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaChannelRead,
			Target:      ChannelType,
			New:         true,
			Capability:  "messages",
			Title:       "Mark channel read",
			Description: "Advance your read cursor in a channel.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "seq", Type: "integer", Description: "Highest main-stream sequence read"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaChannelPreference,
			Target:      ChannelType,
			New:         true,
			Capability:  "messages",
			Title:       "Set channel preference",
			Description: "Update personal mute, pin, sidebar group, or unread override on a channel.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "muted", Type: "boolean", Description: "Mute notifications for this channel"},
				{Name: "pinned", Type: "boolean", Description: "Pin channel in Starred section"},
				{Name: "group", Type: "string", Description: "Custom sidebar section name"},
				{Name: "unreadOverrideSeq", Type: "integer", Description: "Optional unread marker sequence"},
			},
		},
	}
}

func (w *Work) submitChannel(c platform.Caller, s *pb.Submission, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	denied := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	notFound := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}

	schema := s.GetSchema().GetName()
	targetID := strings.TrimSpace(s.GetTarget().GetId())
	if targetID == "" {
		return nil, invalid
	}

	if schema == runtimeprotocol.SchemaChannelCreate {
		var p struct {
			Name         string   `json:"name"`
			Description  string   `json:"description"`
			Kind         string   `json:"kind"`
			OrgUnit      string   `json:"orgUnit"`
			Participants []string `json:"participants"`
		}
		if json.Unmarshal(s.GetPayload(), &p) != nil {
			return nil, invalid
		}
		kind := cmp.Or(strings.TrimSpace(p.Kind), "public")
		if !slices.Contains(allowedChannelKinds, kind) {
			return nil, invalid
		}
		name := strings.TrimSpace(p.Name)
		members := normalizeMembers(append(p.Participants, c.ID))
		switch kind {
		case "self":
			targetID = selfChannelIDFor(c.ID)
			members = []string{c.ID}
			if name == "" {
				name = "Saved messages"
			}
		case "direct":
			peers := slices.DeleteFunc(slices.Clone(members), func(id string) bool { return id == c.ID })
			if len(peers) == 0 {
				return nil, invalid
			}
			if len(peers) == 1 && !strings.HasPrefix(targetID, "GDM-") {
				peer := peers[0]
				canonicalID := directChannelIDFor(c.ID, peer)
				if existing, ok := platform.Get[WorkChannel](c, canonicalID); ok && !existing.Archived {
					return func(*pb.ChangeRecord) {}, nil
				}
				all, _, _ := platform.Find[WorkChannel](c, platform.Query{Limit: 1000})
				for _, candidate := range all {
					if !candidate.Archived && candidate.Kind == "direct" && !strings.HasPrefix(candidate.ID, "GDM-") && len(candidate.Participants) == 2 &&
						slices.Contains(candidate.Participants, c.ID) && slices.Contains(candidate.Participants, peer) {
						return func(*pb.ChangeRecord) {}, nil
					}
				}
				if name == "" {
					name = peer
				}
				members = normalizeMembers([]string{c.ID, peer})
			} else {
				if name == "" {
					name = strings.Join(peers, ", ")
				}
				members = normalizeMembers(append(peers, c.ID))
			}
		default:
			if name == "" {
				return nil, invalid
			}
		}
		if _, exists := platform.Get[WorkChannel](c, targetID); exists {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
		}
		ch := WorkChannel{
			Record:       platform.Record{ID: targetID},
			Name:         name,
			Description:  strings.TrimSpace(p.Description),
			Kind:         kind,
			OrgUnit:      strings.TrimSpace(p.OrgUnit),
			Creator:      c.ID,
			Participants: members,
		}
		if err := c.Check(ch); err != nil {
			return nil, err
		}
		ownerPref := WorkChannelMember{
			Record:  platform.Record{ID: channelMemberID(targetID, c.ID)},
			Channel: targetID,
			Member:  c.ID,
			Role:    "owner",
		}
		return func(r *pb.ChangeRecord) {
			c.Put(r, ch)
			c.Put(r, ownerPref)
			for _, m := range members {
				if m == c.ID {
					continue
				}
				prefID := channelMemberID(targetID, m)
				if _, ok := platform.Get[WorkChannelMember](c, prefID); !ok {
					c.Put(r, WorkChannelMember{
						Record:  platform.Record{ID: prefID},
						Channel: targetID,
						Member:  m,
						Role:    "member",
					})
				}
			}
		}, nil
	}

	if schema == runtimeprotocol.SchemaChannelRead || schema == runtimeprotocol.SchemaChannelPreference {
		ch, exists := platform.Get[WorkChannel](c, targetID)
		if !exists && targetID == selfChannelIDFor(c.ID) {
			ch = WorkChannel{
				Record:       platform.Record{ID: targetID},
				Name:         "Saved messages",
				Kind:         "self",
				Creator:      c.ID,
				Participants: []string{c.ID},
			}
			exists = true
		}
		if !exists || (!c.Replaying && !w.canReadChannel(ch, c.ID, now)) {
			return nil, notFound
		}
		prefID := channelMemberID(targetID, c.ID)
		pref, hasPref := platform.Get[WorkChannelMember](c, prefID)
		if !hasPref {
			role := "member"
			if ch.Creator == c.ID {
				role = "owner"
			}
			pref = WorkChannelMember{Record: platform.Record{ID: prefID}, Channel: targetID, Member: c.ID, Role: role}
		}
		if schema == runtimeprotocol.SchemaChannelRead {
			var p struct {
				Seq *int `json:"seq"`
			}
			if json.Unmarshal(s.GetPayload(), &p) != nil {
				return nil, invalid
			}
			seq := ch.LastMainSeq
			if p.Seq != nil && *p.Seq >= 0 && *p.Seq <= ch.LastMainSeq {
				seq = *p.Seq
			}
			if seq > pref.LastReadSeq {
				pref.LastReadSeq = seq
			}
			pref.UnreadOverrideSeq = 0
			return func(r *pb.ChangeRecord) {
				c.Put(r, pref)
				if w.host != nil {
					w.host.Seen(c, "channel-mention:"+targetID)
				}
			}, nil
		}
		var rawFields map[string]json.RawMessage
		var p struct {
			Muted             *bool  `json:"muted"`
			Pinned            *bool  `json:"pinned"`
			Group             string `json:"group"`
			UnreadOverrideSeq *int   `json:"unreadOverrideSeq"`
		}
		if json.Unmarshal(s.GetPayload(), &rawFields) != nil || json.Unmarshal(s.GetPayload(), &p) != nil {
			return nil, invalid
		}
		if p.Muted != nil {
			pref.Muted = *p.Muted
		}
		if p.Pinned != nil {
			pref.Pinned = *p.Pinned
		}
		if _, hasGroup := rawFields["group"]; hasGroup {
			pref.Group = strings.TrimSpace(p.Group)
		}
		if p.UnreadOverrideSeq != nil {
			pref.UnreadOverrideSeq = max(0, *p.UnreadOverrideSeq)
			if pref.UnreadOverrideSeq > 0 && pref.LastReadSeq < ch.LastMainSeq {
				pref.LastReadSeq = ch.LastMainSeq
			}
		}
		return func(r *pb.ChangeRecord) { c.Put(r, pref) }, nil
	}

	ch, exists := platform.Get[WorkChannel](c, targetID)
	if !exists || ch.Archived {
		return nil, notFound
	}
	if !c.Replaying && !w.canReadChannel(ch, c.ID, now) {
		return nil, notFound
	}
	callerPref, hasCallerPref := platform.Get[WorkChannelMember](c, channelMemberID(targetID, c.ID))
	isOwner := ch.Creator == c.ID || (hasCallerPref && callerPref.Role == "owner")
	isGroupDirect := ch.Kind == "direct" && (len(ch.Participants) > 2 || strings.HasPrefix(ch.ID, "GDM-"))

	switch schema {
	case runtimeprotocol.SchemaChannelEdit:
		if ch.Kind == "self" || (ch.Kind == "direct" && !isGroupDirect) {
			return nil, denied
		}
		if !c.Replaying && !isOwner && !w.canPostToChannel(ch, c.ID, now) {
			return nil, denied
		}
		var rawFields map[string]json.RawMessage
		var p struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			OrgUnit     string `json:"orgUnit"`
		}
		if json.Unmarshal(s.GetPayload(), &rawFields) != nil || json.Unmarshal(s.GetPayload(), &p) != nil {
			return nil, invalid
		}
		if _, ok := rawFields["name"]; ok {
			trimmed := strings.TrimSpace(p.Name)
			if trimmed == "" {
				return nil, invalid
			}
			ch.Name = trimmed
		}
		if _, ok := rawFields["description"]; ok {
			ch.Description = strings.TrimSpace(p.Description)
		}
		if _, ok := rawFields["orgUnit"]; ok {
			if ch.Kind == "direct" || (!c.Replaying && !isOwner) {
				return nil, denied
			}
			ch.OrgUnit = strings.TrimSpace(p.OrgUnit)
		}
		if err := c.Check(ch); err != nil {
			return nil, err
		}
		return func(r *pb.ChangeRecord) { c.Put(r, ch) }, nil

	case runtimeprotocol.SchemaChannelJoin:
		if ch.Kind != "public" && ch.Kind != "open" {
			return nil, denied
		}
		if !slices.Contains(ch.Participants, c.ID) {
			ch.Participants = normalizeMembers(append(ch.Participants, c.ID))
		}
		prefID := channelMemberID(targetID, c.ID)
		return func(r *pb.ChangeRecord) {
			c.Put(r, ch)
			if _, ok := platform.Get[WorkChannelMember](c, prefID); !ok {
				c.Put(r, WorkChannelMember{
					Record:      platform.Record{ID: prefID},
					Channel:     targetID,
					Member:      c.ID,
					Role:        "member",
					LastReadSeq: ch.LastMainSeq,
				})
			}
		}, nil

	case runtimeprotocol.SchemaChannelLeave:
		if ch.Kind == "open" || ch.Kind == "self" || (ch.Kind == "direct" && !isGroupDirect) {
			return nil, denied
		}
		ch.Participants = slices.DeleteFunc(slices.Clone(ch.Participants), func(m string) bool { return m == c.ID })
		return func(r *pb.ChangeRecord) { c.Put(r, ch) }, nil

	case runtimeprotocol.SchemaChannelInvite:
		if ch.Kind == "self" || (ch.Kind == "direct" && !isGroupDirect) {
			return nil, denied
		}
		if !c.Replaying && !w.canPostToChannel(ch, c.ID, now) {
			return nil, denied
		}
		var p struct {
			Members []string `json:"members"`
		}
		if json.Unmarshal(s.GetPayload(), &p) != nil {
			return nil, invalid
		}
		added := normalizeMembers(p.Members)
		if len(added) == 0 {
			return nil, invalid
		}
		ch.Participants = normalizeMembers(append(ch.Participants, added...))
		return func(r *pb.ChangeRecord) {
			c.Put(r, ch)
			for _, m := range added {
				prefID := channelMemberID(targetID, m)
				if _, ok := platform.Get[WorkChannelMember](c, prefID); !ok {
					c.Put(r, WorkChannelMember{
						Record:      platform.Record{ID: prefID},
						Channel:     targetID,
						Member:      m,
						Role:        "member",
						LastReadSeq: ch.LastMainSeq,
					})
				}
			}
		}, nil

	case runtimeprotocol.SchemaChannelRemoveMember:
		if ch.Kind == "self" || (ch.Kind == "direct" && !isGroupDirect) {
			return nil, denied
		}
		if !c.Replaying && !isOwner {
			return nil, denied
		}
		var p struct {
			Member string `json:"member"`
		}
		if json.Unmarshal(s.GetPayload(), &p) != nil || strings.TrimSpace(p.Member) == "" || p.Member == ch.Creator {
			return nil, invalid
		}
		ch.Participants = slices.DeleteFunc(slices.Clone(ch.Participants), func(m string) bool { return m == p.Member })
		return func(r *pb.ChangeRecord) { c.Put(r, ch) }, nil

	case runtimeprotocol.SchemaChannelArchive:
		if ch.Kind == "self" || ch.Kind == "direct" || (!c.Replaying && !isOwner) {
			return nil, denied
		}
		ch.Archived = true
		return func(r *pb.ChangeRecord) { c.Put(r, ch) }, nil

	case runtimeprotocol.SchemaChannelPinMessage:
		if !c.Replaying && !w.canPostToChannel(ch, c.ID, now) {
			return nil, denied
		}
		var p struct {
			MessageID string `json:"messageId"`
			Pinned    *bool  `json:"pinned"`
		}
		if json.Unmarshal(s.GetPayload(), &p) != nil || strings.TrimSpace(p.MessageID) == "" {
			return nil, invalid
		}
		msg, ok := platform.Get[WorkMessage](c, strings.TrimSpace(p.MessageID))
		if !ok || msg.Channel != targetID || !msg.RetractedAt.IsZero() {
			return nil, notFound
		}
		nextPinned := true
		if p.Pinned != nil {
			nextPinned = *p.Pinned
		} else if slices.Contains(ch.PinnedMessages, msg.ID) {
			nextPinned = false
		}
		msg.Pinned = nextPinned
		if nextPinned {
			if !slices.Contains(ch.PinnedMessages, msg.ID) {
				ch.PinnedMessages = append(ch.PinnedMessages, msg.ID)
			}
		} else {
			ch.PinnedMessages = slices.DeleteFunc(slices.Clone(ch.PinnedMessages), func(id string) bool { return id == msg.ID })
		}
		return func(r *pb.ChangeRecord) {
			c.Put(r, msg)
			c.Put(r, ch)
		}, nil
	}

	return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_UNKNOWN_SCHEMA}
}

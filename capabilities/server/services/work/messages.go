package work

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
)

var mentionPattern = regexp.MustCompile(`(?:^|\s)@([A-Za-z0-9_.:-]+)`)

func previewText(body string) string {
	line := strings.TrimSpace(strings.Split(strings.TrimSpace(body), "\n")[0])
	runes := []rune(line)
	if len(runes) > 120 {
		return string(runes[:120]) + "…"
	}
	return line
}

func extractMentions(body string, explicit []string) []string {
	var out []string
	add := func(id string) {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" && !slices.Contains(out, trimmed) {
			out = append(out, trimmed)
		}
	}
	for _, m := range mentionPattern.FindAllStringSubmatch(body, -1) {
		if len(m) > 1 {
			add(m[1])
		}
	}
	for _, id := range explicit {
		add(id)
	}
	slices.Sort(out)
	return out
}

func normalizeRefs(refs []string) []string {
	var out []string
	for _, raw := range refs {
		trimmed := strings.TrimSpace(raw)
		typ, id, ok := strings.Cut(trimmed, "/")
		if !ok || strings.TrimSpace(typ) == "" || strings.TrimSpace(id) == "" {
			continue
		}
		clean := strings.TrimSpace(typ) + "/" + strings.TrimSpace(id)
		if !slices.Contains(out, clean) {
			out = append(out, clean)
		}
	}
	return out
}

func (w *Work) resolveWritableChannel(c platform.Caller, channelID string, now time.Time) (WorkChannel, bool) {
	ch, exists := platform.Get[WorkChannel](c, channelID)
	if !exists && channelID == selfChannelIDFor(c.ID) {
		ch = WorkChannel{
			Record:       platform.Record{ID: channelID},
			Name:         "Saved messages",
			Kind:         "self",
			Creator:      c.ID,
			Participants: []string{c.ID},
		}
		exists = true
	}
	if !exists || ch.Archived {
		return WorkChannel{}, false
	}
	if !c.Replaying && !c.Automation && !w.canPostToChannel(ch, c.ID, now) {
		return WorkChannel{}, false
	}
	if ch.Kind == "open" && !c.Automation && !strings.HasPrefix(c.ID, "app:") && !slices.Contains(ch.Participants, c.ID) {
		ch.Participants = normalizeMembers(append(ch.Participants, c.ID))
	}
	return ch, true
}

func (w *Work) postInlineQuestionMessage(c platform.Caller, r *pb.ChangeRecord, q AgentQuestion, body string, now time.Time) string {
	channelID := strings.TrimSpace(q.Channel)
	if channelID == "" {
		return ""
	}
	ch, exists := platform.Get[WorkChannel](c, channelID)
	if !exists || ch.Archived {
		return ""
	}
	msgID := "msg-q-" + q.ID
	if _, already := platform.Get[WorkMessage](c, msgID); already {
		return msgID
	}
	threadRootID := strings.TrimSpace(q.ThreadRoot)
	var rootToUpdate *WorkMessage
	if threadRootID != "" {
		if rootMsg, ok := platform.Get[WorkMessage](c, threadRootID); ok && rootMsg.Channel == channelID && rootMsg.ThreadRoot == "" {
			rootMsg.ReplyCount++
			rootMsg.LastReplyAt = now.UTC()
			sender := "app:" + cmp.Or(q.App, runtimeprotocol.AgentApp)
			if !slices.Contains(rootMsg.Repliers, sender) && len(rootMsg.Repliers) < 8 {
				rootMsg.Repliers = append(rootMsg.Repliers, sender)
			}
			rootToUpdate = &rootMsg
		} else {
			threadRootID = ""
		}
	}
	seq := ch.LastMainSeq + 1
	ch.LastMainSeq = seq
	if threadRootID == "" {
		ch.LastMessageAt = now.UTC()
		ch.LastPreview = previewText(cmp.Or(q.Title, body))
	}
	var refs []string
	if q.Target != "" && strings.Contains(q.Target, "/") {
		refs = normalizeRefs([]string{q.Target})
	}
	msg := WorkMessage{
		Record:        platform.Record{ID: msgID},
		Channel:       channelID,
		Seq:           seq,
		By:            "app:" + cmp.Or(q.App, runtimeprotocol.AgentApp),
		At:            now.UTC(),
		Kind:          "question",
		Body:          strings.TrimSpace(cmp.Or(q.Title, body)),
		ThreadRoot:    threadRootID,
		Refs:          refs,
		QuestionID:    q.ID,
		Caller:        q.Caller,
		ClientBatchID: "question:" + q.ID,
	}
	c.Put(r, ch)
	if rootToUpdate != nil {
		c.Put(r, *rootToUpdate)
	}
	c.Put(r, msg)
	return msgID
}

func (w *Work) advanceSenderRead(c platform.Caller, r *pb.ChangeRecord, channelID, creator string, seq int) {
	if c.ID == "" || strings.HasPrefix(c.ID, "app:") {
		return
	}
	prefID := channelMemberID(channelID, c.ID)
	pref, ok := platform.Get[WorkChannelMember](c, prefID)
	if !ok {
		role := "member"
		if creator == c.ID {
			role = "owner"
		}
		pref = WorkChannelMember{Record: platform.Record{ID: prefID}, Channel: channelID, Member: c.ID, Role: role}
	}
	if seq > pref.LastReadSeq {
		pref.LastReadSeq = seq
	}
	pref.UnreadOverrideSeq = 0
	c.Put(r, pref)
}

func messageEntities() []platform.RecordType {
	return []platform.RecordType{
		{
			Type:    MessageType,
			Title:   "Message",
			Display: "body",
			Model:   WorkMessage{},
			Scope: platform.Scope{
				Through: func(record any) string { return ChannelType + "/" + record.(WorkMessage).Channel },
			},
		},
		{
			Type:    ScheduledMessageType,
			Title:   "Scheduled message",
			Display: "body",
			Model:   WorkScheduledMessage{},
			Scope: platform.Scope{
				Default:      platform.ScopeOwn,
				Owner:        "by",
				Participants: func(record any) []string { return []string{record.(WorkScheduledMessage).By} },
			},
		},
	}
}

func messageActions() []platform.Action {
	any := []string{platform.AnyMember}
	return []platform.Action{
		{
			Schema:      runtimeprotocol.SchemaMessagePost,
			Target:      MessageType,
			New:         true,
			Capability:  "messages",
			Title:       "Post message",
			Description: "Post a message, reply, business object citation, or attachment into a channel.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "channel", Type: "string", Required: true, Description: "Target channel ID"},
				{Name: "body", Type: "longtext", Description: "Markdown message body"},
				{Name: "kind", Type: "string", Choices: []string{"text", "poll", "system", "question"}, Description: "Message kind"},
				{Name: "replyTo", Type: "string", Description: "Quoted message ID"},
				{Name: "threadRoot", Type: "string", Description: "Thread root message ID"},
				{Name: "threadTopic", Type: "string", Description: "Optional discussion topic for the thread"},
				{Name: "refs", Type: "string[]", Description: "Referenced <type>/<id> business objects"},
				{Name: "mentions", Type: "member[]", Description: "Explicitly mentioned members"},
				{Name: "attachments", Type: "json", Description: "Uploaded file descriptors"},
				{Name: "questionId", Type: "string", Description: "Optional work.question ID"},
				{Name: "clientBatchId", Type: "string", Description: "Client idempotency token"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaMessageEdit,
			Target:      MessageType,
			Capability:  "messages",
			Title:       "Edit message",
			Description: "Edit a message you posted.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "body", Type: "longtext", Required: true, Description: "Updated Markdown body"},
				{Name: "refs", Type: "string[]", Description: "Updated <type>/<id> business object references"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaMessageRetract,
			Target:      MessageType,
			Capability:  "messages",
			Title:       "Retract message",
			Description: "Retract a message while preserving its audit trail.",
			Roles:       any,
			Payload:     []platform.Field{},
		},
		{
			Schema:      runtimeprotocol.SchemaMessageReact,
			Target:      MessageType,
			Capability:  "messages",
			Title:       "React to message",
			Description: "Toggle an emoji reaction on a message.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "emoji", Type: "string", Required: true, Description: "Reaction emoji"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaMessageTopic,
			Target:      MessageType,
			Capability:  "messages",
			Title:       "Set thread title",
			Description: "Set or update the discussion title on a thread root message.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "topic", Type: "string", Description: "Thread title"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaMessageForward,
			Target:      MessageType,
			New:         true,
			Capability:  "messages",
			Title:       "Forward message",
			Description: "Forward a readable message to another writable channel.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "sourceMessageId", Type: "string", Required: true, Description: "Message ID to forward"},
				{Name: "channel", Type: "string", Required: true, Description: "Destination channel ID"},
				{Name: "comment", Type: "longtext", Description: "Optional note"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaScheduledMessageCreate,
			Target:      ScheduledMessageType,
			New:         true,
			Capability:  "messages",
			Title:       "Schedule message",
			Description: "Schedule a message for future delivery in a channel.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "channel", Type: "string", Required: true, Description: "Target channel ID"},
				{Name: "body", Type: "longtext", Description: "Message body"},
				{Name: "refs", Type: "string[]", Description: "Referenced <type>/<id> business objects"},
				{Name: "attachments", Type: "json", Description: "Uploaded file descriptors"},
				{Name: "sendAt", Type: "datetime", Required: true, Description: "RFC 3339 delivery timestamp"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaScheduledMessageCancel,
			Target:      ScheduledMessageType,
			Capability:  "messages",
			Title:       "Cancel scheduled message",
			Description: "Cancel a pending scheduled message before delivery.",
			Roles:       any,
			Payload:     []platform.Field{},
		},
		{
			Schema:      runtimeprotocol.SchemaScheduledMessageDeliver,
			Target:      ScheduledMessageType,
			Capability:  "messages",
			Title:       "Record scheduled message delivery",
			Description: "Mark a scheduled message delivered after its message post is accepted.",
			Automation:  true,
			Payload:     []platform.Field{{Name: "messageId", Type: "string", Required: true}},
		},
	}
}

func (w *Work) submitMessage(c platform.Caller, s *pb.Submission, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	denied := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	notFound := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}

	schema := s.GetSchema().GetName()
	targetID := strings.TrimSpace(s.GetTarget().GetId())
	if targetID == "" {
		return nil, invalid
	}

	if schema == runtimeprotocol.SchemaScheduledMessageCreate || schema == runtimeprotocol.SchemaScheduledMessageCancel || schema == runtimeprotocol.SchemaScheduledMessageDeliver {
		return w.submitScheduledMessage(c, s, now)
	}
	if schema == runtimeprotocol.SchemaMessageIngestExternal {
		return w.submitIngestExternalMessage(c, s, now)
	}

	if schema == runtimeprotocol.SchemaMessagePost {
		if _, exists := platform.Get[WorkMessage](c, targetID); exists {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
		}
		var p struct {
			Channel       string                              `json:"channel"`
			Body          string                              `json:"body"`
			Kind          string                              `json:"kind"`
			ReplyTo       string                              `json:"replyTo"`
			ThreadRoot    string                              `json:"threadRoot"`
			ThreadTopic   string                              `json:"threadTopic"`
			Refs          []string                            `json:"refs"`
			Mentions      []string                            `json:"mentions"`
			Attachments   []runtimeprotocol.MessageAttachment `json:"attachments"`
			QuestionID    string                              `json:"questionId"`
			ClientBatchID string                              `json:"clientBatchId"`
		}
		if json.Unmarshal(s.GetPayload(), &p) != nil {
			return nil, invalid
		}
		channelID := strings.TrimSpace(p.Channel)
		if channelID == "" {
			return nil, invalid
		}
		ch, ok := w.resolveWritableChannel(c, channelID, now)
		if !ok {
			if existing, exists := platform.Get[WorkChannel](c, channelID); !exists || existing.Archived || !w.canReadChannel(existing, c.ID, now) {
				return nil, notFound
			}
			return nil, denied
		}

		aiCaller := runtimeprotocol.ReadAICaller(c.Member)
		senderID := c.ID
		if aiCaller != nil && aiCaller.Kind == "assistant" && aiCaller.Tool == runtimeprotocol.SchemaMessagePost {
			senderID = "assistant"
		}
		batchID := strings.TrimSpace(p.ClientBatchID)
		if batchID != "" {
			domain := platform.Raw([]any{[]any{"channel", "=", channelID}})
			recent, _, _ := platform.Find[WorkMessage](c, platform.Query{Domain: domain, Limit: 200})
			for _, candidate := range recent {
				if candidate.By == senderID && candidate.ClientBatchID == batchID {
					return func(*pb.ChangeRecord) {}, nil
				}
			}
		}

		body := strings.TrimSpace(p.Body)
		refs := normalizeRefs(p.Refs)
		kind := strings.TrimSpace(p.Kind)
		if kind == "" {
			if strings.TrimSpace(p.QuestionID) != "" {
				kind = "question"
			} else {
				kind = "text"
			}
		}
		if !slices.Contains([]string{"text", "poll", "system", "question"}, kind) {
			return nil, invalid
		}
		if kind == "system" && !c.Automation && !c.Replaying {
			return nil, denied
		}
		if body == "" && len(refs) == 0 && len(p.Attachments) == 0 && strings.TrimSpace(p.QuestionID) == "" {
			return nil, invalid
		}

		var rootToUpdate *WorkMessage
		threadRootID := strings.TrimSpace(p.ThreadRoot)
		topic := previewText(p.ThreadTopic)
		if threadRootID != "" {
			rootMsg, rootExists := platform.Get[WorkMessage](c, threadRootID)
			if !rootExists || rootMsg.Channel != channelID || rootMsg.ThreadRoot != "" {
				return nil, invalid
			}
			rootMsg.ReplyCount++
			rootMsg.LastReplyAt = now.UTC()
			if topic != "" && rootMsg.ThreadTopic == "" && rootMsg.RetractedAt.IsZero() {
				rootMsg.ThreadTopic = topic
			}
			if !slices.Contains(rootMsg.Repliers, senderID) && len(rootMsg.Repliers) < 8 {
				rootMsg.Repliers = append(rootMsg.Repliers, senderID)
			}
			rootToUpdate = &rootMsg
		}

		replyToID := strings.TrimSpace(p.ReplyTo)
		if replyToID != "" {
			replied, replyExists := platform.Get[WorkMessage](c, replyToID)
			if !replyExists || replied.Channel != channelID {
				return nil, invalid
			}
		}

		seq := ch.LastMainSeq + 1
		ch.LastMainSeq = seq
		if threadRootID == "" {
			ch.LastMessageAt = now.UTC()
			ch.LastPreview = previewText(body)
		}

		mentions := extractMentions(body, p.Mentions)
		rootTopic := ""
		if threadRootID == "" {
			rootTopic = topic
		}
		msg := WorkMessage{
			Record:        platform.Record{ID: targetID},
			Channel:       channelID,
			Seq:           seq,
			By:            senderID,
			At:            now.UTC(),
			Kind:          kind,
			Body:          body,
			ReplyTo:       replyToID,
			ThreadRoot:    threadRootID,
			ThreadTopic:   rootTopic,
			Refs:          refs,
			Mentions:      mentions,
			Attachments:   p.Attachments,
			QuestionID:    strings.TrimSpace(p.QuestionID),
			Caller:        aiCaller,
			ClientBatchID: batchID,
		}

		return func(r *pb.ChangeRecord) {
			c.Put(r, ch)
			if rootToUpdate != nil {
				c.Put(r, *rootToUpdate)
			}
			c.Put(r, msg)
			if senderID == c.ID {
				w.advanceSenderRead(c, r, channelID, ch.Creator, seq)
			}
			var recipients []platform.Recipient
			for _, mentioned := range mentions {
				if mentioned == senderID || mentioned == "assistant" || strings.HasPrefix(mentioned, "agent:") {
					continue
				}
				if w.canReadChannel(ch, mentioned, now) {
					if pref, hasPref := platform.Get[WorkChannelMember](c, channelMemberID(channelID, mentioned)); hasPref && pref.Muted {
						continue
					}
					recipients = append(recipients, platform.Recipient{Member: mentioned})
				}
			}
			if len(recipients) > 0 {
				c.Notify(platform.Notification{
					Category: runtimeprotocol.NotificationMention,
					Title:    fmt.Sprintf("#%s: %s", ch.Name, c.ID),
					Body:     previewText(body),
					Ref:      MessageType + "/" + msg.ID,
					Key:      "channel-mention:" + channelID,
				}, now, recipients...)
			}
			w.dispatchMessageContracts(c, r, ch, msg, recipients, now)
		}, nil
	}

	if schema == runtimeprotocol.SchemaMessageForward {
		if _, exists := platform.Get[WorkMessage](c, targetID); exists {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
		}
		var p struct {
			SourceMessageID string `json:"sourceMessageId"`
			Channel         string `json:"channel"`
			Comment         string `json:"comment"`
		}
		if json.Unmarshal(s.GetPayload(), &p) != nil || strings.TrimSpace(p.SourceMessageID) == "" || strings.TrimSpace(p.Channel) == "" {
			return nil, invalid
		}
		srcMsg, srcExists := platform.Get[WorkMessage](c, strings.TrimSpace(p.SourceMessageID))
		if !srcExists || !srcMsg.RetractedAt.IsZero() {
			return nil, notFound
		}
		srcCh, srcChExists := platform.Get[WorkChannel](c, srcMsg.Channel)
		if !srcChExists || (!c.Replaying && !w.canReadChannel(srcCh, c.ID, now)) {
			return nil, notFound
		}
		dstChannelID := strings.TrimSpace(p.Channel)
		dstCh, ok := w.resolveWritableChannel(c, dstChannelID, now)
		if !ok {
			return nil, denied
		}
		combinedBody := strings.TrimSpace(srcMsg.Body)
		if note := strings.TrimSpace(p.Comment); note != "" {
			if combinedBody != "" {
				combinedBody = note + "\n\n> " + strings.ReplaceAll(combinedBody, "\n", "\n> ")
			} else {
				combinedBody = note
			}
		}
		seq := dstCh.LastMainSeq + 1
		dstCh.LastMainSeq = seq
		dstCh.LastMessageAt = now.UTC()
		dstCh.LastPreview = previewText(combinedBody)
		forwarded := WorkMessage{
			Record:      platform.Record{ID: targetID},
			Channel:     dstChannelID,
			Seq:         seq,
			By:          c.ID,
			At:          now.UTC(),
			Kind:        "text",
			Body:        combinedBody,
			Refs:        slices.Clone(srcMsg.Refs),
			Mentions:    extractMentions(p.Comment, nil),
			Attachments: slices.Clone(srcMsg.Attachments),
			Caller:      runtimeprotocol.ReadAICaller(c.Member),
		}
		return func(r *pb.ChangeRecord) {
			c.Put(r, dstCh)
			c.Put(r, forwarded)
			w.advanceSenderRead(c, r, dstChannelID, dstCh.Creator, seq)
		}, nil
	}

	msg, exists := platform.Get[WorkMessage](c, targetID)
	if !exists || msg.Archived {
		return nil, notFound
	}
	ch, chExists := platform.Get[WorkChannel](c, msg.Channel)
	if !chExists || ch.Archived || (!c.Replaying && !w.canReadChannel(ch, c.ID, now)) {
		return nil, notFound
	}

	switch schema {
	case runtimeprotocol.SchemaMessageEdit:
		if !c.Replaying && msg.By != c.ID {
			return nil, denied
		}
		if !msg.RetractedAt.IsZero() {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
		}
		var rawFields map[string]json.RawMessage
		var p struct {
			Body string   `json:"body"`
			Refs []string `json:"refs"`
		}
		if json.Unmarshal(s.GetPayload(), &rawFields) != nil || json.Unmarshal(s.GetPayload(), &p) != nil {
			return nil, invalid
		}
		trimmed := strings.TrimSpace(p.Body)
		if trimmed == "" && len(msg.Attachments) == 0 && len(msg.Refs) == 0 && len(p.Refs) == 0 {
			return nil, invalid
		}
		msg.Body = trimmed
		if _, hasRefs := rawFields["refs"]; hasRefs {
			msg.Refs = normalizeRefs(p.Refs)
		}
		msg.Mentions = extractMentions(trimmed, nil)
		msg.EditedAt = now.UTC()
		return func(r *pb.ChangeRecord) { c.Put(r, msg) }, nil

	case runtimeprotocol.SchemaMessageRetract:
		callerPref, hasPref := platform.Get[WorkChannelMember](c, channelMemberID(ch.ID, c.ID))
		isOwner := ch.Creator == c.ID || (hasPref && callerPref.Role == "owner")
		if !c.Replaying && msg.By != c.ID && !isOwner {
			return nil, denied
		}
		if !msg.RetractedAt.IsZero() {
			return func(*pb.ChangeRecord) {}, nil
		}
		msg.Body = ""
		msg.ThreadTopic = ""
		msg.Refs = nil
		msg.Attachments = nil
		msg.Pinned = false
		msg.RetractedAt = now.UTC()
		ch.PinnedMessages = slices.DeleteFunc(slices.Clone(ch.PinnedMessages), func(id string) bool { return id == msg.ID })
		return func(r *pb.ChangeRecord) {
			c.Put(r, msg)
			c.Put(r, ch)
		}, nil

	case runtimeprotocol.SchemaMessageReact:
		if !c.Replaying && !w.canPostToChannel(ch, c.ID, now) {
			return nil, denied
		}
		if !msg.RetractedAt.IsZero() {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
		}
		var p struct {
			Emoji string `json:"emoji"`
		}
		if json.Unmarshal(s.GetPayload(), &p) != nil || strings.TrimSpace(p.Emoji) == "" {
			return nil, invalid
		}
		emoji := strings.TrimSpace(p.Emoji)
		if msg.Reactions == nil {
			msg.Reactions = map[string][]string{}
		}
		current := msg.Reactions[emoji]
		if slices.Contains(current, c.ID) {
			next := slices.DeleteFunc(slices.Clone(current), func(id string) bool { return id == c.ID })
			if len(next) == 0 {
				delete(msg.Reactions, emoji)
			} else {
				msg.Reactions[emoji] = next
			}
		} else {
			msg.Reactions[emoji] = normalizeMembers(append(current, c.ID))
		}
		return func(r *pb.ChangeRecord) { c.Put(r, msg) }, nil

	case runtimeprotocol.SchemaMessageTopic:
		if !c.Replaying && !w.canPostToChannel(ch, c.ID, now) {
			return nil, denied
		}
		if !msg.RetractedAt.IsZero() || msg.ThreadRoot != "" {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
		}
		var p struct {
			Topic string `json:"topic"`
		}
		if json.Unmarshal(s.GetPayload(), &p) != nil {
			return nil, invalid
		}
		msg.ThreadTopic = previewText(p.Topic)
		return func(r *pb.ChangeRecord) { c.Put(r, msg) }, nil
	}

	return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_UNKNOWN_SCHEMA}
}

func (w *Work) submitScheduledMessage(c platform.Caller, s *pb.Submission, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	denied := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	notFound := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}

	targetID := strings.TrimSpace(s.GetTarget().GetId())
	if s.GetSchema().GetName() == runtimeprotocol.SchemaScheduledMessageDeliver {
		if !c.Automation && !c.Replaying {
			return nil, denied
		}
		var dp struct {
			MessageID string `json:"messageId"`
		}
		if json.Unmarshal(s.GetPayload(), &dp) != nil || strings.TrimSpace(dp.MessageID) == "" {
			return nil, invalid
		}
		sched, exists := platform.Get[WorkScheduledMessage](c, targetID)
		if !exists || sched.Archived {
			return nil, notFound
		}
		if sched.State == "sent" {
			return func(*pb.ChangeRecord) {}, nil
		}
		if sched.State != "pending" {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
		}
		sched.State = "sent"
		sched.MessageID = strings.TrimSpace(dp.MessageID)
		return func(r *pb.ChangeRecord) { c.Put(r, sched) }, nil
	}

	if s.GetSchema().GetName() == runtimeprotocol.SchemaScheduledMessageCancel {
		sched, exists := platform.Get[WorkScheduledMessage](c, targetID)
		if !exists || sched.Archived || (!c.Replaying && sched.By != c.ID) {
			return nil, notFound
		}
		if sched.State != "pending" {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
		}
		sched.State = "canceled"
		return func(r *pb.ChangeRecord) { c.Put(r, sched) }, nil
	}

	if _, exists := platform.Get[WorkScheduledMessage](c, targetID); exists {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
	}
	var p struct {
		Channel     string                              `json:"channel"`
		Body        string                              `json:"body"`
		Refs        []string                            `json:"refs"`
		Attachments []runtimeprotocol.MessageAttachment `json:"attachments"`
		SendAt      string                              `json:"sendAt"`
	}
	if json.Unmarshal(s.GetPayload(), &p) != nil {
		return nil, invalid
	}
	channelID := strings.TrimSpace(p.Channel)
	body := strings.TrimSpace(p.Body)
	refs := normalizeRefs(p.Refs)
	sendAt, err := time.Parse(time.RFC3339, strings.TrimSpace(p.SendAt))
	if err != nil || channelID == "" || (body == "" && len(refs) == 0 && len(p.Attachments) == 0) {
		return nil, invalid
	}
	if !c.Replaying && !sendAt.After(now) {
		return nil, invalid
	}
	if _, ok := w.resolveWritableChannel(c, channelID, now); !ok {
		if existing, exists := platform.Get[WorkChannel](c, channelID); !exists || existing.Archived || !w.canReadChannel(existing, c.ID, now) {
			return nil, notFound
		}
		return nil, denied
	}
	sched := WorkScheduledMessage{
		Record:      platform.Record{ID: targetID},
		Channel:     channelID,
		By:          c.ID,
		Body:        body,
		Refs:        refs,
		Attachments: p.Attachments,
		SendAt:      sendAt.UTC(),
		State:       "pending",
	}
	return func(r *pb.ChangeRecord) { c.Put(r, sched) }, nil
}

func (w *Work) deliverScheduledMessages(c platform.Caller, now time.Time) {
	pendingDomain := platform.Raw([]any{[]any{"state", "=", "pending"}})
	items, _, _ := platform.Find[WorkScheduledMessage](c, platform.Query{Domain: pendingDomain, Limit: 200})
	for _, item := range items {
		if item.SendAt.IsZero() || item.SendAt.After(now) {
			continue
		}
		msgID := "MSG-SCHED-" + item.ID
		payload, _ := json.Marshal(map[string]any{
			"channel":       item.Channel,
			"body":          item.Body,
			"refs":          item.Refs,
			"attachments":   item.Attachments,
			"clientBatchId": "sched:" + item.ID,
		})
		sender := c
		if w.host != nil {
			if m, ok := w.host.Member(item.By); ok {
				sender = w.host.Caller(c, m, ID)
			}
		}
		sub := &pb.Submission{
			TenantId:       c.Tenant,
			PrincipalId:    sender.ID,
			Authority:      ID,
			IdempotencyKey: "scheduled-delivery:" + item.ID,
			Target:         &pb.EntityRef{Type: MessageType, Id: msgID},
			Schema:         &pb.SchemaRef{Name: runtimeprotocol.SchemaMessagePost, Version: 1},
			Payload:        payload,
		}
		if _, err := platform.Decide(sender, w, sub, now); err == nil {
			_, _ = platform.Decide(c, w, &pb.Submission{
				TenantId:       c.Tenant,
				PrincipalId:    c.ID,
				Authority:      ID,
				IdempotencyKey: "scheduled-mark:" + item.ID,
				Target:         &pb.EntityRef{Type: ScheduledMessageType, Id: item.ID},
				Schema:         &pb.SchemaRef{Name: runtimeprotocol.SchemaScheduledMessageDeliver, Version: 1},
				Payload:        platform.Raw(map[string]any{"messageId": msgID}),
			}, now)
		}
	}
}

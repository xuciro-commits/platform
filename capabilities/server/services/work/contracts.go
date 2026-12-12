package work

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
)

func (w *Work) ProtocolContracts() []runtimeprotocol.ProtocolContract {
	return []runtimeprotocol.ProtocolContract{
		runtimeprotocol.PushDeliveryContract(),
		runtimeprotocol.MessagingBridgeContract(),
	}
}

func messageBridgeConsumptions() []platform.Consumption {
	return []platform.Consumption{
		{Protocol: runtimeprotocol.PushDeliveryProtocol, Optional: true},
		{Protocol: runtimeprotocol.MessagingBridgeProtocol, Optional: true},
		{Protocol: runtimeprotocol.DocumentRenderProtocol, Optional: true},
	}
}

func messageIngestExternalAction() platform.Action {
	return platform.Action{
		Schema:      runtimeprotocol.SchemaMessageIngestExternal,
		Target:      MessageType,
		New:         true,
		Capability:  "messages",
		Title:       "Ingest bridged external message",
		Description: "Accept an inbound message from a bound external messaging bridge with strict channel access and event-ID idempotency.",
		Roles:       []string{platform.AnyMember},
		Payload: []platform.Field{
			{Name: "externalSystem", Type: "string", Required: true, Description: "External bridge identifier"},
			{Name: "externalEventId", Type: "string", Required: true, Description: "Idempotent external event ID"},
			{Name: "channel", Type: "string", Required: true, Description: "Target workspace channel ID"},
			{Name: "senderId", Type: "string", Description: "Optional external visitor or sender handle"},
			{Name: "senderName", Type: "string", Description: "Optional external visitor display name"},
			{Name: "body", Type: "longtext", Description: "Message body"},
			{Name: "refs", Type: "string[]", Description: "Referenced <type>/<id> business objects"},
			{Name: "attachments", Type: "json", Description: "Attached file descriptors"},
		},
	}
}

func (w *Work) dispatchMessageContracts(c platform.Caller, r *pb.ChangeRecord, ch WorkChannel, msg WorkMessage, recipients []platform.Recipient, now time.Time) {
	if ch.Kind == "self" || !msg.RetractedAt.IsZero() {
		return
	}
	if provider, err := c.BoundProvider(runtimeprotocol.PushDeliveryProtocol); err == nil && provider != "" {
		pushTargets := []string{}
		for _, rec := range recipients {
			if rec.Member != "" && !slices.Contains(pushTargets, rec.Member) {
				pushTargets = append(pushTargets, rec.Member)
			}
		}
		if ch.Kind == "direct" {
			for _, p := range ch.Participants {
				if p == "" || p == msg.By || slices.Contains(pushTargets, p) {
					continue
				}
				if pref, hasPref := platform.Get[WorkChannelMember](c, channelMemberID(ch.ID, p)); hasPref && pref.Muted {
					continue
				}
				pushTargets = append(pushTargets, p)
			}
		}
		title := "#" + ch.Name
		if ch.Kind == "direct" {
			title = msg.By
		}
		for _, memberID := range pushTargets {
			if memberID == "" || memberID == msg.By || strings.HasPrefix(memberID, "app:") {
				continue
			}
			if w.host != nil && w.host.Reach(memberID).InQuietHours(now) {
				continue
			}
			c.Request(r, platform.Request{
				Optional: true,
				Key:      "push:" + msg.ID + ":" + memberID,
				Protocol: runtimeprotocol.PushDeliveryProtocol,
				Action:   "send",
				Target:   msg.ID + ":" + memberID,
				Payload: map[string]any{
					"member":     memberID,
					"channel":    ch.ID,
					"message_id": msg.ID,
					"title":      title,
					"body":       previewText(msg.Body),
					"deep_link":  "/messages/channels?channel=" + ch.ID + "&focus=" + msg.ID,
				},
			})
		}
	}
	if provider, err := c.BoundProvider(runtimeprotocol.MessagingBridgeProtocol); err == nil && provider != "" && !strings.HasPrefix(msg.ClientBatchID, "ext:") {
		c.Request(r, platform.Request{
			Optional: true,
			Key:      "bridge:" + msg.ID,
			Protocol: runtimeprotocol.MessagingBridgeProtocol,
			Action:   "deliver",
			Target:   msg.ID,
			Payload: map[string]any{
				"channel":    ch.ID,
				"message_id": msg.ID,
				"by":         msg.By,
				"body":       msg.Body,
				"refs":       msg.Refs,
			},
		})
	}
}

func (w *Work) submitIngestExternalMessage(c platform.Caller, s *pb.Submission, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	denied := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	notFound := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}

	targetID := strings.TrimSpace(s.GetTarget().GetId())
	if targetID == "" {
		return nil, invalid
	}
	var p struct {
		ExternalSystem  string                              `json:"externalSystem"`
		ExternalEventID string                              `json:"externalEventId"`
		Channel         string                              `json:"channel"`
		SenderID        string                              `json:"senderId"`
		SenderName      string                              `json:"senderName"`
		Body            string                              `json:"body"`
		Refs            []string                            `json:"refs"`
		Attachments     []runtimeprotocol.MessageAttachment `json:"attachments"`
	}
	if json.Unmarshal(s.GetPayload(), &p) != nil {
		return nil, invalid
	}
	sysName := strings.TrimSpace(p.ExternalSystem)
	evtID := strings.TrimSpace(p.ExternalEventID)
	channelID := strings.TrimSpace(p.Channel)
	if sysName == "" || evtID == "" || channelID == "" {
		return nil, invalid
	}
	ch, ok := w.resolveWritableChannel(c, channelID, now)
	if !ok {
		if existing, exists := platform.Get[WorkChannel](c, channelID); !exists || existing.Archived || !w.canReadChannel(existing, c.ID, now) {
			return nil, notFound
		}
		return nil, denied
	}
	batchKey := "ext:" + sysName + ":" + evtID
	domain := platform.Raw([]any{[]any{"channel", "=", channelID}})
	recent, _, _ := platform.Find[WorkMessage](c, platform.Query{Domain: domain, Limit: 500})
	for _, candidate := range recent {
		if candidate.ClientBatchID == batchKey {
			return func(*pb.ChangeRecord) {}, nil
		}
	}
	if _, exists := platform.Get[WorkMessage](c, targetID); exists {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
	}
	body := strings.TrimSpace(p.Body)
	refs := normalizeRefs(p.Refs)
	if body == "" && len(refs) == 0 && len(p.Attachments) == 0 {
		return nil, invalid
	}
	author := c.ID
	if sid := strings.TrimSpace(p.SenderID); strings.HasPrefix(sid, "visitor:") && len(sid) > len("visitor:") {
		author = sid
	} else if sname := strings.TrimSpace(p.SenderName); sname != "" {
		author = "visitor:" + sname
	}
	seq := ch.LastMainSeq + 1
	ch.LastMainSeq = seq
	ch.LastMessageAt = now.UTC()
	ch.LastPreview = previewText(body)
	mentions := extractMentions(body, nil)
	msg := WorkMessage{
		Record:        platform.Record{ID: targetID},
		Channel:       channelID,
		Seq:           seq,
		By:            author,
		At:            now.UTC(),
		Kind:          "text",
		Body:          body,
		Refs:          refs,
		Mentions:      slices.Clone(mentions),
		Attachments:   p.Attachments,
		ClientBatchID: batchKey,
	}
	return func(r *pb.ChangeRecord) {
		c.Put(r, ch)
		c.Put(r, msg)
	}, nil
}

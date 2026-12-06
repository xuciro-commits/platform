package work

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
)

func pollEntities() []platform.RecordType {
	return []platform.RecordType{
		{
			Type:    PollType,
			Title:   "Poll",
			Display: "question",
			Model:   WorkPoll{},
			Scope: platform.Scope{
				Through: func(record any) string { return ChannelType + "/" + record.(WorkPoll).Channel },
			},
		},
	}
}

func pollActions() []platform.Action {
	any := []string{platform.AnyMember}
	return []platform.Action{
		{
			Schema:      runtimeprotocol.SchemaPollCreate,
			Target:      PollType,
			New:         true,
			Capability:  "messages",
			Title:       "Create poll",
			Description: "Start a structured poll inside a channel.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "channel", Type: "string", Required: true, Description: "Target channel ID"},
				{Name: "question", Type: "string", Required: true, Description: "Poll question"},
				{Name: "options", Type: "string[]", Required: true, Description: "2 to 10 poll option labels"},
				{Name: "maxChoices", Type: "integer", Description: "Maximum choices per voter"},
				{Name: "anonymous", Type: "boolean", Description: "Hide individual voter identities"},
				{Name: "closesAt", Type: "datetime", Description: "Optional automatic close timestamp"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaPollVote,
			Target:      PollType,
			Capability:  "messages",
			Title:       "Vote in poll",
			Description: "Cast or update your vote in an active poll.",
			Roles:       any,
			Payload: []platform.Field{
				{Name: "choices", Type: "string[]", Required: true, Description: "Selected option IDs"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaPollClose,
			Target:      PollType,
			Capability:  "messages",
			Title:       "Close poll",
			Description: "Close a poll you created or own.",
			Roles:       any,
			Payload:     []platform.Field{},
		},
	}
}

func (w *Work) submitPoll(c platform.Caller, s *pb.Submission, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	denied := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	notFound := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}

	schema := s.GetSchema().GetName()
	pollID := strings.TrimSpace(s.GetTarget().GetId())
	if pollID == "" {
		return nil, invalid
	}

	if schema == runtimeprotocol.SchemaPollCreate {
		if _, exists := platform.Get[WorkPoll](c, pollID); exists {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
		}
		var p struct {
			Channel    string   `json:"channel"`
			Question   string   `json:"question"`
			Options    []string `json:"options"`
			MaxChoices int      `json:"maxChoices"`
			Anonymous  bool     `json:"anonymous"`
			ClosesAt   string   `json:"closesAt"`
		}
		if json.Unmarshal(s.GetPayload(), &p) != nil {
			return nil, invalid
		}
		channelID := strings.TrimSpace(p.Channel)
		question := strings.TrimSpace(p.Question)
		if channelID == "" || question == "" {
			return nil, invalid
		}
		ch, ok := w.resolveWritableChannel(c, channelID, now)
		if !ok {
			if existing, exists := platform.Get[WorkChannel](c, channelID); !exists || existing.Archived || !w.canReadChannel(existing, c.ID, now) {
				return nil, notFound
			}
			return nil, denied
		}
		var opts []runtimeprotocol.WorkPollOption
		for _, rawOpt := range p.Options {
			label := strings.TrimSpace(rawOpt)
			if label == "" {
				continue
			}
			opts = append(opts, runtimeprotocol.WorkPollOption{
				ID:    fmt.Sprintf("opt-%d", len(opts)+1),
				Label: label,
			})
		}
		if len(opts) < 2 || len(opts) > 10 {
			return nil, invalid
		}
		maxChoices := p.MaxChoices
		if maxChoices < 1 {
			maxChoices = 1
		}
		if maxChoices > len(opts) {
			maxChoices = len(opts)
		}
		var closesAt time.Time
		if strings.TrimSpace(p.ClosesAt) != "" {
			parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(p.ClosesAt))
			if err != nil {
				return nil, invalid
			}
			closesAt = parsed.UTC()
		}

		msgID := "MSG-" + pollID
		seq := ch.LastMainSeq + 1
		ch.LastMainSeq = seq
		ch.LastMessageAt = now.UTC()
		ch.LastPreview = previewText(question)

		poll := WorkPoll{
			Record:     platform.Record{ID: pollID},
			Channel:    channelID,
			MessageID:  msgID,
			By:         c.ID,
			Question:   question,
			Options:    opts,
			MaxChoices: maxChoices,
			Anonymous:  p.Anonymous,
			ClosesAt:   closesAt,
			Votes:      map[string][]string{},
		}
		msg := WorkMessage{
			Record:  platform.Record{ID: msgID},
			Channel: channelID,
			Seq:     seq,
			By:      c.ID,
			At:      now.UTC(),
			Kind:    "poll",
			Body:    question,
			PollID:  pollID,
			Caller:  runtimeprotocol.ReadAICaller(c.Member),
		}
		if err := c.Check(poll); err != nil {
			return nil, err
		}
		return func(r *pb.ChangeRecord) {
			c.Put(r, ch)
			c.Put(r, poll)
			c.Put(r, msg)
			w.advanceSenderRead(c, r, channelID, ch.Creator, seq)
		}, nil
	}

	poll, exists := platform.Get[WorkPoll](c, pollID)
	if !exists || poll.Archived {
		return nil, notFound
	}
	ch, chExists := platform.Get[WorkChannel](c, poll.Channel)
	if !chExists || ch.Archived || (!c.Replaying && !w.canReadChannel(ch, c.ID, now)) {
		return nil, notFound
	}

	switch schema {
	case runtimeprotocol.SchemaPollVote:
		if !c.Replaying && !w.canPostToChannel(ch, c.ID, now) {
			return nil, denied
		}
		if poll.Closed || (!poll.ClosesAt.IsZero() && !now.Before(poll.ClosesAt)) {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
		}
		var p struct {
			Choices []string `json:"choices"`
		}
		if json.Unmarshal(s.GetPayload(), &p) != nil {
			return nil, invalid
		}
		validOpts := map[string]bool{}
		for _, opt := range poll.Options {
			validOpts[opt.ID] = true
		}
		var cleaned []string
		for _, choice := range p.Choices {
			id := strings.TrimSpace(choice)
			if id == "" {
				continue
			}
			if !validOpts[id] {
				return nil, invalid
			}
			if !slices.Contains(cleaned, id) {
				cleaned = append(cleaned, id)
			}
		}
		if len(cleaned) > poll.MaxChoices {
			return nil, invalid
		}
		if poll.Votes == nil {
			poll.Votes = map[string][]string{}
		}
		if len(cleaned) == 0 {
			delete(poll.Votes, c.ID)
		} else {
			poll.Votes[c.ID] = cleaned
		}
		return func(r *pb.ChangeRecord) { c.Put(r, poll) }, nil

	case runtimeprotocol.SchemaPollClose:
		callerPref, hasPref := platform.Get[WorkChannelMember](c, channelMemberID(ch.ID, c.ID))
		isChannelOwner := ch.Creator == c.ID || (hasPref && callerPref.Role == "owner")
		if !c.Replaying && poll.By != c.ID && !isChannelOwner {
			return nil, denied
		}
		poll.Closed = true
		return func(r *pb.ChangeRecord) { c.Put(r, poll) }, nil
	}

	return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_UNKNOWN_SCHEMA}
}

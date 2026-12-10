package work

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
	"strings"
	"time"
)

type ObjectCardsRequest struct {
	Refs []string `json:"refs"`
}

type EphemeralRequest struct {
	Channel string `json:"channel"`
	Kind    string `json:"kind"`
}

func SummaryGuarded(admit func() *platform.Error, allowed bool, store *records.Store, member string, notices []platform.Notification, now time.Time) (InboxSummary, *platform.Error) {
	if err := admit(); err != nil {
		return InboxSummary{}, err
	}
	if !allowed {
		return InboxSummary{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	return SummaryFor(store, member, notices, now), nil
}

func decodeBounded[T any](w http.ResponseWriter, r *http.Request, maxBytes int64) (*T, bool) {
	var out T
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes))
	dec.DisallowUnknownFields()
	if dec.Decode(&out) != nil {
		return nil, false
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return nil, false
	}
	return &out, true
}

func (s MessagesSources) Guarded(admit func() *platform.Error, allowed bool) (MessagesSources, *platform.Error) {
	if err := admit(); err != nil {
		return s, err
	}
	if !allowed {
		return s, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	return s, nil
}

func (s MessagesSources) PublishEphemeral(req EphemeralRequest) (map[string]bool, *platform.Error) {
	ch := strings.TrimSpace(req.Channel)
	if ch == "" {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	if _, err := s.Stream(url.Values{"channel": {ch}, "limit": {"1"}}); err != nil {
		return nil, err
	}
	kind := "typing"
	if strings.TrimSpace(req.Kind) == "viewing" {
		kind = "viewing"
	}
	s.hub().Record(s.Tenant, ch, s.Member, kind, s.Now)
	if s.WakeScope != nil {
		s.WakeScope("channel:" + ch)
	}
	return map[string]bool{"ok": true}, nil
}

func BuildPeopleMap(ids []string, displayName func(string) string) map[string]string {
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		if name := displayName(id); name != "" {
			out[id] = name
		}
	}
	return out
}

func ChangedMessageScopes(store *records.Store, e platform.Event) []string {
	if e.App != protocol.WorkApp || e.Record == nil || e.Record.GetSubmission() == nil {
		return nil
	}
	typ := e.Record.GetSubmission().GetTarget().GetType()
	id := e.Record.GetSubmission().GetTarget().GetId()
	if !strings.HasPrefix(typ, "work.channel") && typ != "work.message" && typ != "work.poll" && typ != "work.scheduledmessage" && typ != protocol.WorkQuestionType {
		return nil
	}
	out := []string{"messages"}
	ch := ""
	for _, changed := range e.Changed {
		if rest, ok := strings.CutPrefix(changed, "work.channel/"); ok && rest != "" {
			ch = rest
			break
		}
	}
	if ch == "" {
		if typ == "work.channel" {
			ch = id
		} else if chPart, _, ok := strings.Cut(id, "@"); ok && typ == "work.channelmember" {
			ch = chPart
		} else {
			var p struct {
				Channel string `json:"channel"`
			}
			_ = json.Unmarshal(e.Record.GetSubmission().GetPayload(), &p)
			ch = strings.TrimSpace(p.Channel)
		}
	}
	if ch == "" && store != nil {
		switch typ {
		case "work.message":
			if m, ok := storeGetWithArchived[WorkMessage](store, MessageType, id, true); ok {
				ch = m.Channel
			}
		case "work.poll":
			if pl, ok := storeGetWithArchived[WorkPoll](store, PollType, id, true); ok {
				ch = pl.Channel
			}
		case "work.scheduledmessage":
			if sm, ok := storeGetWithArchived[WorkScheduledMessage](store, ScheduledMessageType, id, true); ok {
				ch = sm.Channel
			}
		case protocol.WorkQuestionType:
			if q, ok := storeGetWithArchived[AgentQuestion](store, QuestionType, id, true); ok {
				ch = q.Channel
			}
		}
	}
	if ch != "" {
		out = append(out, "channel:"+ch)
	}
	return out
}

type AuthedMessages struct {
	Src MessagesSources
	Err *platform.Error
}

func (a AuthedMessages) SummaryRead() (protocol.MessagesSummaryView, *platform.Error) {
	if a.Err != nil {
		return protocol.MessagesSummaryView{}, a.Err
	}
	return a.Src.Summary(), nil
}

func (a AuthedMessages) SidebarRead() (protocol.MessagesSidebarView, *platform.Error) {
	if a.Err != nil {
		return protocol.MessagesSidebarView{}, a.Err
	}
	return a.Src.Sidebar(), nil
}

func (a AuthedMessages) StreamRead(q url.Values) (protocol.MessageStreamView, *platform.Error) {
	if a.Err != nil {
		return protocol.MessageStreamView{}, a.Err
	}
	return a.Src.Stream(q)
}

func (a AuthedMessages) FeedRead(q url.Values) (protocol.MessageFeedPage, *platform.Error) {
	if a.Err != nil {
		return protocol.MessageFeedPage{}, a.Err
	}
	return a.Src.Feed(q)
}

func (a AuthedMessages) ObjectCardsRead(req *ObjectCardsRequest, ok bool) (protocol.ObjectCardsAnswer, *platform.Error) {
	if !ok || req == nil {
		return protocol.ObjectCardsAnswer{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	if a.Err != nil {
		return protocol.ObjectCardsAnswer{}, a.Err
	}
	return a.Src.ObjectCards(req.Refs)
}

func (a AuthedMessages) ObjectCardsHTTP(w http.ResponseWriter, r *http.Request) (protocol.ObjectCardsAnswer, *platform.Error) {
	req, ok := decodeBounded[ObjectCardsRequest](w, r, 64<<10)
	return a.ObjectCardsRead(req, ok)
}

func (a AuthedMessages) SearchRead(q url.Values) ([]protocol.MessageSearchHit, *platform.Error) {
	if a.Err != nil {
		return nil, a.Err
	}
	return a.Src.Search(q)
}

func (a AuthedMessages) AttachmentRead(id string) (protocol.MessageAttachment, *platform.Error) {
	if a.Err != nil {
		return protocol.MessageAttachment{}, a.Err
	}
	return a.Src.Attachment(id)
}

func (a AuthedMessages) EphemeralWrite(req *EphemeralRequest, ok bool) (map[string]bool, *platform.Error) {
	if !ok || req == nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	if a.Err != nil {
		return nil, a.Err
	}
	return a.Src.PublishEphemeral(*req)
}

func (a AuthedMessages) EphemeralHTTP(w http.ResponseWriter, r *http.Request) (map[string]bool, *platform.Error) {
	req, ok := decodeBounded[EphemeralRequest](w, r, 4<<10)
	return a.EphemeralWrite(req, ok)
}

func (a AuthedMessages) ObjectCardsReq(r *http.Request) (protocol.ObjectCardsAnswer, *platform.Error) {
	return a.ObjectCardsHTTP(nil, r)
}

func (a AuthedMessages) EphemeralReq(r *http.Request) (map[string]bool, *platform.Error) {
	return a.EphemeralHTTP(nil, r)
}

func RegisterMessageRoutes(reg func(pattern, summary string, body, answer any, query [][2]string, fn func(*http.Request, AuthedMessages) (any, *platform.Error))) {
	reg("GET /v1/messages/summary", "Unread channel, direct and mention counts", nil, protocol.MessagesSummaryView{}, nil, func(_ *http.Request, a AuthedMessages) (any, *platform.Error) {
		return a.SummaryRead()
	})
	reg("GET /v1/messages/sidebar", "Authorized channels, direct conversations and self notes", nil, protocol.MessagesSidebarView{}, nil, func(_ *http.Request, a AuthedMessages) (any, *platform.Error) {
		return a.SidebarRead()
	})
	reg("GET /v1/messages/stream", "Paginated messages, polls and typing indicators", nil, protocol.MessageStreamView{}, [][2]string{{"channel", "Channel ID"}, {"thread", "Thread root ID"}, {"before", "Cursor seq"}, {"after", "Cursor seq"}, {"limit", "1-200"}}, func(r *http.Request, a AuthedMessages) (any, *platform.Error) {
		return a.StreamRead(r.URL.Query())
	})
	reg("GET /v1/messages/feed", "Aggregated unreads or active threads", nil, protocol.MessageFeedPage{}, [][2]string{{"tab", "unreads or threads"}, {"cursor", "Opaque cursor"}, {"limit", "1-100"}}, func(r *http.Request, a AuthedMessages) (any, *platform.Error) {
		return a.FeedRead(r.URL.Query())
	})
	reg("POST /v1/messages/object-cards", "Resolve live business object cards per viewer authorization", ObjectCardsRequest{}, protocol.ObjectCardsAnswer{}, nil, func(r *http.Request, a AuthedMessages) (any, *platform.Error) {
		return a.ObjectCardsReq(r)
	})
	reg("GET /v1/messages/search", "Search messages across readable channels", nil, []protocol.MessageSearchHit{}, [][2]string{{"q", "Query"}, {"channel", "Channel ID"}, {"files", "1 for files"}}, func(r *http.Request, a AuthedMessages) (any, *platform.Error) {
		return a.SearchRead(r.URL.Query())
	})
	reg("POST /v1/messages/ephemeral", "Publish non-journaled typing or viewing signal", EphemeralRequest{}, map[string]bool{}, nil, func(r *http.Request, a AuthedMessages) (any, *platform.Error) {
		return a.EphemeralReq(r)
	})
}

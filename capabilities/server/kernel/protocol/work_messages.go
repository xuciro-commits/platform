package protocol

import (
	"platformserver/platform"
	"time"
)

const (
	WorkChannelType          = "work.channel"
	WorkChannelMemberType    = "work.channelmember"
	WorkMessageType          = "work.message"
	WorkPollType             = "work.poll"
	WorkScheduledMessageType = "work.scheduledmessage"

	SchemaChannelCreate           = "work.channel.create"
	SchemaChannelEdit             = "work.channel.edit"
	SchemaChannelJoin             = "work.channel.join"
	SchemaChannelLeave            = "work.channel.leave"
	SchemaChannelInvite           = "work.channel.invite"
	SchemaChannelRemoveMember     = "work.channel.removeMember"
	SchemaChannelArchive          = "work.channel.archive"
	SchemaChannelPinMessage       = "work.channel.pinMessage"
	SchemaChannelRead             = "work.channel.read"
	SchemaChannelPreference       = "work.channel.preference"
	SchemaMessagePost             = "work.message.post"
	SchemaMessageEdit             = "work.message.edit"
	SchemaMessageRetract          = "work.message.retract"
	SchemaMessageReact            = "work.message.react"
	SchemaMessageTopic            = "work.message.topic"
	SchemaMessageForward          = "work.message.forward"
	SchemaPollCreate              = "work.poll.create"
	SchemaPollVote                = "work.poll.vote"
	SchemaPollClose               = "work.poll.close"
	SchemaScheduledMessageCreate  = "work.scheduledmessage.create"
	SchemaScheduledMessageCancel  = "work.scheduledmessage.cancel"
	SchemaScheduledMessageDeliver = "work.scheduledmessage.deliver"
)

type WorkChannel struct {
	platform.Record
	Name           string    `json:"name" field:"required,search" source:"user-input"`
	Description    string    `json:"description,omitempty" type:"longtext" source:"user-input"`
	Kind           string    `json:"kind" choices:"open,public,private,direct,self" field:"readonly"`
	OrgUnit        string    `json:"orgUnit,omitempty" field:"readonly" source:"record"`
	Creator        string    `json:"creator" field:"readonly" source:"record"`
	Participants   []string  `json:"participants,omitempty" field:"readonly"`
	PinnedMessages []string  `json:"pinnedMessages,omitempty" field:"readonly"`
	LastMainSeq    int       `json:"lastMainSeq" field:"readonly"`
	LastMessageAt  time.Time `json:"lastMessageAt,omitzero" field:"readonly"`
	LastPreview    string    `json:"lastPreview,omitempty" field:"readonly"`
}

type WorkChannelMember struct {
	platform.Record
	Channel           string `json:"channel" field:"readonly"`
	Member            string `json:"member" field:"readonly"`
	Role              string `json:"role,omitempty" choices:"owner,member" field:"readonly"`
	LastReadSeq       int    `json:"lastReadSeq" field:"readonly"`
	UnreadOverrideSeq int    `json:"unreadOverrideSeq,omitempty" field:"readonly"`
	Muted             bool   `json:"muted,omitempty" field:"readonly"`
	Pinned            bool   `json:"pinned,omitempty" field:"readonly"`
	Group             string `json:"group,omitempty" field:"readonly"`
}

type MessageAttachment struct {
	MediaSet string `json:"mediaSet,omitempty"`
	Item     string `json:"item,omitempty"`
	Hash     string `json:"hash,omitempty"`
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	Mime     string `json:"mime"`
	Size     int    `json:"size"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
}

type WorkMessage struct {
	platform.Record
	Channel       string              `json:"channel" field:"readonly,search"`
	Seq           int                 `json:"seq" field:"readonly"`
	By            string              `json:"by" field:"readonly"`
	At            time.Time           `json:"at,omitzero" field:"readonly"`
	Kind          string              `json:"kind" choices:"text,poll,system,question" field:"readonly"`
	Body          string              `json:"body,omitempty" type:"longtext" field:"search" source:"user-input"`
	ReplyTo       string              `json:"replyTo,omitempty" field:"readonly"`
	ThreadRoot    string              `json:"threadRoot,omitempty" field:"readonly"`
	ThreadTopic   string              `json:"threadTopic,omitempty" field:"readonly,search"`
	ReplyCount    int                 `json:"replyCount,omitempty" field:"readonly"`
	LastReplyAt   time.Time           `json:"lastReplyAt,omitzero" field:"readonly"`
	Repliers      []string            `json:"repliers,omitempty" field:"readonly"`
	Refs          []string            `json:"refs,omitempty" field:"readonly"`
	Mentions      []string            `json:"mentions,omitempty" field:"readonly"`
	Attachments   []MessageAttachment `json:"attachments,omitempty" type:"json" field:"readonly"`
	Reactions     map[string][]string `json:"reactions,omitempty" type:"json" field:"readonly"`
	PollID        string              `json:"pollId,omitempty" field:"readonly"`
	QuestionID    string              `json:"questionId,omitempty" field:"readonly"`
	Caller        *AICaller           `json:"caller,omitempty" type:"json" field:"readonly"`
	ClientBatchID string              `json:"clientBatchId,omitempty" field:"readonly"`
	EditedAt      time.Time           `json:"editedAt,omitzero" field:"readonly"`
	RetractedAt   time.Time           `json:"retractedAt,omitzero" field:"readonly"`
	Pinned        bool                `json:"pinned,omitempty" field:"readonly"`
}

type WorkPollOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type WorkPoll struct {
	platform.Record
	Channel    string              `json:"channel" field:"readonly"`
	MessageID  string              `json:"messageId" field:"readonly"`
	By         string              `json:"by" field:"readonly"`
	Question   string              `json:"question" field:"required,search" source:"user-input"`
	Options    []WorkPollOption    `json:"options" type:"json" field:"readonly"`
	MaxChoices int                 `json:"maxChoices" field:"readonly"`
	Anonymous  bool                `json:"anonymous,omitempty" field:"readonly"`
	ClosesAt   time.Time           `json:"closesAt,omitzero" field:"readonly"`
	Closed     bool                `json:"closed,omitempty" field:"readonly"`
	Votes      map[string][]string `json:"votes,omitempty" type:"json" field:"readonly"`
}

type WorkScheduledMessage struct {
	platform.Record
	Channel     string              `json:"channel" field:"readonly"`
	By          string              `json:"by" field:"readonly"`
	Body        string              `json:"body" type:"longtext" field:"readonly" source:"user-input"`
	Refs        []string            `json:"refs,omitempty" field:"readonly"`
	Attachments []MessageAttachment `json:"attachments,omitempty" type:"json" field:"readonly"`
	SendAt      time.Time           `json:"sendAt,omitzero" field:"readonly"`
	State       string              `json:"state" choices:"pending,sent,canceled" field:"readonly"`
	MessageID   string              `json:"messageId,omitempty" field:"readonly"`
}

type ChannelNavItem struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	Description    string     `json:"description,omitempty"`
	Kind           string     `json:"kind"`
	OrgUnit        string     `json:"orgUnit,omitempty"`
	Archived       bool       `json:"archived,omitempty"`
	Pinned         bool       `json:"pinned,omitempty"`
	Muted          bool       `json:"muted,omitempty"`
	Group          string     `json:"group,omitempty"`
	Joined         bool       `json:"joined,omitempty"`
	UnreadCount    int        `json:"unreadCount"`
	MentionCount   int        `json:"mentionCount"`
	LastMainSeq    int        `json:"lastMainSeq"`
	LastMessageAt  *time.Time `json:"lastMessageAt,omitempty"`
	LastPreview    string     `json:"lastPreview,omitempty"`
	Participants   []string   `json:"participants,omitempty"`
	PinnedMessages []string   `json:"pinnedMessages,omitempty"`
}

type DirectNavItem struct {
	ChannelID    string   `json:"channelId"`
	MemberID     string   `json:"memberId"`
	Name         string   `json:"name"`
	Avatar       string   `json:"avatar,omitempty"`
	Agent        bool     `json:"agent,omitempty"`
	Online       bool     `json:"online,omitempty"`
	StatusText   string   `json:"statusText,omitempty"`
	StatusTone   string   `json:"statusTone,omitempty"`
	StatusUntil  string   `json:"statusUntil,omitempty"`
	QuietActive  bool     `json:"quietActive,omitempty"`
	UnreadCount  int      `json:"unreadCount"`
	IsGroup      bool     `json:"isGroup,omitempty"`
	Participants []string `json:"participants,omitempty"`
	MemberCount  int      `json:"memberCount,omitempty"`
}

type MessagesSummaryView struct {
	UnreadChannels int `json:"unreadChannels"`
	UnreadDirect   int `json:"unreadDirect"`
	UnreadMentions int `json:"unreadMentions"`
}

type MessagesSidebarView struct {
	SelfChannelID string               `json:"selfChannelId"`
	Channels      []ChannelNavItem     `json:"channels"`
	Directs       []DirectNavItem      `json:"directs"`
	Agents        []MessageMemberEntry `json:"agents,omitempty"`
}

type ChannelMemberPref struct {
	Role              string `json:"role,omitempty"`
	LastReadSeq       int    `json:"lastReadSeq"`
	UnreadOverrideSeq int    `json:"unreadOverrideSeq,omitempty"`
	Muted             bool   `json:"muted,omitempty"`
	Pinned            bool   `json:"pinned,omitempty"`
	Group             string `json:"group,omitempty"`
}

type MessageReplyPreview struct {
	By   string `json:"by"`
	Body string `json:"body"`
}

type MessageItemView struct {
	ID           string               `json:"id"`
	Channel      string               `json:"channel"`
	Seq          int                  `json:"seq"`
	By           string               `json:"by"`
	At           time.Time            `json:"at"`
	Kind         string               `json:"kind"`
	Body         string               `json:"body,omitempty"`
	ReplyTo      string               `json:"replyTo,omitempty"`
	ReplyPreview *MessageReplyPreview `json:"replyPreview,omitempty"`
	ThreadRoot   string               `json:"threadRoot,omitempty"`
	ThreadTopic  string               `json:"threadTopic,omitempty"`
	ReplyCount   int                  `json:"replyCount,omitempty"`
	LastReplyAt  *time.Time           `json:"lastReplyAt,omitempty"`
	Repliers     []string             `json:"repliers,omitempty"`
	Refs         []string             `json:"refs,omitempty"`
	Mentions     []string             `json:"mentions,omitempty"`
	Attachments  []MessageAttachment  `json:"attachments,omitempty"`
	Reactions    map[string][]string  `json:"reactions,omitempty"`
	PollID       string               `json:"pollId,omitempty"`
	QuestionID   string               `json:"questionId,omitempty"`
	Caller       *AICaller            `json:"caller,omitempty"`
	EditedAt     *time.Time           `json:"editedAt,omitempty"`
	RetractedAt  *time.Time           `json:"retractedAt,omitempty"`
	Pinned       bool                 `json:"pinned,omitempty"`
}

type PollOptionView struct {
	ID     string   `json:"id"`
	Label  string   `json:"label"`
	Count  int      `json:"count"`
	Voters []string `json:"voters,omitempty"`
}

type PollView struct {
	ID         string           `json:"id"`
	Channel    string           `json:"channel"`
	MessageID  string           `json:"messageId"`
	Question   string           `json:"question"`
	Options    []PollOptionView `json:"options"`
	MaxChoices int              `json:"maxChoices"`
	Anonymous  bool             `json:"anonymous,omitempty"`
	ClosesAt   *time.Time       `json:"closesAt,omitempty"`
	Closed     bool             `json:"closed,omitempty"`
	TotalVotes int              `json:"totalVotes"`
	MyVotes    []string         `json:"myVotes,omitempty"`
}

type ScheduledMessageView struct {
	ID          string              `json:"id"`
	Channel     string              `json:"channel"`
	Body        string              `json:"body,omitempty"`
	Refs        []string            `json:"refs,omitempty"`
	Attachments []MessageAttachment `json:"attachments,omitempty"`
	SendAt      time.Time           `json:"sendAt"`
}

type MessageStreamView struct {
	Channel     ChannelNavItem         `json:"channel"`
	Member      *ChannelMemberPref     `json:"member,omitempty"`
	LastReadSeq int                    `json:"lastReadSeq"`
	Messages    []MessageItemView      `json:"messages"`
	Scheduled   []ScheduledMessageView `json:"scheduled,omitempty"`
	Polls       map[string]PollView    `json:"polls,omitempty"`
	People      map[string]string      `json:"people,omitempty"`
	Typing      []string               `json:"typing,omitempty"`
	HasOlder    bool                   `json:"hasOlder,omitempty"`
	HasNewer    bool                   `json:"hasNewer,omitempty"`
}

type MessageFeedItem struct {
	ID          string          `json:"id"`
	Channel     string          `json:"channel"`
	ChannelName string          `json:"channelName"`
	ChannelKind string          `json:"channelKind"`
	Message     MessageItemView `json:"message"`
	Unread      bool            `json:"unread,omitempty"`
}

type MessageFeedPage struct {
	Items      []MessageFeedItem `json:"items"`
	People     map[string]string `json:"people,omitempty"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

type ObjectCardAction struct {
	Schema  string         `json:"schema"`
	Allowed bool           `json:"allowed"`
	Reason  string         `json:"reason,omitempty"`
	Inputs  map[string]any `json:"inputs,omitempty"`
}

type ObjectCardItem struct {
	Ref        string                       `json:"ref"`
	Type       string                       `json:"type"`
	ID         string                       `json:"id"`
	Readable   bool                         `json:"readable"`
	Reason     string                       `json:"reason,omitempty"`
	Archived   bool                         `json:"archived,omitempty"`
	Revision   int                          `json:"revision,omitempty"`
	Values     map[string]any               `json:"values,omitempty"`
	Refs       map[string]map[string]string `json:"refs,omitempty"`
	Restricted []string                     `json:"restricted,omitempty"`
	Actions    []ObjectCardAction           `json:"actions,omitempty"`
}

type ObjectCardsAnswer struct {
	Cards map[string]ObjectCardItem `json:"cards"`
}

type MessageSearchHit struct {
	ID          string    `json:"id"`
	Channel     string    `json:"channel"`
	ChannelName string    `json:"channelName,omitempty"`
	ThreadRoot  string    `json:"threadRoot,omitempty"`
	By          string    `json:"by"`
	At          time.Time `json:"at"`
	Body        string    `json:"body,omitempty"`
}

type MentionEntry struct {
	ID          string    `json:"id"`
	Channel     string    `json:"channel"`
	ChannelName string    `json:"channelName,omitempty"`
	ThreadRoot  string    `json:"threadRoot,omitempty"`
	By          string    `json:"by"`
	At          time.Time `json:"at"`
	Body        string    `json:"body,omitempty"`
}

type MessageMemberEntry struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Avatar      string `json:"avatar,omitempty"`
	Agent       bool   `json:"agent,omitempty"`
	Online      bool   `json:"online,omitempty"`
	StatusText  string `json:"statusText,omitempty"`
	StatusTone  string `json:"statusTone,omitempty"`
	StatusUntil string `json:"statusUntil,omitempty"`
	QuietActive bool   `json:"quietActive,omitempty"`
}

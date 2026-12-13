package activity

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"

	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
)

const (
	ID             = "relations"
	LinkType       = "platform.link"
	SchemaLink     = "platform.link"
	SchemaUnlink   = "platform.unlink"
	CommentType    = "platform.comment"
	FollowType     = "platform.follow"
	SchemaComment  = "platform.comment.add"
	SchemaFollow   = "platform.follow.add"
	SchemaUnfollow = "platform.follow.remove"
)

type Comment = runtimeprotocol.RecordComment
type Follow = runtimeprotocol.RecordFollow

var mention = regexp.MustCompile(`@([A-Za-z0-9][A-Za-z0-9._-]*)`)

func entities() []platform.RecordType {
	return []platform.RecordType{
		{Type: CommentType, Title: "Comment", Model: Comment{}, Display: "text", Description: "A member's comment on a record; readable exactly when the record is.",
			Scope: platform.Scope{Through: func(record any) string { return record.(Comment).Target }}},
		{Type: FollowType, Title: "Follow", Model: Follow{}, Description: "A member following a record, told of its changes and comments.",
			Scope: platform.Scope{Through: func(record any) string { return record.(Follow).Target }}},
	}
}

type Link = platform.RelationLink
type Note = platform.RelationNote

type Relations struct {
	host      platform.RelationsHost
	mu        sync.Mutex
	links     []Link
	notes     []Note
	authority platform.Authority
}

func New(tenant string, authorities platform.Authorities) *Relations {
	any := []string{platform.AnyMember}
	ref := func(name string) platform.Field {
		return platform.Field{Name: name, Type: "entity", Required: true, Description: "<type>/<id> of an entity of an app you hold a role in"}
	}
	return &Relations{authority: authorities(tenant, ID, platform.NewCatalog(
		platform.Action{Schema: SchemaLink, Target: LinkType, Capability: "links", Title: "Link entities",
			Description: "Relate two entities, of the same or of different apps.", Payload: []platform.Field{ref("from"), ref("to")}, Roles: any},
		platform.Action{Schema: SchemaUnlink, Target: LinkType, Capability: "links", Title: "Unlink entities",
			Description: "Remove the relation between two entities.", Payload: []platform.Field{ref("from"), ref("to")}, Roles: any},
		platform.Action{Schema: SchemaComment, Target: CommentType, New: true, Capability: "comments", Title: "Comment",
			Description: "Comment on a record you may read; @member tells them. You then follow the record.",
			Payload:     []platform.Field{ref("target"), {Name: "text", Type: "string", Required: true, Description: "The comment"}}, Roles: any},
		platform.Action{Schema: SchemaFollow, Target: FollowType, Capability: "comments", Title: "Follow",
			Description: "Be told of a record's changes and comments.", Payload: []platform.Field{ref("target")}, Roles: any},
		platform.Action{Schema: SchemaUnfollow, Target: FollowType, Capability: "comments", Title: "Unfollow",
			Description: "Stop being told of a record's changes and comments.", Payload: []platform.Field{}, Roles: any},
	), LinkType, CommentType, FollowType)}
}

type relationsState struct {
	Links []Link `json:"links"`
	Notes []Note `json:"notes"`
}

func (r *Relations) SnapshotFormat() string { return "relations.state.v1" }

func (r *Relations) Snapshot() (json.RawMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.authority.SnapshotWith(relationsState{r.links, r.notes})
}

func (r *Relations) Restore(raw json.RawMessage) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var s relationsState
	if err := r.authority.RestoreWith(raw, &s); err != nil {
		return err
	}
	r.links, r.notes = s.Links, s.Notes
	return nil
}

func (r *Relations) LegacyRelations() []platform.RelationLink {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.links)
}

func (*Relations) ManifestID() string { return ID }

func (r *Relations) Manifest() platform.Manifest {
	return platform.Manifest{ID: r.ManifestID(), Title: platform.BuiltinManifestTitle(ID), Version: "1", Actions: r.authority.Catalog(), Reads: []string{"links", "timeline"}, Everyone: []string{"links", "timeline"},
		Entities: entities()}
}

func (r *Relations) Declarations() []*pb.AuthorityDeclaration { return r.authority.Declarations() }
func (r *Relations) Authority() platform.Authority            { return r.authority }

func (r *Relations) Fork(authority platform.Authority) (platform.Service, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return &Relations{host: r.host, links: slices.Clone(r.links), authority: authority}, nil
}
func (r *Relations) AcceptedState() (json.RawMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return json.Marshal(r.links)
}
func (*Relations) ValidateAcceptedState(raw json.RawMessage) error {
	var links []Link
	if err := json.Unmarshal(raw, &links); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, l := range links {
		key := l.From + "\x00" + l.To
		if l.From == "" || l.To == "" || l.By == "" || l.At.IsZero() || seen[key] {
			return fmt.Errorf("invalid accepted relation link")
		}
		seen[key] = true
	}
	return nil
}
func (r *Relations) ApplyAcceptedState(raw json.RawMessage) error {
	if err := r.ValidateAcceptedState(raw); err != nil {
		return err
	}
	var links []Link
	_ = json.Unmarshal(raw, &links)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.links = links
	return nil
}

func (r *Relations) sees(c platform.Caller, entity string) bool {
	class, _, ok := strings.Cut(entity, "/")
	if !ok || r.host == nil {
		return false
	}
	app, ok := r.host.OwnerOf(class)
	return ok && c.Roles[app] != ""
}

func (r *Relations) AttachRelations(h platform.RelationsHost) { r.host = h }

func (r *Relations) AttachOwner(bindings runtimeprotocol.OwnerBindings) {
	r.AttachRelations(bindings.Relations)
}

func (r *Relations) Submit(c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	switch s.GetSchema().GetName() {
	case SchemaComment, SchemaFollow, SchemaUnfollow:
		return r.collaborate(c, s, now)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var p struct{ From, To string }
	json.Unmarshal(s.GetPayload(), &p)
	entities := []string{p.From, p.To}
	allowed := func() bool {
		return !slices.ContainsFunc(entities, func(e string) bool { return !r.sees(c, e) })
	}
	return r.authority.Receive(c, s, now, allowed, func() (func(*pb.ChangeRecord), *platform.Error) {
		invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		if slices.ContainsFunc(entities, func(e string) bool { return !strings.Contains(e, "/") }) {
			return nil, invalid
		}
		if !c.Replaying && !c.LegacyRelationWritable(p.From, p.To) {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Use the object's declared relationship transaction / 请使用对象声明的关系事务")
		}
		linked := slices.IndexFunc(r.links, func(l Link) bool { return l.From == p.From && l.To == p.To })
		switch s.GetSchema().GetName() {
		case SchemaLink:
			if linked >= 0 {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
			}
			return func(rec *pb.ChangeRecord) {
				r.links = append(r.links, Link{From: p.From, To: p.To, By: c.ID, At: rec.GetRecordedTime().AsTime()})
			}, nil
		case SchemaUnlink:
			if linked < 0 {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
			}
			return func(*pb.ChangeRecord) { r.links = slices.Delete(r.links, linked, linked+1) }, nil
		}
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_UNKNOWN_SCHEMA}
	})
}

func (r *Relations) Read(c platform.Caller, name string) (any, *platform.Error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if name == "links" {
		out := c.OwnedRelations("")
		for _, l := range r.links {
			if c.LegacyRelationActive(l) && r.sees(c, l.From) && r.sees(c, l.To) {
				out = append(out, l)
			}
		}
		return out, nil
	}
	out := []Note{}
	for _, n := range r.notes {
		if r.sees(c, n.Entity) {
			out = append(out, n)
		}
	}
	return out, nil
}

func (r *Relations) Observe(e platform.Event, events []string) {
	raw, err := r.PlanObserved(r.host.Automation(platform.Caller{}, ID), e, events)
	if err == nil {
		_ = r.ApplyObserved(raw)
	}
}

func (r *Relations) PlanObserved(c platform.Caller, e platform.Event, events []string) (json.RawMessage, error) {
	s := e.Record.GetSubmission()
	entity := s.GetTarget().GetType() + "/" + s.GetTarget().GetId()
	if t := s.GetTarget().GetType(); t != CommentType && t != FollowType && t != LinkType && !strings.HasPrefix(s.GetPrincipalId(), "app:") {
		r.tell(c, platform.Notification{Category: runtimeprotocol.NotificationSystem, Ref: entity,
			Title: entity + " changed: " + s.GetSchema().GetName(), Body: "by " + s.GetPrincipalId(),
			Key: "change:" + e.App + "/" + e.Record.GetChangeId()}, []string{s.GetPrincipalId()}, e.Record.GetRecordedTime().AsTime())
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	notes := []Note{}
	for _, name := range events {
		declared, _ := r.host.ProtocolEvent(name)
		text := entity + ", by " + s.GetPrincipalId()
		about := []string{entity}
		for _, l := range r.links {
			if l.From == entity && !slices.Contains(about, l.To) {
				about = append(about, l.To)
			}
			if l.To == entity && !slices.Contains(about, l.From) {
				about = append(about, l.From)
			}
		}
		for _, x := range about {
			notes = append(notes, Note{Entity: x, By: "app:" + e.App, At: e.Record.GetRecordedTime().AsTime(), Title: declared.Title, Text: text})
		}
	}
	return json.Marshal(notes)
}

func (*Relations) ValidateObserved(raw json.RawMessage) error {
	var notes []Note
	if err := json.Unmarshal(raw, &notes); err != nil {
		return err
	}
	for _, n := range notes {
		if n.Entity == "" || !strings.HasPrefix(n.By, "app:") || n.At.IsZero() || n.Title == "" || n.Text == "" {
			return fmt.Errorf("invalid saved timeline note")
		}
	}
	return nil
}

func (r *Relations) ApplyObserved(raw json.RawMessage) error {
	if err := r.ValidateObserved(raw); err != nil {
		return err
	}
	var notes []Note
	_ = json.Unmarshal(raw, &notes)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.notes = append(r.notes, notes...)
	return nil
}

func (r *Relations) Links(c platform.Caller, entity string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, l := range r.links {
		if !c.LegacyRelationActive(l) {
			continue
		}
		switch {
		case l.From == entity && r.sees(c, l.To):
			out = append(out, l.To)
		case l.To == entity && r.sees(c, l.From):
			out = append(out, l.From)
		}
	}
	return out
}

func (r *Relations) Link(c platform.Caller, from, to *pb.EntityRef, key string, now time.Time) *platform.Error {
	payload, _ := json.Marshal(map[string]string{"from": from.GetType() + "/" + from.GetId(), "to": to.GetType() + "/" + to.GetId()})
	_, err := r.Submit(r.host.As(c, ID), &pb.Submission{TenantId: c.Tenant, PrincipalId: c.ID, Authority: ID,
		Target: &pb.EntityRef{Type: LinkType, Id: key}, Schema: &pb.SchemaRef{Name: SchemaLink, Version: 1}, IdempotencyKey: key, Payload: payload}, now)
	return err
}

func (r *Relations) collaborate(c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	var p struct{ Target, Text string }
	json.Unmarshal(s.GetPayload(), &p)
	return r.authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		id := s.GetTarget().GetId()
		if s.GetSchema().GetName() == SchemaUnfollow {
			f, ok := platform.Get[Follow](c, id)
			if !ok || f.Archived || f.Member != c.ID && !c.Replaying {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
			}
			f.Archived = true
			return func(rec *pb.ChangeRecord) { c.Put(rec, f) }, nil
		}
		if !strings.Contains(p.Target, "/") || !c.Replaying && !r.host.Readable(c.Member, p.Target, now) {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		follow := Follow{Record: platform.Record{ID: runtimeprotocol.FollowID(c.ID, p.Target)}, Member: c.ID, Target: p.Target}
		existing, following := platform.Get[Follow](c, follow.ID)
		following = following && !existing.Archived
		if s.GetSchema().GetName() == SchemaFollow {
			if s.GetTarget().GetId() != follow.ID {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
			}
			if following {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
			}
			return func(rec *pb.ChangeRecord) { c.Put(rec, follow) }, nil
		}
		text := strings.TrimSpace(p.Text)
		if text == "" {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		if _, known := platform.Get[Comment](c, id); known {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
		}
		comment := Comment{Record: platform.Record{ID: id}, Target: p.Target, Text: text, By: c.ID}
		for _, m := range mention.FindAllStringSubmatch(text, -1) {
			if _, ok := r.host.Member(m[1]); ok && m[1] != c.ID && !slices.Contains(comment.Mentions, m[1]) {
				comment.Mentions = append(comment.Mentions, m[1])
			}
		}
		return func(rec *pb.ChangeRecord) {
			c.Put(rec, comment)
			if !following {
				c.Put(rec, follow)
			}
			var to []platform.Recipient
			for _, m := range comment.Mentions {
				to = append(to, platform.Recipient{Member: m})
			}
			c.Notify(platform.Notification{Category: runtimeprotocol.NotificationMention, Title: c.ID + " mentioned you on " + p.Target, Body: text, Ref: p.Target, Key: "mention:" + id}, now, to...)
			r.tell(c, platform.Notification{Category: runtimeprotocol.NotificationMention, Title: "New comment on " + p.Target, Body: text, Ref: p.Target, Key: "comment:" + id}, append(comment.Mentions, c.ID), now)
		}, nil
	})
}

func (r *Relations) tell(c platform.Caller, notice platform.Notification, skip []string, now time.Time) {
	domain, _ := json.Marshal([]any{[]any{"target", "=", notice.Ref}})
	follows, _, _ := platform.Find[Follow](r.host.Automation(c, ID), platform.Query{Domain: domain, Limit: 1000})
	var to []platform.Recipient
	for _, f := range follows {
		if !slices.Contains(skip, f.Member) {
			to = append(to, platform.Recipient{Member: f.Member})
		}
	}
	if len(to) > 0 {
		r.host.Automation(c, ID).Notify(notice, now, to...)
	}
}

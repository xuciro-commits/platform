package delegation

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
)

func SanitizeRecordForAI(host runtimeprotocol.AgentHost, member platform.Member, typ string, rawRecord map[string]any) map[string]any {
	aiMember := member
	aiMember.AIContext = true
	info, known := falseEntityInfo(host, typ)
	if !known {
		if id, ok := rawRecord["id"]; ok {
			return map[string]any{"id": id}
		}
		return map[string]any{}
	}
	roles := aiMember.RolesIn(typ)
	clean := map[string]any{}
	for k, v := range rawRecord {
		if k == "withheld" || k == "internal" {
			continue
		}
		if k == "id" || k == "revision" || k == "created" || k == "changed" || k == "archived" {
			clean[k] = v
			continue
		}
		field, ok := info.Field(k)
		if !ok || field.Internal || !field.ReadableFor(aiMember, roles) {
			continue
		}
		clean[k] = v
	}
	return clean
}

func falseEntityInfo(host runtimeprotocol.AgentHost, typ string) (platform.RecordTypeInfo, bool) {
	if host == nil || strings.TrimSpace(typ) == "" {
		return platform.RecordTypeInfo{}, false
	}
	return host.Entity(typ)
}

func FormatChannelAgentContext(host runtimeprotocol.AgentHost, member platform.Member, ch runtimeprotocol.WorkChannel, history []runtimeprotocol.WorkMessage, now time.Time) string {
	aiMember := member
	aiMember.AIContext = true
	if len(history) > 20 {
		history = history[len(history)-20:]
	}
	type msgEntry struct {
		ID         string   `json:"id"`
		Seq        int      `json:"seq"`
		By         string   `json:"by"`
		At         string   `json:"at"`
		Body       string   `json:"body"`
		ThreadRoot string   `json:"threadRoot,omitempty"`
		Refs       []string `json:"refs,omitempty"`
	}
	msgs := make([]msgEntry, 0, len(history))
	seenRefs := []string{}
	for _, m := range history {
		if !m.RetractedAt.IsZero() {
			continue
		}
		msgs = append(msgs, msgEntry{
			ID:         m.ID,
			Seq:        m.Seq,
			By:         m.By,
			At:         m.At.UTC().Format(time.RFC3339),
			Body:       m.Body,
			ThreadRoot: m.ThreadRoot,
			Refs:       m.Refs,
		})
		for _, ref := range m.Refs {
			if !slices.Contains(seenRefs, ref) && len(seenRefs) < 16 {
				seenRefs = append(seenRefs, ref)
			}
		}
	}
	cards := map[string]map[string]any{}
	if host != nil {
		for _, ref := range seenRefs {
			typ, id, ok := strings.Cut(ref, "/")
			if !ok || typ == "" || id == "" {
				continue
			}
			domain, _ := json.Marshal([]any{[]any{"id", "=", id}})
			rows := host.LoadDelegationRecords(aiMember, typ, domain, now)
			if len(rows) > 0 {
				cards[ref] = SanitizeRecordForAI(host, aiMember, typ, rows[0])
			}
		}
	}
	envelope := map[string]any{
		"channel": map[string]any{
			"id":   ch.ID,
			"name": ch.Name,
			"kind": ch.Kind,
		},
		"messages": msgs,
		"records":  cards,
	}
	raw, _ := json.Marshal(envelope)
	return "资料:\n" + string(raw)
}

func delegationMatchesChannelMessage(d Delegation, ch runtimeprotocol.WorkChannel, msg runtimeprotocol.WorkMessage) bool {
	agentHandle := "agent:" + d.Name
	if msg.By == agentHandle || (msg.Caller != nil && msg.Caller.Kind == "delegation" && msg.Caller.Name == d.Name) {
		return false
	}
	if slices.Contains(msg.Mentions, d.Name) || slices.Contains(msg.Mentions, agentHandle) {
		if d.Trigger.Kind == "channel" && d.Trigger.Object != "" && d.Trigger.Object != ch.ID && d.Trigger.Object != ch.Name {
			return false
		}
		return true
	}
	isOneOnOneDirect := ch.Kind == "direct" && !strings.HasPrefix(ch.ID, "GDM-") && len(ch.Participants) == 2
	if isOneOnOneDirect && (slices.Contains(ch.Participants, agentHandle) || slices.Contains(ch.Participants, d.Name)) {
		return true
	}
	if d.Trigger.Kind == "channel" {
		if d.Trigger.Object == "" || d.Trigger.Object == ch.ID || d.Trigger.Object == ch.Name {
			return true
		}
	}
	return false
}

func (a *Service) interestedChannelMessage(e platform.Event) bool {
	s := e.Record.GetSubmission()
	if e.App != runtimeprotocol.WorkApp || s.GetSchema().GetName() != runtimeprotocol.SchemaMessagePost || a.host == nil {
		return false
	}
	c := a.automation(runtimeprotocol.AgentApp, false)
	delegations, _, _ := platform.Find[Delegation](c, platform.Query{Domain: activeDelegationsDomain})
	if len(delegations) == 0 {
		return false
	}
	wc := a.automation(runtimeprotocol.WorkApp, false)
	msg, ok := platform.Get[runtimeprotocol.WorkMessage](wc, s.GetTarget().GetId())
	if !ok {
		return false
	}
	ch, ok := platform.Get[runtimeprotocol.WorkChannel](wc, msg.Channel)
	if !ok || ch.Archived {
		return false
	}
	for _, d := range delegations {
		if delegationMatchesChannelMessage(d, ch, msg) {
			return true
		}
	}
	return false
}

func canDelegatorReadChannel(host runtimeprotocol.AgentHost, ch runtimeprotocol.WorkChannel, memberID string, now time.Time) bool {
	if ch.Archived || memberID == "" {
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
		if slices.Contains(ch.Participants, memberID) {
			return true
		}
		if ch.OrgUnit != "" && host != nil {
			day := now.UTC().Format(time.DateOnly)
			return slices.Contains(host.Units("member:"+memberID, "", day), ch.OrgUnit)
		}
	}
	return false
}

func (a *Service) listenChannelMessage(c platform.Caller, e platform.Event, now time.Time) *platform.Error {
	ac := a.host.Automation(c, runtimeprotocol.AgentApp)
	wc := a.host.Automation(c, runtimeprotocol.WorkApp)
	s := e.Record.GetSubmission()
	msgID := s.GetTarget().GetId()
	msg, exists := platform.Get[runtimeprotocol.WorkMessage](wc, msgID)
	if !exists || !msg.RetractedAt.IsZero() {
		return nil
	}
	ch, chExists := platform.Get[runtimeprotocol.WorkChannel](wc, msg.Channel)
	if !chExists || ch.Archived {
		return nil
	}

	hops := a.host.EventHops()
	if msg.Caller != nil && msg.Caller.Hops > hops {
		hops = msg.Caller.Hops
	}
	if msg.Caller != nil || strings.HasPrefix(msg.By, "app:") {
		if hops == 0 {
			hops = 1
		}
	}

	delegations, _, _ := platform.Find[Delegation](ac, platform.Query{Domain: activeDelegationsDomain, Sort: []string{"id"}})
	for _, d := range delegations {
		if !delegationMatchesChannelMessage(d, ch, msg) {
			continue
		}
		if msg.Caller != nil && msg.Caller.Kind == "delegation" && msg.Caller.Name == d.Name && hops == 0 {
			continue
		}
		sub := &pb.Submission{
			TenantId:       a.tenant,
			PrincipalId:    c.ID,
			Authority:      runtimeprotocol.AgentApp,
			IdempotencyKey: fmt.Sprintf("delegation-channel:%s:%s:%s", d.ID, e.Record.GetChangeId(), msgID),
			Target:         &pb.EntityRef{Type: runtimeprotocol.DelegationEventType, Id: fmt.Sprintf("ev-ch-%s-%s", d.ID, e.Record.GetChangeId())},
			Schema:         &pb.SchemaRef{Name: runtimeprotocol.SchemaDelegationIngest, Version: 1},
			Payload:        platform.Raw(map[string]any{"event": map[string]any{"subject": runtimeprotocol.WorkMessageType + "/" + msgID, "channel": ch.ID}}),
		}
		_, err := a.authority.Receive(c, sub, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
			currentDlg, ok := platform.Get[Delegation](ac, d.ID)
			if !ok || currentDlg.State != "active" {
				return func(*pb.ChangeRecord) {}, nil
			}
			member, permitted, reason := a.checkDelegatorPermits(currentDlg)
			if !permitted {
				return func(r *pb.ChangeRecord) {
					a.pauseDelegationForPermission(c, r, currentDlg, reason, now)
				}, nil
			}
			if !canDelegatorReadChannel(a.host, ch, member.ID, now) {
				return func(*pb.ChangeRecord) {}, nil
			}
			chDomain, _ := json.Marshal([]any{[]any{"channel", "=", ch.ID}})
			history, _, _ := platform.Find[runtimeprotocol.WorkMessage](wc, platform.Query{Domain: chDomain, Sort: []string{"-seq"}, Limit: 20})
			slices.Reverse(history)
			detail := FormatChannelAgentContext(a.host, member, ch, history, now)
			threadRoot := cmp.Or(msg.ThreadRoot, msg.ID)
			return func(r *pb.ChangeRecord) {
				seq := a.nextEventSeq(ac)
				ev := DelegationEvent{
					Record:     platform.Record{ID: fmt.Sprintf("ev-%d", seq)},
					Seq:        seq,
					ExternalID: e.Record.GetChangeId() + ":" + msgID,
					Source:     "channel",
					SourceName: ch.ID,
					EventType:  "channel.mention." + currentDlg.Name,
					Subject:    runtimeprotocol.WorkMessageType + "/" + msgID,
					Summary:    fmt.Sprintf("#%s @%s: %s", ch.Name, currentDlg.Name, msg.Body),
					Detail:     detail,
					Link:       threadRoot,
					Hops:       hops,
					Routed:     []string{currentDlg.Name},
					ReceivedAt: now,
				}
				_, _, hopBlocked := a.enqueueDelegationEvent(c, r, currentDlg, ev, nil, "", now)
				ev.HopBlocked = hopBlocked
				if hopBlocked {
					ev.Routed = []string{}
				}
				ac.Put(r, ev)
			}, nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

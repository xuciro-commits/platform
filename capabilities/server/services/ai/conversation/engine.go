package conversation

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/ai/gateway"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Engine struct {
	Runtime     gateway.Runtime
	Tools       gateway.Tools
	Now         func() time.Time
	Say         func(string) string
	DisplayName func(string) string
}

type replyOptions struct {
	allowSpeak        bool
	forceChannelReply bool
	threadRoot        string
}

var fillerPhrases = map[string]bool{
	"\u5582": true, "\u55ef": true, "\u55ef\u55ef": true, "\u54e6": true, "\u554a": true, "\u54ce": true,
	"\u4f60\u597d": true, "\u60a8\u597d": true, "\u597d\u7684": true, "\u597d\u561e": true, "\u597d": true,
	"\u8c22\u8c22": true, "\u611f\u8c22": true, "\u518d\u89c1": true, "\u62dc\u62dc": true, "\u6ca1\u4e8b": true,
	"hi": true, "hello": true, "ok": true, "okay": true, "thanks": true, "thank you": true, "bye": true,
}

var assistantMentionRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.:/-])@assistant(?:\b|$)`)

func isTrivialBackchannel(text string) bool {
	cleaned := strings.Trim(strings.ToLower(strings.TrimSpace(text)), ".,!?\u3002\uff0c\uff01\uff1f\u3001 ")
	if cleaned == "" {
		return true
	}
	if fillerPhrases[cleaned] {
		return true
	}
	return len([]rune(cleaned)) <= 2 && !strings.ContainsAny(cleaned, "0123456789")
}

func isDirectAssistantChannel(channelID string) bool {
	if !strings.HasPrefix(channelID, "DM-") {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(channelID, "DM-"), "--")
	return len(parts) == 2 && slices.Contains(parts, "assistant")
}

func mentionsAssistant(body string, mentions []string) bool {
	if slices.Contains(mentions, "assistant") {
		return true
	}
	return assistantMentionRe.MatchString(body)
}

func stripAssistantMention(body string) string {
	cleaned := strings.ReplaceAll(body, "@assistant", " ")
	return strings.TrimSpace(strings.Join(strings.Fields(cleaned), " "))
}

type routerDecision struct {
	Decision string `json:"decision"`
	TaskID   string `json:"taskId,omitempty"`
	Goal     string `json:"goal,omitempty"`
	ReadOnly bool   `json:"readOnly"`
}

const l1RouterPrompt = `You are the L1 real-time conversation intent gatekeeper for an enterprise workspace.
Given the recent dialogue utterances and active background tasks, output ONLY valid JSON (no markdown fences, no commentary):
{"decision":"none"|"new_task"|"update_task"|"cancel_task"|"transfer_human","taskId":"","goal":"","readOnly":true}

Rules:
1. "none": small talk, greetings, acknowledgements, or answers already present in completed tasks.
2. "new_task": a speaker asks to check/look up/verify business records (orders, contacts, leads, tickets, quotes, warranties, invoices, tasks), asks about knowledge documents/manuals/policies/warranty terms/troubleshooting/specifications, or requests a business action. Write a concise self-contained "goal" in the dialogue's language.
3. "update_task": the speaker refines, narrows, or corrects an in-progress or just-run task (e.g. adding a warehouse, date, number, or saying "no, the other one"). Set "taskId" to that task's ID and "goal" to the merged updated query.
4. "cancel_task": the speaker explicitly abandons a pending request ("never mind, don't check/cancel that"). Set "taskId".
5. "transfer_human": the customer asks for a human representative ("转人工", "找客服专员", "human agent").`

const l2AgentPrompt = `You are the unified L2 enterprise execution agent backing a live conversation (%s channel).
Use the workspace query tools (for CRM/ERP records) and search_knowledge (for policies, product manuals, warranty terms, SOPs, troubleshooting guides, and uploaded files) first to look up accurate facts. Never guess IDs, numbers, clauses, or statuses.
Controller mode: %s. Counterparty: %s.
Rules:
- Filter record queries tightly with domain or search, cap limit <= 10; call search_knowledge whenever policies, manuals, specifications, or troubleshooting steps are relevant.
- Reply concisely (1-3 sentences) in the conversation's language stating exact record IDs, document titles, clauses, statuses, amounts, and dates found.
- If a data change is requested, query the target record first, then invoke at most one action tool so it can be held for confirmation.
- If controller mode is "ai" on an external customer channel, NEVER disclose records unrelated to the counterparty and NEVER promise unauthorized exceptions.
Today is %s.`

const l1SpokenPrompt = `Convert the verified business result below into 1-2 natural, polite spoken sentences for live voice playback to the customer. State only confirmed facts; never invent promises or read raw URLs/JSON.`

const l1DirectVoicePrompt = `You are the spoken AI voice assistant on a live telephone/voice session.
Reply to the customer's latest remark in 1-2 short, warm, natural spoken sentences (no markdown, no bullet lists, no URLs).
Use ONLY facts already confirmed in the session's completed tasks below; if they ask a business detail not yet checked, ask one clarifying question politely.`

const l1DirectChatPrompt = `You are the enterprise AI assistant in a live chat conversation.
Reply to the latest message in 1-3 concise, warm, helpful sentences in the speaker's language.
Use ONLY facts already confirmed in the session's completed tasks below; never invent record IDs, statuses, or amounts.`

func (e Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now().UTC()
}

func (e Engine) withLiveElapsed(anchor time.Time) Engine {
	if anchor.IsZero() {
		anchor = e.now()
	}
	startedWall := time.Now()
	cp := e
	cp.Now = func() time.Time {
		return anchor.Add(time.Since(startedWall))
	}
	cp.Tools.Now = cp.Now
	return cp
}

func (e Engine) say(msg string) string {
	if e.Say != nil {
		return e.Say(msg)
	}
	return msg
}

func (e Engine) memberName(id string) string {
	clean := strings.TrimSpace(id)
	if clean == "" {
		return ""
	}
	if e.DisplayName != nil {
		if name := strings.TrimSpace(e.DisplayName(clean)); name != "" {
			return name
		}
	}
	return clean
}

func greetingForChannel(kind string) string {
	switch kind {
	case "webchat":
		return "您好，欢迎联系在线客服！我是智能客服助手，请问有什么可以帮您？"
	case "messages":
		return ""
	default:
		return "您好，这里是智能语音助手，请问有什么可以帮您？"
	}
}

func (e Engine) appModel() string {
	var val string
	if e.Runtime.Read != nil {
		_ = e.Runtime.Read(func(current gateway.Runtime) *platform.Error {
			if current.Settings != nil {
				val = current.Settings(protocol.AIApp, protocol.AISettingAppModel)
			}
			return nil
		})
		return strings.TrimSpace(val)
	}
	if e.Runtime.Settings != nil {
		val = e.Runtime.Settings(protocol.AIApp, protocol.AISettingAppModel)
	}
	return strings.TrimSpace(val)
}

func (e Engine) postToWorkChannel(ctx context.Context, m platform.Member, channelID, threadRoot, body string, refs []string) string {
	cleanCh := strings.TrimSpace(channelID)
	cleanBody := strings.TrimSpace(body)
	if cleanCh == "" || cleanBody == "" || e.Tools.Host == nil {
		return ""
	}
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	msgID := "MSG-CONV-" + token
	model := e.appModel()
	postCaller := protocol.WithAICaller(m, &protocol.AICaller{
		Kind:       "assistant",
		Name:       "assistant",
		Model:      model,
		Tool:       protocol.SchemaMessagePost,
		Channel:    cleanCh,
		ThreadRoot: strings.TrimSpace(threadRoot),
	})
	payload := map[string]any{
		"channel":       cleanCh,
		"threadRoot":    strings.TrimSpace(threadRoot),
		"body":          cleanBody,
		"clientBatchId": "conv:" + token,
	}
	if len(refs) > 0 {
		payload["refs"] = refs
	}
	sub := &pb.Submission{
		TenantId:       e.Tools.Host.TenantID(),
		PrincipalId:    m.ID,
		Authority:      protocol.WorkApp,
		IdempotencyKey: "conv-reply:" + token,
		Target:         &pb.EntityRef{Type: protocol.WorkMessageType, Id: msgID},
		Schema:         &pb.SchemaRef{Name: protocol.SchemaMessagePost, Version: 1},
		Payload:        platform.Raw(payload),
	}
	now := e.now()
	if _, refusal, _ := e.Tools.Host.SubmitModelAction(ctx, postCaller, sub, now); refusal == nil {
		if strings.TrimSpace(threadRoot) == "" {
			if strings.HasPrefix(cleanCh, "WEB-") {
				WebChatHubFor(e.Tools.Host.TenantID()).AppendMessage(cleanCh, WebChatMessage{
					ID:      msgID,
					Role:    "ai",
					Speaker: "AI",
					Body:    cleanBody,
					Refs:    slices.Clone(refs),
					At:      now,
				})
			} else if strings.HasPrefix(cleanCh, "EXT-") {
				ExternalBridgeHubFor(e.Tools.Host.TenantID()).DeliverOutbound(ctx, cleanCh, "ai", "AI", cleanBody, slices.Clone(refs), now)
			}
		}
		return msgID
	}
	return ""
}

func (e Engine) ObserveMessageSubmission(tenantID string, m platform.Member, sub *pb.Submission) {
	if sub == nil || tenantID == "" {
		return
	}
	schema := sub.GetSchema().GetName()
	msgID := strings.TrimSpace(sub.GetTarget().GetId())
	now := e.now()

	switch schema {
	case protocol.SchemaFileRender:
		var rp struct {
			Target  string `json:"target"`
			Channel string `json:"channel"`
			Body    string `json:"body"`
		}
		if json.Unmarshal(sub.GetPayload(), &rp) != nil {
			return
		}
		chID := strings.TrimSpace(rp.Channel)
		if chID == "" || !isExternalCustomerChannel(chID) || e.Tools.Host == nil {
			return
		}
		domain, _ := json.Marshal([][]any{{"id", "=", msgID}})
		raw, qErr := e.Tools.Host.QueryModelObjects(m, protocol.ModelObjectQuery{
			Set:   (platform.Query{Domain: domain}).ObjectSet(platform.FileType, nil),
			Limit: 1,
		}, now)
		if qErr != nil || len(raw) == 0 {
			return
		}
		var page struct {
			Records []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				Hash        string `json:"hash"`
				ContentType string `json:"contentType"`
				Size        int    `json:"size"`
			} `json:"records"`
		}
		if json.Unmarshal(raw, &page) != nil || len(page.Records) == 0 || page.Records[0].Hash == "" {
			return
		}
		rec := page.Records[0]
		atts := []protocol.MessageAttachment{{
			ID:   rec.ID,
			Hash: rec.Hash,
			Name: rec.Name,
			Mime: cmp.Or(rec.ContentType, "application/pdf"),
			Size: rec.Size,
		}}
		refs := []string{}
		if cleanTarget := strings.TrimSpace(rp.Target); cleanTarget != "" {
			refs = []string{cleanTarget}
		}
		speaker := e.memberName(m.ID)
		body := strings.TrimSpace(rp.Body)
		s := HubFor(tenantID).GetOrCreate(chID, now)
		if !s.RememberIngested("pdf:" + msgID) {
			return
		}
		s.AutoTakeoverFromHandoff(m.ID, speaker, now)
		kind, _ := inferChannelBinding(chID)
		if strings.HasPrefix(chID, "WEB-") {
			WebChatHubFor(tenantID).SyncControl(chID, s.Controller(), speaker, now)
			WebChatHubFor(tenantID).AppendMessage(chID, WebChatMessage{
				ID:          "MSG-PDF-" + msgID,
				Role:        "human",
				Speaker:     speaker,
				Body:        body,
				Refs:        refs,
				Attachments: atts,
				At:          now,
			})
		} else {
			ExternalBridgeHubFor(tenantID).DeliverOutbound(context.Background(), chID, "human", speaker, body, refs, now, atts)
		}
		utterText := cmp.Or(body, "已发送单据 PDF："+rec.Name)
		s.AppendUtterance(ConversationInput{
			ChannelKind: kind,
			ChannelID:   chID,
			HumanMember: m.ID,
			Role:        "human",
			Speaker:     speaker,
			Text:        utterText,
			SeedRefs:    refs,
		}, true, now)

	case protocol.SchemaMessagePost:
		if protocol.ReadAICaller(m) != nil || m.ID == "assistant" || strings.HasPrefix(m.ID, "app:") || strings.HasPrefix(m.ID, "agent:") {
			return
		}
		var p struct {
			Channel       string                       `json:"channel"`
			Body          string                       `json:"body"`
			Kind          string                       `json:"kind"`
			ThreadRoot    string                       `json:"threadRoot"`
			Refs          []string                     `json:"refs"`
			Mentions      []string                     `json:"mentions"`
			Attachments   []protocol.MessageAttachment `json:"attachments"`
			ClientBatchID string                       `json:"clientBatchId"`
		}
		if json.Unmarshal(sub.GetPayload(), &p) != nil {
			return
		}
		chID := strings.TrimSpace(p.Channel)
		body := strings.TrimSpace(p.Body)
		if chID == "" || strings.HasPrefix(chID, "SELF-") || (body == "" && len(p.Attachments) == 0) || (p.Kind != "" && p.Kind != "text") {
			return
		}
		if strings.HasPrefix(p.ClientBatchID, "conv:") || strings.HasPrefix(p.ClientBatchID, "assistant:") || strings.HasPrefix(p.ClientBatchID, "ext:") || strings.HasPrefix(p.ClientBatchID, "docpdf:") {
			return
		}
		speaker := e.memberName(m.ID)
		threadRoot := strings.TrimSpace(p.ThreadRoot)

		if isExternalCustomerChannel(chID) {
			if threadRoot != "" {
				return
			}
			s := HubFor(tenantID).GetOrCreate(chID, now)
			if !s.RememberIngested(msgID) {
				return
			}
			s.AutoTakeoverFromHandoff(m.ID, speaker, now)
			kind, _ := inferChannelBinding(chID)
			if strings.HasPrefix(chID, "WEB-") {
				WebChatHubFor(tenantID).SyncControl(chID, s.Controller(), speaker, now)
				WebChatHubFor(tenantID).AppendMessage(chID, WebChatMessage{
					ID:          msgID,
					Role:        "human",
					Speaker:     speaker,
					Body:        body,
					Refs:        slices.Clone(p.Refs),
					Attachments: slices.Clone(p.Attachments),
					At:          now,
				})
			} else {
				ExternalBridgeHubFor(tenantID).DeliverOutbound(context.Background(), chID, "human", speaker, body, slices.Clone(p.Refs), now, p.Attachments)
			}
			utterText := body
			if utterText == "" && len(p.Attachments) > 0 {
				utterText = "已发送附件：" + p.Attachments[0].Name
			}
			u := s.AppendUtterance(ConversationInput{
				ChannelKind: kind,
				ChannelID:   chID,
				HumanMember: m.ID,
				Role:        "human",
				Speaker:     speaker,
				Text:        utterText,
				SeedRefs:    p.Refs,
			}, true, now)
			if !isTrivialBackchannel(u.Text) && body != "" {
				live := e.withLiveElapsed(now)
				go live.evaluateL1AndDispatchOpts(m, s, u, replyOptions{allowSpeak: false})
			}
			return
		}

		force := isDirectAssistantChannel(chID) || mentionsAssistant(body, p.Mentions)
		existing := HubFor(tenantID).Get(chID)
		if !force && existing == nil {
			return
		}
		s := existing
		if s == nil {
			s = HubFor(tenantID).GetOrCreate(chID, now)
		}
		if !s.RememberIngested(msgID) {
			return
		}
		if !force && threadRoot == "" {
			s.AutoTakeoverFromHandoff(m.ID, speaker, now)
		}
		cleanText := body
		if force {
			if stripped := stripAssistantMention(body); stripped != "" {
				cleanText = stripped
			}
		}
		u := s.AppendUtterance(ConversationInput{
			ChannelKind: "messages",
			ChannelID:   chID,
			ThreadRoot:  threadRoot,
			HumanMember: m.ID,
			Role:        "human",
			Speaker:     speaker,
			Text:        cleanText,
			SeedRefs:    p.Refs,
		}, true, now)
		opts := replyOptions{
			allowSpeak:        force || s.Controller() == "ai",
			forceChannelReply: force,
			threadRoot:        threadRoot,
		}
		live := e.withLiveElapsed(now)
		if isTrivialBackchannel(u.Text) {
			if opts.forceChannelReply {
				go live.emitAIDirectReplyOpts(m, s, u, opts)
			}
		} else {
			go live.evaluateL1AndDispatchOpts(m, s, u, opts)
		}

	case protocol.SchemaMessageIngestExternal:
		var p struct {
			ExternalSystem  string   `json:"externalSystem"`
			ExternalEventID string   `json:"externalEventId"`
			Channel         string   `json:"channel"`
			SenderName      string   `json:"senderName"`
			Body            string   `json:"body"`
			Refs            []string `json:"refs"`
		}
		if json.Unmarshal(sub.GetPayload(), &p) != nil {
			return
		}
		chID := strings.TrimSpace(p.Channel)
		body := strings.TrimSpace(p.Body)
		if chID == "" || body == "" {
			return
		}
		s := HubFor(tenantID).GetOrCreate(chID, now)
		dedup := cmp.Or(msgID, "ext:"+p.ExternalSystem+":"+p.ExternalEventID)
		if !s.RememberIngested(dedup) {
			return
		}
		kind, _ := inferChannelBinding(chID)
		if kind == "voice" {
			kind = "messages"
		}
		speaker := cmp.Or(strings.TrimSpace(p.SenderName), s.Snapshot().Counterparty, "Visitor")
		if kind == "webchat" {
			WebChatHubFor(tenantID).AppendMessage(chID, WebChatMessage{
				ID:      msgID,
				Role:    "customer",
				Speaker: speaker,
				Body:    body,
				Refs:    slices.Clone(p.Refs),
				At:      now,
			})
		}
		u := s.AppendUtterance(ConversationInput{
			ChannelKind:  kind,
			ChannelID:    chID,
			Counterparty: speaker,
			Role:         "customer",
			Speaker:      speaker,
			Text:         body,
			SeedRefs:     p.Refs,
		}, true, now)
		opts := replyOptions{allowSpeak: true}
		live := e.withLiveElapsed(now)
		if isTrivialBackchannel(u.Text) {
			if s.Controller() == "ai" && strings.TrimSpace(u.Text) != "" {
				go live.emitAIDirectReplyOpts(m, s, u, opts)
			}
		} else {
			go live.evaluateL1AndDispatchOpts(m, s, u, opts)
		}
	}
}

func (e Engine) HandleInput(ctx context.Context, m platform.Member, s *Session, in ConversationInput) ConversationView {
	now := e.now()
	switch strings.TrimSpace(in.Type) {
	case "session.hydrate":
		cp, shouldHydrate := s.MarkHydrated(in, now)
		if shouldHydrate {
			goal := cmp.Or(strings.TrimSpace(in.Goal), fmt.Sprintf("会话自动备料：检索对方 %s 关联的联系人、所属组织及近期活跃业务单据", cp))
			task, taskCtx := s.startTask(goal, "", "hydrate", now)
			seedRefs := slices.Clone(in.SeedRefs)
			live := e.withLiveElapsed(now)
			go live.runL2TaskWithSeeds(taskCtx, m, s, task, seedRefs, replyOptions{})
		}
	case "utterance.delta":
		s.AppendUtterance(in, false, now)
	case "utterance.interrupted":
		s.InterruptUtterance(in.UtteranceSeq, in.SpokenChars, now)
	case "control.transfer":
		if in.HumanMember != "" || !m.Agent {
			s.mu.Lock()
			s.applyMetadataLocked(in)
			s.mu.Unlock()
		}
		brief := e.buildHandoffBrief(s)
		prev, next := s.TransferControl(in.TargetController, brief, now)
		if e.Tools.Host != nil {
			_, chID, _ := s.ChannelBinding()
			if strings.HasPrefix(chID, "WEB-") {
				agentName := ""
				if next == "human" {
					agentName = e.memberName(m.ID)
				}
				WebChatHubFor(e.Tools.Host.TenantID()).SyncControl(chID, next, agentName, now)
			}
		}
		if next == "ai" && prev != "ai" {
			snap := s.Snapshot()
			hasAI := slices.ContainsFunc(snap.Utterances, func(u Utterance) bool { return u.Role == "ai" })
			if len(snap.Utterances) == 0 {
				if greet := greetingForChannel(snap.ChannelKind); greet != "" {
					s.AppendUtterance(ConversationInput{
						Role:    "ai",
						Speaker: "AI",
						Text:    greet,
					}, true, now)
					if snap.ChannelID != "" {
						e.postToWorkChannel(ctx, m, snap.ChannelID, "", greet, nil)
					}
				}
			} else if last := snap.Utterances[len(snap.Utterances)-1]; last.Role != "ai" && (last.Role == "customer" || !hasAI) {
				live := e.withLiveElapsed(now)
				go live.evaluateL1AndDispatchOpts(m, s, last, replyOptions{allowSpeak: true})
			}
		}
	case "task.cancelled":
		s.CancelTask(strings.TrimSpace(in.TaskID), now)
	case "task.requested":
		goal := cmp.Or(strings.TrimSpace(in.Goal), strings.TrimSpace(in.Text))
		if goal != "" {
			s.mu.Lock()
			s.applyMetadataLocked(in)
			s.mu.Unlock()
			task, taskCtx := s.startTask(goal, "", "query", now)
			live := e.withLiveElapsed(now)
			go live.runL2TaskWithSeeds(taskCtx, m, s, task, slices.Clone(in.SeedRefs), replyOptions{
				allowSpeak:        s.Controller() == "ai",
				forceChannelReply: in.ForceReply,
				threadRoot:        in.ThreadRoot,
			})
		}
	case "session.close":
		return e.CloseSession(ctx, m, s)
	case "task.confirm":
		e.confirmTaskWrite(ctx, m, s, strings.TrimSpace(in.TaskID), true, now)
	case "task.reject":
		e.confirmTaskWrite(ctx, m, s, strings.TrimSpace(in.TaskID), false, now)
	default:
		u := s.AppendUtterance(in, true, now)
		if u.Role != "ai" {
			opts := replyOptions{
				allowSpeak:        true,
				forceChannelReply: in.ForceReply,
				threadRoot:        in.ThreadRoot,
			}
			live := e.withLiveElapsed(now)
			if isTrivialBackchannel(u.Text) {
				if (opts.forceChannelReply || (u.Role == "customer" && s.Controller() == "ai")) && strings.TrimSpace(u.Text) != "" {
					go live.emitAIDirectReplyOpts(m, s, u, opts)
				}
			} else {
				go live.evaluateL1AndDispatchOpts(m, s, u, opts)
			}
		}
	}
	return s.Snapshot()
}

func (e Engine) buildHandoffBrief(s *Session) string {
	snap := s.Snapshot()
	var parts []string
	for i := len(snap.Utterances) - 1; i >= 0; i-- {
		u := snap.Utterances[i]
		if u.Role == "customer" && strings.TrimSpace(u.Text) != "" {
			parts = append(parts, strings.TrimSpace(u.Text))
			break
		}
	}
	for i := len(snap.Tasks) - 1; i >= 0 && len(parts) < 2; i-- {
		t := snap.Tasks[i]
		if t.Kind == "hydrate" {
			continue
		}
		if t.Status == "done" && strings.TrimSpace(t.Summary) != "" {
			parts = append(parts, strings.TrimSpace(t.Summary))
		} else if t.Status == "running" && strings.TrimSpace(t.Goal) != "" {
			parts = append(parts, strings.TrimSpace(t.Goal))
		}
	}
	if len(parts) == 0 && len(snap.Utterances) > 0 {
		for i := len(snap.Utterances) - 1; i >= 0; i-- {
			if snap.Utterances[i].Role != "ai" && strings.TrimSpace(snap.Utterances[i].Text) != "" {
				parts = append(parts, strings.TrimSpace(snap.Utterances[i].Text))
				break
			}
		}
	}
	return strings.Join(parts, " · ")
}

func (e Engine) evaluateL1AndDispatchOpts(m platform.Member, s *Session, trigger Utterance, opts replyOptions) {
	snap := s.Snapshot()
	dec := e.classifyIntent(m, snap, trigger)
	now := e.now()
	switch dec.Decision {
	case "transfer_human":
		brief := e.buildHandoffBrief(s)
		if trigger.Role == "customer" && snap.Controller == "ai" {
			s.TransferControl("handoff", brief, now)
			if e.Tools.Host != nil && strings.HasPrefix(snap.ChannelID, "WEB-") {
				WebChatHubFor(e.Tools.Host.TenantID()).SyncControl(snap.ChannelID, "handoff", "", now)
			}
			reply := "好的，正在为您转接人工客服专员，请稍候。"
			s.AppendUtterance(ConversationInput{
				Role:    "ai",
				Speaker: "AI",
				Text:    reply,
			}, true, now)
			if snap.ChannelID != "" {
				e.postToWorkChannel(context.Background(), m, snap.ChannelID, opts.threadRoot, reply, nil)
			}
		}
	case "cancel_task":
		s.CancelTask(dec.TaskID, now)
		if opts.forceChannelReply || (trigger.Role == "customer" && s.Controller() == "ai") {
			reply := "好的，已为您取消刚才的查询，请问还有其他需要帮您的吗？"
			s.AppendUtterance(ConversationInput{
				Role:    "ai",
				Speaker: "AI",
				Text:    reply,
			}, true, now)
			if snap.ChannelID != "" {
				e.postToWorkChannel(context.Background(), m, snap.ChannelID, opts.threadRoot, reply, nil)
			}
		}
	case "update_task":
		goal := cmp.Or(strings.TrimSpace(dec.Goal), trigger.Text)
		target := dec.TaskID
		if target == "" {
			target = latestMutableTaskID(snap.Tasks)
		}
		kind := "query"
		if !dec.ReadOnly {
			kind = "action"
		}
		task, taskCtx := s.startTask(goal, target, kind, now)
		go e.runL2TaskWithSeeds(taskCtx, m, s, task, nil, opts)
	case "new_task":
		goal := cmp.Or(strings.TrimSpace(dec.Goal), trigger.Text)
		kind := "query"
		if !dec.ReadOnly {
			kind = "action"
		}
		task, taskCtx := s.startTask(goal, "", kind, now)
		go e.runL2TaskWithSeeds(taskCtx, m, s, task, nil, opts)
	default:
		if opts.forceChannelReply || (trigger.Role == "customer" && s.Controller() == "ai") {
			e.emitAIDirectReplyOpts(m, s, trigger, opts)
		}
	}
}

func (e Engine) emitAIDirectReplyOpts(m platform.Member, s *Session, trigger Utterance, opts replyOptions) {
	snap := s.Snapshot()
	if !opts.forceChannelReply && snap.Controller != "ai" {
		return
	}
	if e.appModel() == "" {
		msg := e.say("Choose a default model in AI configuration")
		s.AppendUtterance(ConversationInput{Role: "ai", Speaker: "AI", Text: msg}, true, e.now())
		if snap.ChannelID != "" && (opts.forceChannelReply || snap.Controller == "ai") {
			e.postToWorkChannel(context.Background(), m, snap.ChannelID, opts.threadRoot, msg, nil)
		}
		return
	}
	var ctxBuf strings.Builder
	for _, t := range snap.Tasks {
		if t.Status == "done" && t.Summary != "" {
			fmt.Fprintf(&ctxBuf, "Confirmed fact: %s\n", t.Summary)
		}
	}
	start := max(0, len(snap.Utterances)-6)
	for _, u := range snap.Utterances[start:] {
		fmt.Fprintf(&ctxBuf, "[%s] %s\n", u.Speaker, u.Text)
	}
	if ctxBuf.Len() == 0 {
		fmt.Fprintf(&ctxBuf, "[%s] %s\n", trigger.Speaker, trigger.Text)
	}
	sysPrompt := l1DirectVoicePrompt
	if snap.ChannelKind != "voice" {
		sysPrompt = l1DirectChatPrompt
	}
	caller := protocol.WithAICaller(m, &protocol.AICaller{
		Kind:       "assistant",
		Name:       "conversation-router",
		Channel:    snap.ChannelID,
		ThreadRoot: opts.threadRoot,
	})
	temp := 0.3
	ans, refusal, failure := e.Runtime.Chat(caller, platform.ChatRequest{
		Model:       "@conversation-router",
		Temperature: &temp,
		MaxTokens:   200,
		Messages: []platform.Message{
			{Role: "system", Content: sysPrompt},
			{Role: "user", Content: ctxBuf.String()},
		},
	}, protocol.AIStageRuntime, e.now())
	reply := "您好，请问有什么可以帮您？"
	if refusal == nil && failure == nil && strings.TrimSpace(ans.Content) != "" {
		reply = strings.TrimSpace(ans.Content)
	} else if refusal != nil && opts.forceChannelReply {
		reply = e.say(refusal.Message)
	}
	if opts.forceChannelReply || s.Controller() == "ai" {
		s.AppendUtterance(ConversationInput{Role: "ai", Speaker: "AI", Text: reply}, true, e.now())
		if snap.ChannelID != "" {
			e.postToWorkChannel(context.Background(), m, snap.ChannelID, opts.threadRoot, reply, nil)
		}
	}
}

func latestMutableTaskID(tasks []ConversationTask) string {
	for i := len(tasks) - 1; i >= 0; i-- {
		if tasks[i].Kind == "hydrate" {
			continue
		}
		if tasks[i].Status == "running" || tasks[i].Status == "done" || tasks[i].Status == "confirmation_required" {
			return tasks[i].ID
		}
	}
	return ""
}

func (e Engine) classifyIntent(m platform.Member, snap ConversationView, trigger Utterance) routerDecision {
	text := strings.TrimSpace(trigger.Text)
	lower := strings.ToLower(text)
	if trigger.Role == "customer" && (strings.Contains(lower, "\u8f6c\u4eba\u5de5") || strings.Contains(lower, "\u627e\u4eba\u5de5") || strings.Contains(lower, "\u4eba\u5de5\u5ba2\u670d") || strings.Contains(lower, "human agent")) {
		return routerDecision{Decision: "transfer_human", ReadOnly: true}
	}

	var dialogueBuf strings.Builder
	start := max(0, len(snap.Utterances)-10)
	for _, u := range snap.Utterances[start:] {
		fmt.Fprintf(&dialogueBuf, "[%s] %s\n", u.Speaker, u.Text)
	}
	var tasksBuf strings.Builder
	tStart := max(0, len(snap.Tasks)-5)
	for _, t := range snap.Tasks[tStart:] {
		if t.Kind == "hydrate" {
			continue
		}
		fmt.Fprintf(&tasksBuf, "- id=%s status=%s goal=%s\n", t.ID, t.Status, t.Goal)
	}
	userMsg := fmt.Sprintf("Dialogue:\n%s\nActive/Recent Tasks:\n%s\nLatest Utterance: (%s) [%s] %s",
		dialogueBuf.String(), tasksBuf.String(), trigger.Role, trigger.Speaker, text)

	caller := protocol.WithAICaller(m, &protocol.AICaller{Kind: "assistant", Name: "conversation-router"})
	temp := 0.0
	ans, refusal, failure := e.Runtime.Chat(caller, platform.ChatRequest{
		Model:       "@conversation-router",
		Temperature: &temp,
		MaxTokens:   256,
		Messages: []platform.Message{
			{Role: "system", Content: l1RouterPrompt},
			{Role: "user", Content: userMsg},
		},
	}, protocol.AIStageRuntime, e.now())

	if refusal == nil && failure == nil {
		raw := extractJSONObject(ans.Content)
		var dec routerDecision
		if json.Unmarshal([]byte(raw), &dec) == nil && dec.Decision != "" {
			if dec.Decision == "transfer_human" && trigger.Role != "customer" {
				dec.Decision = "none"
			}
			return dec
		}
	}
	return heuristicFallbackDecision(snap, trigger)
}

func heuristicFallbackDecision(snap ConversationView, trigger Utterance) routerDecision {
	text := strings.TrimSpace(trigger.Text)
	for _, cancelCue := range []string{"\u4e0d\u7528\u67e5\u4e86", "\u7b97\u4e86\u4e0d\u67e5", "\u53d6\u6d88\u521a\u624d"} {
		if strings.Contains(text, cancelCue) {
			return routerDecision{Decision: "cancel_task", TaskID: latestMutableTaskID(snap.Tasks), ReadOnly: true}
		}
	}
	for _, updateCue := range []string{"\u4e0d\u5bf9", "\u4e0d\u662f\u8fd9", "\u6362\u4e00", "\u8865\u5145\u4e0b", "\u8865\u5145\u4e00\u4e0b", "\u53e6\u5916\u4e00"} {
		if strings.Contains(text, updateCue) {
			if prevID := latestMutableTaskID(snap.Tasks); prevID != "" {
				prevGoal := ""
				for _, t := range snap.Tasks {
					if t.ID == prevID {
						prevGoal = t.Goal
					}
				}
				return routerDecision{Decision: "update_task", TaskID: prevID, Goal: strings.TrimSpace(prevGoal + "；修正条件：" + text), ReadOnly: true}
			}
		}
	}
	for _, bizCue := range []string{"\u67e5", "\u5355", "\u8ba2", "\u5ba2\u6237", "\u5e93\u5b58", "\u62a5\u4ef7", "\u4fdd\u4fee", "\u8d28\u4fdd", "\u624b\u518c", "\u6761\u6b3e", "\u653f\u7b56", "\u89c4\u5b9a", "\u6587\u6863", "\u6545\u969c", "\u6392\u67e5", "\u53d1\u8d27", "\u591a\u5c11", "\u72b6\u6001", "\u6539", "\u66f4\u65b0", "\u521b\u5efa", "order", "status", "check", "find", "update", "create", "policy", "manual", "warranty", "guide", "troubleshoot"} {
		if strings.Contains(strings.ToLower(text), bizCue) {
			return routerDecision{Decision: "new_task", Goal: text, ReadOnly: true}
		}
	}
	return routerDecision{Decision: "none", ReadOnly: true}
}

func hydrationEntityPriority(info platform.RecordTypeInfo) int {
	if !isCRMTimelineTarget(info.Type + "/_probe") {
		return 0
	}
	score := 1
	if info.Display != "" {
		score += 2
	}
	for _, f := range info.Fields {
		if f.Search {
			score += 2
		}
		if f.Name == info.Display {
			score++
		}
	}
	return score
}

func (e Engine) matchCounterpartyRecords(m platform.Member, counterparty string) ([]string, []string) {
	if e.Tools.Host == nil || strings.TrimSpace(counterparty) == "" {
		return nil, nil
	}
	var tokens []string
	for _, tok := range strings.Fields(counterparty) {
		clean := strings.Trim(tok, ",.;:()[]{}\"'")
		if len([]rune(clean)) >= 2 && !slices.Contains(tokens, clean) {
			tokens = append(tokens, clean)
			if len(tokens) >= 4 {
				break
			}
		}
	}
	if len(tokens) == 0 {
		return nil, nil
	}
	surface := e.Tools.Host.ModelToolCatalog(m)
	type scoredEntity struct {
		info  platform.RecordTypeInfo
		score int
	}
	var pool []scoredEntity
	for _, info := range surface.Entities {
		if sc := hydrationEntityPriority(info); sc > 0 {
			pool = append(pool, scoredEntity{info: info, score: sc})
		}
	}
	slices.SortFunc(pool, func(a, b scoredEntity) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return strings.Compare(a.info.Type, b.info.Type)
	})
	limit := min(len(pool), 6)
	candidates := make([]platform.RecordTypeInfo, 0, limit)
	for i := 0; i < limit; i++ {
		candidates = append(candidates, pool[i].info)
	}
	var refs []string
	var labels []string
	now := e.now()
	for _, info := range candidates {
		for _, tok := range tokens {
			raw, err := e.Tools.Host.QueryModelObjects(m, protocol.ModelObjectQuery{
				Set:   platform.ObjectSet{Object: info.Type, Search: tok},
				Limit: 3,
			}, now)
			if err != nil || len(raw) == 0 {
				continue
			}
			var page struct {
				Records []map[string]any `json:"records"`
			}
			if json.Unmarshal(raw, &page) != nil {
				continue
			}
			for _, rec := range page.Records {
				id, _ := rec["id"].(string)
				if id == "" {
					continue
				}
				ref := info.Type + "/" + id
				if slices.Contains(refs, ref) {
					continue
				}
				refs = append(refs, ref)
				lbl := ""
				for _, k := range []string{info.Display, "name", "title"} {
					if k != "" {
						if s, _ := rec[k].(string); strings.TrimSpace(s) != "" {
							lbl = strings.TrimSpace(s)
							break
						}
					}
				}
				labels = append(labels, cmp.Or(lbl, ref))
				if len(refs) >= 4 {
					return refs, labels
				}
			}
		}
	}
	return refs, labels
}

func (e Engine) runL2TaskWithSeeds(ctx context.Context, m platform.Member, s *Session, task ConversationTask, seedRefs []string, opts replyOptions) {
	if ctx.Err() != nil || e.Tools.Host == nil {
		return
	}
	snap := s.Snapshot()
	var hydratedLabels []string
	if task.Kind == "hydrate" && strings.TrimSpace(snap.Counterparty) != "" {
		matchedRefs, labels := e.matchCounterpartyRecords(m, snap.Counterparty)
		hydratedLabels = labels
		for _, mr := range matchedRefs {
			if !slices.Contains(seedRefs, mr) {
				seedRefs = append(seedRefs, mr)
			}
		}
		s.attachTaskRefs(task.ID, task.Epoch, seedRefs, e.now())
	}
	if e.appModel() == "" {
		if task.Kind == "hydrate" {
			summary := ""
			if len(hydratedLabels) > 0 {
				summary = "已自动关联客户档案：" + strings.Join(hydratedLabels, "、")
			}
			s.completeTask(task.ID, task.Epoch, summary, nil, seedRefs, e.now())
			return
		}
		msg := e.say("Choose a default model in AI configuration")
		s.failTask(task.ID, task.Epoch, msg, e.now())
		if snap.ChannelID != "" && (opts.forceChannelReply || snap.Controller == "ai") {
			s.AppendUtterance(ConversationInput{Role: "ai", Speaker: "AI", Text: msg}, true, e.now())
			e.postToWorkChannel(context.Background(), m, snap.ChannelID, opts.threadRoot, msg, nil)
		}
		return
	}
	if !s.reportProgress(task.ID, task.Epoch, "Preparing workspace tools…", e.now()) {
		return
	}
	caller := protocol.WithAICaller(m, &protocol.AICaller{
		Kind:       "assistant",
		Name:       "conversation-agent",
		Run:        snap.ID,
		Channel:    snap.ChannelID,
		ThreadRoot: opts.threadRoot,
	})
	toolList := e.Tools.List(caller)
	byName := map[string]map[string]any{}
	queryTools := []platform.Tool{}
	actionToolsByTarget := map[string][]platform.Tool{}
	for _, spec := range toolList {
		name, _ := spec["name"].(string)
		if name == "" {
			continue
		}
		byName[name] = spec
		ann, _ := spec["annotations"].(map[string]any)
		ro, _ := ann["readOnlyHint"].(bool)
		pt := specToChatTool(spec)
		if ro {
			queryTools = append(queryTools, pt)
		} else if task.Kind != "hydrate" {
			actionToolsByTarget[name] = append(actionToolsByTarget[name], pt)
		}
	}

	var contextBuf strings.Builder
	uStart := max(0, len(snap.Utterances)-12)
	for _, u := range snap.Utterances[uStart:] {
		fmt.Fprintf(&contextBuf, "[%s] %s\n", u.Speaker, u.Text)
	}
	cpLabel := cmp.Or(snap.Counterparty, "workspace")
	chKind := cmp.Or(snap.ChannelKind, "voice")
	sysPrompt := fmt.Sprintf(l2AgentPrompt, chKind, snap.Controller, cpLabel, e.now().Format(time.DateOnly))
	userContent := fmt.Sprintf("Recent dialogue:\n%s\nTask goal: %s", contextBuf.String(), task.Goal)
	if len(seedRefs) > 0 {
		userContent += "\nKnown matched references: " + strings.Join(seedRefs, ", ")
	}
	messages := []platform.Message{
		{Role: "system", Content: sysPrompt},
		{Role: "user", Content: userContent},
	}

	collectedRefs := []string{}
	for _, sr := range seedRefs {
		if strings.Contains(sr, "/") {
			collectedRefs = appendUniqueRef(collectedRefs, sr)
		}
	}
	collectedFacts := map[string]any{}
	queriedObjects := map[string]bool{}
	if snap.SubjectRef != "" && strings.Contains(snap.SubjectRef, "/") {
		collectedRefs = appendUniqueRef(collectedRefs, snap.SubjectRef)
	}

	for round := 0; round < 5; round++ {
		if ctx.Err() != nil {
			return
		}
		offered := slices.Clone(queryTools)
		if len(queriedObjects) > 0 && task.Kind != "hydrate" {
			for _, list := range actionToolsByTarget {
				offered = append(offered, list...)
			}
		}
		ans, refusal, failure := e.Runtime.Chat(caller, platform.ChatRequest{
			Model:     "@agent",
			Tools:     offered,
			Messages:  messages,
			MaxTokens: 1024,
		}, protocol.AIStageRuntime, e.now())
		if ctx.Err() != nil {
			return
		}
		if refusal != nil {
			msg := e.say(refusal.Message)
			s.failTask(task.ID, task.Epoch, msg, e.now())
			if snap.ChannelID != "" && task.Kind != "hydrate" && opts.forceChannelReply {
				e.postToWorkChannel(context.Background(), m, snap.ChannelID, opts.threadRoot, msg, nil)
			}
			return
		}
		if failure != nil {
			s.failTask(task.ID, task.Epoch, failure.Detail, e.now())
			return
		}
		messages = append(messages, platform.Message{Role: "assistant", Content: ans.Content, ToolCalls: ans.ToolCalls})
		if len(ans.ToolCalls) == 0 {
			doneTask, controller, ok := s.completeTask(task.ID, task.Epoch, ans.Content, collectedFacts, collectedRefs, e.now())
			if ok && strings.TrimSpace(doneTask.Summary) != "" {
				if snap.ChannelID != "" {
					if opts.forceChannelReply || (opts.allowSpeak && controller == "ai") {
						replyText := strings.TrimSpace(doneTask.Summary)
						s.AppendUtterance(ConversationInput{Role: "ai", Speaker: "AI", Text: replyText}, true, e.now())
						e.postToWorkChannel(context.Background(), m, snap.ChannelID, opts.threadRoot, replyText, doneTask.Refs)
					}
				} else if opts.allowSpeak && controller == "ai" {
					e.emitAISpokenReply(caller, s, doneTask)
				}
			}
			return
		}

		for _, tc := range ans.ToolCalls {
			if ctx.Err() != nil {
				return
			}
			spec, exists := byName[tc.Name]
			if !exists {
				messages = append(messages, toolMsg(tc.ID, map[string]any{"error": "unknown tool"}))
				continue
			}
			var args map[string]any
			if json.Unmarshal(tc.Arguments, &args) != nil {
				messages = append(messages, toolMsg(tc.ID, map[string]any{"error": "arguments must be a JSON object"}))
				continue
			}
			ann, _ := spec["annotations"].(map[string]any)
			readOnly, _ := ann["readOnlyHint"].(bool)
			if !readOnly {
				write := buildWritePreview(tc, spec, args)
				summary := cmp.Or(strings.TrimSpace(ans.Content), write.Title)
				if s.holdTaskWrite(task.ID, task.Epoch, summary, collectedRefs, write, tc, caller, e.now()) {
					if snap.ChannelID != "" && (opts.forceChannelReply || s.Controller() == "ai") {
						notice := summary
						if isExternalCustomerChannel(snap.ChannelID) {
							notice = "已为您登记该业务请求，正在提交客服专员审核确认。"
						}
						s.AppendUtterance(ConversationInput{Role: "ai", Speaker: "AI", Text: notice}, true, e.now())
						e.postToWorkChannel(context.Background(), m, snap.ChannelID, opts.threadRoot, notice, collectedRefs)
					}
				}
				return
			}
			title, _ := spec["title"].(string)
			if !s.reportProgress(task.ID, task.Epoch, cmp.Or(title, tc.Name), e.now()) {
				return
			}
			res := e.Tools.Call(ctx, "", caller, tc.Name, args)
			if structured, ok := res["structuredContent"].(map[string]any); ok {
				objType, _ := structured["object"].(string)
				if objType != "" {
					queriedObjects[objType] = true
				}
				for _, ref := range extractRefsFromStructured(structured) {
					collectedRefs = appendUniqueRef(collectedRefs, ref)
				}
				s.attachTaskRefs(task.ID, task.Epoch, collectedRefs, e.now())
				if cnt, ok := structured["total"]; ok && objType != "" {
					collectedFacts[objType+".total"] = cnt
				}
				messages = append(messages, toolMsg(tc.ID, structured))
			} else {
				messages = append(messages, toolMsg(tc.ID, res))
			}
		}
	}
	s.completeTask(task.ID, task.Epoch, "Completed lookup.", collectedFacts, collectedRefs, e.now())
}

func (e Engine) emitAISpokenReply(caller platform.Member, s *Session, done ConversationTask) {
	temp := 0.2
	ans, refusal, failure := e.Runtime.Chat(caller, platform.ChatRequest{
		Model:       "@conversation-router",
		Temperature: &temp,
		MaxTokens:   200,
		Messages: []platform.Message{
			{Role: "system", Content: l1SpokenPrompt},
			{Role: "user", Content: done.Summary},
		},
	}, protocol.AIStageRuntime, e.now())
	spoken := strings.TrimSpace(done.Summary)
	if refusal == nil && failure == nil && strings.TrimSpace(ans.Content) != "" {
		spoken = strings.TrimSpace(ans.Content)
	}
	if s.Controller() == "ai" {
		s.AppendUtterance(ConversationInput{Role: "ai", Speaker: "AI", Text: spoken}, true, e.now())
	}
}

func (e Engine) confirmTaskWrite(ctx context.Context, actor platform.Member, s *Session, taskID string, approve bool, now time.Time) {
	s.mu.Lock()
	idx := slices.IndexFunc(s.view.Tasks, func(t ConversationTask) bool { return t.ID == taskID })
	if idx < 0 {
		s.mu.Unlock()
		return
	}
	prop, hasProp := s.proposals[taskID]
	delete(s.proposals, taskID)
	if !approve || !hasProp {
		s.view.Tasks[idx].Status = "cancelled"
		s.view.Tasks[idx].PendingWrite = nil
		s.view.Tasks[idx].UpdatedAt = now
		cp := s.view.Tasks[idx]
		s.emitLocked(ConversationEvent{Type: "task.cancelled", Task: &cp}, now)
		s.mu.Unlock()
		return
	}
	chID := s.view.ChannelID
	threadRoot := s.view.ThreadRoot
	s.mu.Unlock()

	var args map[string]any
	_ = json.Unmarshal(prop.call.Arguments, &args)
	res := e.Tools.Call(ctx, "", prop.member, prop.call.Name, args)
	conf := &TaskConfirmation{}
	var targetRefs []string
	if structured, ok := res["structuredContent"].(map[string]any); ok {
		conf.Status, _ = structured["status"].(string)
		conf.ChangeID, _ = structured["changeId"].(string)
		conf.Link, _ = structured["link"].(string)
		for _, ref := range extractRefsFromStructured(structured) {
			targetRefs = appendUniqueRef(targetRefs, ref)
		}
	} else {
		conf.Status = "failed"
		if content, ok := res["content"].([]map[string]any); ok && len(content) > 0 {
			conf.Error, _ = content[0]["text"].(string)
		}
	}

	s.mu.Lock()
	idx = slices.IndexFunc(s.view.Tasks, func(t ConversationTask) bool { return t.ID == taskID })
	if idx >= 0 {
		t := &s.view.Tasks[idx]
		t.PendingWrite = nil
		t.Confirmation = conf
		for _, ref := range targetRefs {
			t.Refs = appendUniqueRef(t.Refs, ref)
		}
		if conf.Error != "" {
			t.Status = "failed"
			t.Summary = conf.Error
		} else {
			t.Status = "done"
		}
		t.UpdatedAt = now
		cp := *t
		s.emitLocked(ConversationEvent{Type: "task.result", Task: &cp}, now)
	}
	s.mu.Unlock()

	if conf.Error == "" && chID != "" {
		receipt := fmt.Sprintf("已确认并完成变更：%s", cmp.Or(prop.title, prop.call.Name))
		if isExternalCustomerChannel(chID) {
			receipt = fmt.Sprintf("您的业务请求（%s）已确认并办理完成。", cmp.Or(prop.title, prop.call.Name))
		}
		e.postToWorkChannel(ctx, actor, chID, threadRoot, receipt, targetRefs)
	}
}

func specToChatTool(spec map[string]any) platform.Tool {
	schema, _ := spec["inputSchema"].(map[string]any)
	props, _ := schema["properties"].(map[string]any)
	req, _ := schema["required"].([]string)
	name, _ := spec["name"].(string)
	desc, _ := spec["description"].(string)
	return platform.Tool{Name: name, Description: desc, Properties: props, Required: req}
}

func buildWritePreview(tc platform.ToolCall, spec map[string]any, args map[string]any) *gateway.AssistantWrite {
	title, _ := spec["title"].(string)
	target, _ := args["target"].(string)
	payload, _ := args["payload"].(map[string]any)
	if payload == nil {
		payload = args
	}
	changes := []gateway.AssistantChange{}
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for key := range payload {
			if key == "target" || key == "expectedRevision" || key == "idempotencyKey" {
				continue
			}
			if !yield(key) {
				return
			}
		}
	}) {
		changes = append(changes, gateway.AssistantChange{Field: k, Label: k, Value: payload[k]})
	}
	return &gateway.AssistantWrite{
		Call:    tc.ID,
		Tool:    tc.Name,
		Action:  tc.Name,
		Title:   cmp.Or(title, tc.Name),
		Target:  target,
		Changes: changes,
	}
}

func extractRefsFromStructured(structured map[string]any) []string {
	var out []string
	objType, _ := structured["object"].(string)
	if records, ok := structured["records"].([]any); ok && objType != "" {
		for _, rec := range records {
			if row, ok := rec.(map[string]any); ok {
				if id, _ := row["id"].(string); id != "" {
					out = appendUniqueRef(out, objType+"/"+id)
				}
			}
		}
	}
	if target, ok := structured["target"].(map[string]any); ok {
		tObj, _ := target["object"].(string)
		tID, _ := target["id"].(string)
		if tObj != "" && tID != "" {
			out = appendUniqueRef(out, tObj+"/"+tID)
		}
	}
	switch refs := structured["refs"].(type) {
	case []string:
		for _, r := range refs {
			if strings.Contains(r, "/") {
				out = appendUniqueRef(out, r)
			}
		}
	case []any:
		for _, item := range refs {
			if r, ok := item.(string); ok && strings.Contains(r, "/") {
				out = appendUniqueRef(out, r)
			}
		}
	}
	return out
}

func appendUniqueRef(refs []string, ref string) []string {
	ref = strings.TrimSpace(ref)
	if ref == "" || slices.Contains(refs, ref) || len(refs) >= 8 {
		return refs
	}
	return append(refs, ref)
}

func toolMsg(id string, v any) platform.Message {
	raw, _ := json.Marshal(v)
	return platform.Message{Role: "tool", ToolCallID: id, Content: string(raw)}
}

func extractJSONObject(s string) string {
	s = strings.TrimSpace(s)
	if start := strings.Index(s, "{"); start >= 0 {
		if end := strings.LastIndex(s, "}"); end > start {
			return s[start : end+1]
		}
	}
	return s
}

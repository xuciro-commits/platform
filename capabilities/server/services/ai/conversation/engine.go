package conversation

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/ai/gateway"
	"slices"
	"strings"
	"time"
)

type Engine struct {
	Runtime gateway.Runtime
	Tools   gateway.Tools
	Now     func() time.Time
	Say     func(string) string
}

var fillerPhrases = map[string]bool{
	"\u5582": true, "\u55ef": true, "\u55ef\u55ef": true, "\u54e6": true, "\u554a": true, "\u54ce": true,
	"\u4f60\u597d": true, "\u60a8\u597d": true, "\u597d\u7684": true, "\u597d\u561e": true, "\u597d": true,
	"\u8c22\u8c22": true, "\u611f\u8c22": true, "\u518d\u89c1": true, "\u62dc\u62dc": true, "\u6ca1\u4e8b": true,
	"hi": true, "hello": true, "ok": true, "okay": true, "thanks": true, "thank you": true, "bye": true,
}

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
2. "new_task": a speaker asks to check/look up/verify business records (orders, contacts, leads, tickets, inventory, warranties, invoices) or requests a business action. Write a concise self-contained "goal" in the dialogue's language.
3. "update_task": the speaker refines, narrows, or corrects an in-progress or just-run task (e.g. adding a warehouse, date, number, or saying "no, the other one"). Set "taskId" to that task's ID and "goal" to the merged updated query.
4. "cancel_task": the speaker explicitly abandons a pending request ("never mind, don't check/cancel that"). Set "taskId".
5. "transfer_human": the customer asks for a human representative ("转人工", "找客服专员", "human agent").`

const l2AgentPrompt = `You are the unified L2 enterprise execution agent backing a live conversation.
Use the workspace query tools first to look up accurate facts. Never guess IDs, numbers, or statuses.
Controller mode: %s. Counterparty: %s.
Rules:
- Filter queries tightly with domain or search, cap limit <= 10.
- Reply concisely (1-3 sentences) in the conversation's language stating exact record IDs, statuses, amounts, and dates found.
- If a data change is requested, query the target record first, then invoke at most one action tool so it can be held for confirmation.
- If controller mode is "ai" (speaking directly to an external customer), NEVER disclose records unrelated to the counterparty and NEVER promise unauthorized exceptions.
Today is %s.`

const l1SpokenPrompt = `Convert the verified business result below into 1-2 natural, polite spoken sentences for live voice playback to the customer. State only confirmed facts; never invent promises or read raw URLs/JSON.`

const l1DirectReplyPrompt = `You are the spoken AI voice assistant on a live telephone/voice session.
Reply to the customer's latest remark in 1-2 short, warm, natural spoken sentences (no markdown, no bullet lists, no URLs).
Use ONLY facts already confirmed in the session's completed tasks below; if they ask a business detail not yet checked, ask one clarifying question politely.`

func (e Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now().UTC()
}

func (e Engine) HandleInput(ctx context.Context, m platform.Member, s *Session, in ConversationInput) ConversationView {
	now := e.now()
	switch strings.TrimSpace(in.Type) {
	case "session.hydrate":
		cp, shouldHydrate := s.MarkHydrated(in, now)
		if shouldHydrate {
			goal := cmp.Or(strings.TrimSpace(in.Goal), fmt.Sprintf("来电自动备料：检索号码或对方 %s 关联的联系人、所属组织及近期活跃业务单据", cp))
			task, taskCtx := s.startTask(goal, "", "hydrate", now)
			seedRefs := slices.Clone(in.SeedRefs)
			go e.runL2TaskWithSeeds(taskCtx, m, s, task, seedRefs, false)
		}
	case "utterance.delta":
		s.AppendUtterance(in, false, now)
	case "utterance.interrupted":
		s.InterruptUtterance(in.UtteranceSeq, in.SpokenChars, now)
	case "control.transfer":
		brief := e.buildHandoffBrief(s)
		prev, next := s.TransferControl(in.TargetController, brief, now)
		if next == "ai" && prev != "ai" {
			snap := s.Snapshot()
			hasAI := slices.ContainsFunc(snap.Utterances, func(u Utterance) bool { return u.Role == "ai" })
			if len(snap.Utterances) == 0 {
				s.AppendUtterance(ConversationInput{
					Role:    "ai",
					Speaker: "AI",
					Text:    "您好，这里是智能语音助手，请问有什么可以帮您？",
				}, true, now)
			} else if last := snap.Utterances[len(snap.Utterances)-1]; last.Role == "customer" && !hasAI {
				go e.evaluateL1AndDispatch(m, s, last)
			}
		}
	case "task.cancelled":
		s.CancelTask(strings.TrimSpace(in.TaskID), now)
	case "task.requested":
		goal := cmp.Or(strings.TrimSpace(in.Goal), strings.TrimSpace(in.Text))
		if goal != "" {
			task, taskCtx := s.startTask(goal, "", "query", now)
			go e.runL2TaskWithSeeds(taskCtx, m, s, task, nil, true)
		}
	case "task.confirm":
		e.confirmTaskWrite(ctx, s, strings.TrimSpace(in.TaskID), true, now)
	case "task.reject":
		e.confirmTaskWrite(ctx, s, strings.TrimSpace(in.TaskID), false, now)
	default:
		u := s.AppendUtterance(in, true, now)
		if u.Role != "ai" {
			if isTrivialBackchannel(u.Text) {
				if u.Role == "customer" && s.Controller() == "ai" && strings.TrimSpace(u.Text) != "" {
					go e.emitAIDirectReply(m, s, u)
				}
			} else {
				go e.evaluateL1AndDispatch(m, s, u)
			}
		}
	}
	return s.Snapshot()
}

func (e Engine) buildHandoffBrief(s *Session) string {
	snap := s.Snapshot()
	var parts []string
	if snap.Counterparty != "" {
		parts = append(parts, snap.Counterparty)
	}
	for i := len(snap.Tasks) - 1; i >= 0 && len(parts) < 3; i-- {
		t := snap.Tasks[i]
		if t.Status == "done" && t.Summary != "" {
			parts = append(parts, t.Summary)
		} else if t.Status == "running" {
			parts = append(parts, t.Goal)
		}
	}
	if len(parts) == 0 && len(snap.Utterances) > 0 {
		last := snap.Utterances[len(snap.Utterances)-1]
		parts = append(parts, last.Text)
	}
	return strings.Join(parts, " · ")
}

func (e Engine) evaluateL1AndDispatch(m platform.Member, s *Session, trigger Utterance) {
	snap := s.Snapshot()
	dec := e.classifyIntent(m, snap, trigger)
	now := e.now()
	switch dec.Decision {
	case "transfer_human":
		brief := e.buildHandoffBrief(s)
		if snap.Controller == "ai" {
			s.TransferControl("handoff", brief, now)
			s.AppendUtterance(ConversationInput{
				Role:    "ai",
				Speaker: "AI",
				Text:    "好的，正在为您转接人工客服专员，请稍候。",
			}, true, now)
		}
	case "cancel_task":
		s.CancelTask(dec.TaskID, now)
		if trigger.Role == "customer" && s.Controller() == "ai" {
			s.AppendUtterance(ConversationInput{
				Role:    "ai",
				Speaker: "AI",
				Text:    "好的，已为您取消刚才的查询，请问还有其他需要帮您的吗？",
			}, true, now)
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
		go e.runL2TaskWithSeeds(taskCtx, m, s, task, nil, true)
	case "new_task":
		goal := cmp.Or(strings.TrimSpace(dec.Goal), trigger.Text)
		kind := "query"
		if !dec.ReadOnly {
			kind = "action"
		}
		task, taskCtx := s.startTask(goal, "", kind, now)
		go e.runL2TaskWithSeeds(taskCtx, m, s, task, nil, true)
	default:
		if trigger.Role == "customer" && s.Controller() == "ai" {
			e.emitAIDirectReply(m, s, trigger)
		}
	}
}

func (e Engine) emitAIDirectReply(m platform.Member, s *Session, trigger Utterance) {
	snap := s.Snapshot()
	if snap.Controller != "ai" {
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
	caller := protocol.WithAICaller(m, &protocol.AICaller{Kind: "assistant", Name: "conversation-router"})
	temp := 0.3
	ans, refusal, failure := e.Runtime.Chat(caller, platform.ChatRequest{
		Model:       "@conversation-router",
		Temperature: &temp,
		MaxTokens:   160,
		Messages: []platform.Message{
			{Role: "system", Content: l1DirectReplyPrompt},
			{Role: "user", Content: ctxBuf.String()},
		},
	}, protocol.AIStageRuntime, e.now())
	spoken := "您好，我在听，请讲。"
	if refusal == nil && failure == nil && strings.TrimSpace(ans.Content) != "" {
		spoken = strings.TrimSpace(ans.Content)
	}
	if s.Controller() == "ai" {
		s.AppendUtterance(ConversationInput{Role: "ai", Speaker: "AI", Text: spoken}, true, e.now())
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
	if strings.Contains(lower, "\u8f6c\u4eba\u5de5") || strings.Contains(lower, "\u627e\u4eba\u5de5") || strings.Contains(lower, "human agent") {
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
	userMsg := fmt.Sprintf("Dialogue:\n%s\nActive/Recent Tasks:\n%s\nLatest Utterance: [%s] %s",
		dialogueBuf.String(), tasksBuf.String(), trigger.Speaker, text)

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
	for _, updateCue := range []string{"\u4e0d\u5bf9", "\u4e0d\u662f\u8fd9", "\u6362\u4e00", "\u8865\u5145\u4e00\u4e0b", "\u53e6\u5916\u4e00"} {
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
	for _, bizCue := range []string{"\u67e5", "\u5355", "\u8ba2", "\u5ba2\u6237", "\u5e93\u5b58", "\u62a5\u4ef7", "\u4fdd\u4fee", "\u53d1\u8d27", "\u591a\u5c11", "\u72b6\u6001", "order", "status", "check", "find"} {
		if strings.Contains(strings.ToLower(text), bizCue) {
			return routerDecision{Decision: "new_task", Goal: text, ReadOnly: true}
		}
	}
	return routerDecision{Decision: "none", ReadOnly: true}
}

func (e Engine) runL2TaskWithSeeds(ctx context.Context, m platform.Member, s *Session, task ConversationTask, seedRefs []string, allowSpeak bool) {
	if ctx.Err() != nil || e.Tools.Host == nil {
		return
	}
	snap := s.Snapshot()
	if !s.reportProgress(task.ID, task.Epoch, "Preparing workspace tools…", e.now()) {
		return
	}
	caller := protocol.WithAICaller(m, &protocol.AICaller{Kind: "assistant", Name: "conversation-agent", Run: snap.ID})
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
	cpLabel := cmp.Or(snap.Counterparty, "unverified")
	sysPrompt := fmt.Sprintf(l2AgentPrompt, snap.Controller, cpLabel, e.now().Format(time.DateOnly))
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
			s.failTask(task.ID, task.Epoch, refusal.Message, e.now())
			return
		}
		if failure != nil {
			s.failTask(task.ID, task.Epoch, failure.Detail, e.now())
			return
		}
		messages = append(messages, platform.Message{Role: "assistant", Content: ans.Content, ToolCalls: ans.ToolCalls})
		if len(ans.ToolCalls) == 0 {
			doneTask, controller, ok := s.completeTask(task.ID, task.Epoch, ans.Content, collectedFacts, collectedRefs, e.now())
			if ok && allowSpeak && controller == "ai" && strings.TrimSpace(doneTask.Summary) != "" {
				e.emitAISpokenReply(caller, s, doneTask)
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
				s.holdTaskWrite(task.ID, task.Epoch, summary, collectedRefs, write, tc, caller, e.now())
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

func (e Engine) confirmTaskWrite(ctx context.Context, s *Session, taskID string, approve bool, now time.Time) {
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
	s.mu.Unlock()

	var args map[string]any
	_ = json.Unmarshal(prop.call.Arguments, &args)
	res := e.Tools.Call(ctx, "", prop.member, prop.call.Name, args)
	conf := &TaskConfirmation{}
	if structured, ok := res["structuredContent"].(map[string]any); ok {
		conf.Status, _ = structured["status"].(string)
		conf.ChangeID, _ = structured["changeId"].(string)
		conf.Link, _ = structured["link"].(string)
	} else {
		conf.Status = "failed"
		if content, ok := res["content"].([]map[string]any); ok && len(content) > 0 {
			conf.Error, _ = content[0]["text"].(string)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	idx = slices.IndexFunc(s.view.Tasks, func(t ConversationTask) bool { return t.ID == taskID })
	if idx < 0 {
		return
	}
	t := &s.view.Tasks[idx]
	t.PendingWrite = nil
	t.Confirmation = conf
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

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
	"slices"
	"strings"
	"time"
)

const l3ConversationSummaryPrompt = `你是企业客户服务会话归档与纪要助手。请根据完整会话对话与已核实的后台业务任务结果，严格输出合法 JSON（不要包含 Markdown 代码块或额外解释）：
{
  "summary": "1-2句简明扼要的服务纪要（概括客户核心诉求、已核实的单据/知识结论与最终处理状态）",
  "keyPoints": ["核心业务事实与沟通要点1", "核心业务事实与沟通要点2"],
  "actionItems": ["后续待跟进事项（含责任方，无则输出空数组 []）"]
}
规则：
1. 必须忠实依据对话与已完成的后台任务事实（保留准确的单据号、产品名、状态或条款），严禁编造未提及的承诺或数字。
2. 使用与会话一致的语言（默认中文）。`

type structuredSessionSummary struct {
	Summary     string   `json:"summary"`
	KeyPoints   []string `json:"keyPoints"`
	ActionItems []string `json:"actionItems"`
}

func isCRMTimelineTarget(ref string) bool {
	typ, id, ok := strings.Cut(strings.TrimSpace(ref), "/")
	if !ok || typ == "" || id == "" {
		return false
	}
	switch typ {
	case protocol.KnowledgeDocumentType, platform.FileType, protocol.WorkChannelType, protocol.WorkMessageType, protocol.WorkQuestionType, "platform.comment", "platform.follow", "platform.link":
		return false
	}
	if strings.HasPrefix(typ, "ai.") || strings.HasPrefix(typ, "agent.") || strings.HasPrefix(typ, "build.") {
		return false
	}
	return true
}

func (e Engine) CloseSession(ctx context.Context, m platform.Member, s *Session) ConversationView {
	now := e.now()
	snap := s.Snapshot()
	if snap.Closed && strings.TrimSpace(snap.Summary) != "" {
		return snap
	}
	s.cancelActiveTasks(now)
	snap = s.Snapshot()

	var allRefs []string
	var crmTargets []string
	addRef := func(raw string) {
		clean := strings.TrimSpace(raw)
		if !strings.Contains(clean, "/") {
			return
		}
		typ, _, _ := strings.Cut(clean, "/")
		if typ == protocol.WorkChannelType || typ == protocol.WorkMessageType {
			return
		}
		if !slices.Contains(allRefs, clean) && len(allRefs) < 12 {
			allRefs = append(allRefs, clean)
		}
		if isCRMTimelineTarget(clean) && !slices.Contains(crmTargets, clean) && len(crmTargets) < 6 {
			crmTargets = append(crmTargets, clean)
		}
	}
	if snap.SubjectRef != "" {
		addRef(snap.SubjectRef)
	}
	for _, t := range snap.Tasks {
		for _, r := range t.Refs {
			addRef(r)
		}
	}
	if e.Tools.Host != nil && strings.HasPrefix(snap.ChannelID, "WEB-") {
		if room := WebChatHubFor(e.Tools.Host.TenantID()).findRoom(snap.ChannelID); room != nil {
			for _, wm := range room.snapshot(false).Messages {
				for _, r := range wm.Refs {
					addRef(r)
				}
			}
		}
	}
	if len(crmTargets) == 0 && strings.TrimSpace(snap.Counterparty) != "" {
		matchedRefs, _ := e.matchCounterpartyRecords(m, snap.Counterparty)
		for _, r := range matchedRefs {
			addRef(r)
		}
	}

	parsed := e.synthesizeSessionSummary(m, snap)
	timelineDoc := formatTimelineSummaryComment(snap, parsed)
	channelDoc := formatChannelSummaryPost(parsed)

	s.MarkClosed(parsed.Summary, allRefs, now)
	if e.Tools.Host != nil && strings.HasPrefix(snap.ChannelID, "WEB-") {
		WebChatHubFor(e.Tools.Host.TenantID()).CloseRoom(snap.ChannelID, parsed.Summary, now)
	}
	if snap.ChannelID != "" && channelDoc != "" {
		e.postToWorkChannel(ctx, m, snap.ChannelID, snap.ThreadRoot, channelDoc, allRefs)
	}
	archiveTurnKey := fmt.Sprintf("%d:%d", snap.Epoch, len(snap.Utterances))
	for _, targetRef := range crmTargets {
		e.postSummaryCommentToRecord(ctx, m, snap.ID, archiveTurnKey, targetRef, timelineDoc, now)
	}
	return s.Snapshot()
}

func (e Engine) synthesizeSessionSummary(m platform.Member, snap ConversationView) structuredSessionSummary {
	var buf strings.Builder
	if snap.Counterparty != "" {
		fmt.Fprintf(&buf, "Counterparty: %s\n", snap.Counterparty)
	}
	fmt.Fprintf(&buf, "Channel: %s (%s)\n", cmp.Or(snap.ChannelKind, "voice"), snap.ID)
	var doneSummaries []string
	for _, t := range snap.Tasks {
		if t.Status == "done" && strings.TrimSpace(t.Summary) != "" {
			doneSummaries = append(doneSummaries, strings.TrimSpace(t.Summary))
			fmt.Fprintf(&buf, "Verified Task Fact [%s]: %s\n", t.Goal, strings.TrimSpace(t.Summary))
		}
	}
	for _, u := range snap.Utterances {
		if !u.Final || strings.TrimSpace(u.Text) == "" {
			continue
		}
		fmt.Fprintf(&buf, "[%s] %s: %s\n", u.At.UTC().Format("15:04"), u.Speaker, u.Text)
	}

	if e.appModel() != "" || e.voiceSummaryModel() != "" {
		caller := protocol.WithAICaller(m, &protocol.AICaller{
			Kind:    "assistant",
			Name:    "voice-summary",
			Run:     snap.ID,
			Channel: snap.ChannelID,
		})
		temp := 0.2
		ans, refusal, failure := e.Runtime.Chat(caller, platform.ChatRequest{
			Model:       "@voice-summary",
			Temperature: &temp,
			MaxTokens:   768,
			Messages: []platform.Message{
				{Role: "system", Content: l3ConversationSummaryPrompt},
				{Role: "user", Content: buf.String()},
			},
		}, protocol.AIStageRuntime, e.now())
		if refusal == nil && failure == nil {
			raw := extractJSONObject(ans.Content)
			var out structuredSessionSummary
			if json.Unmarshal([]byte(raw), &out) == nil && strings.TrimSpace(out.Summary) != "" {
				out.Summary = strings.TrimSpace(out.Summary)
				return out
			}
		}
	}

	return fallbackSessionSummary(snap, doneSummaries)
}

func (e Engine) voiceSummaryModel() string {
	var val string
	if e.Runtime.Read != nil {
		_ = e.Runtime.Read(func(current gateway.Runtime) *platform.Error {
			if current.Settings != nil {
				val = current.Settings(protocol.AIApp, protocol.AISettingVoiceSummaryModel)
			}
			return nil
		})
		return strings.TrimSpace(val)
	}
	if e.Runtime.Settings != nil {
		val = e.Runtime.Settings(protocol.AIApp, protocol.AISettingVoiceSummaryModel)
	}
	return strings.TrimSpace(val)
}

func fallbackSessionSummary(snap ConversationView, doneSummaries []string) structuredSessionSummary {
	cp := cmp.Or(strings.TrimSpace(snap.Counterparty), "客户")
	var customerAsks []string
	var lastReply string
	for _, u := range snap.Utterances {
		txt := strings.TrimSpace(u.Text)
		if txt == "" {
			continue
		}
		if u.Role == "customer" && !isTrivialBackchannel(txt) && len(customerAsks) < 3 {
			customerAsks = append(customerAsks, txt)
		} else if (u.Role == "human" || u.Role == "ai") && txt != "" {
			lastReply = txt
		}
	}
	var headline string
	switch {
	case len(doneSummaries) > 0:
		headline = fmt.Sprintf("%s会话已完结归档：%s", cp, doneSummaries[len(doneSummaries)-1])
	case len(customerAsks) > 0 && lastReply != "":
		headline = fmt.Sprintf("%s咨询「%s」，坐席与助手已响应跟进：%s", cp, customerAsks[0], lastReply)
	case len(customerAsks) > 0:
		headline = fmt.Sprintf("%s发起服务咨询：%s", cp, strings.Join(customerAsks, "；"))
	default:
		headline = fmt.Sprintf("%s会话已完结归档（共 %d 条交互记录）。", cp, len(snap.Utterances))
	}
	var points []string
	for _, ds := range doneSummaries {
		if len(points) < 3 {
			points = append(points, ds)
		}
	}
	for _, ask := range customerAsks {
		if len(points) < 3 {
			points = append(points, "客户诉求："+ask)
		}
	}
	return structuredSessionSummary{
		Summary:   headline,
		KeyPoints: points,
	}
}

func formatTimelineSummaryComment(snap ConversationView, parsed structuredSessionSummary) string {
	var b strings.Builder
	hdr := "### AI 会话纪要"
	trHdr := "### 会话对话记录"
	if snap.ChannelKind == "voice" {
		hdr = "### AI 通话纪要"
		trHdr = "### 通话逐字稿"
	}
	b.WriteString(hdr + "\n")
	b.WriteString(strings.TrimSpace(parsed.Summary) + "\n")
	if len(parsed.KeyPoints) > 0 {
		b.WriteString("\n**核心要点**\n")
		for _, kp := range parsed.KeyPoints {
			if clean := strings.TrimSpace(kp); clean != "" {
				b.WriteString("- " + clean + "\n")
			}
		}
	}
	if len(parsed.ActionItems) > 0 {
		b.WriteString("\n**待办事项**\n")
		for _, act := range parsed.ActionItems {
			if clean := strings.TrimSpace(act); clean != "" {
				b.WriteString("- " + clean + "\n")
			}
		}
	}
	var lines []string
	for _, u := range snap.Utterances {
		txt := strings.TrimSpace(u.Text)
		if !u.Final || txt == "" {
			continue
		}
		stamp := u.At.UTC().Format("15:04")
		speaker := cmp.Or(strings.TrimSpace(u.Speaker), u.Role)
		lines = append(lines, fmt.Sprintf("[%s] [%s] %s", stamp, speaker, txt))
	}
	if len(lines) > 0 {
		b.WriteString("\n" + trHdr + "\n")
		for _, ln := range lines {
			b.WriteString(ln + "\n")
		}
	}
	return strings.TrimSpace(b.String())
}

func formatChannelSummaryPost(parsed structuredSessionSummary) string {
	var b strings.Builder
	b.WriteString("**AI 服务纪要（已完结归档）**\n")
	b.WriteString(strings.TrimSpace(parsed.Summary))
	if len(parsed.KeyPoints) > 0 {
		b.WriteString("\n")
		for _, kp := range parsed.KeyPoints {
			if clean := strings.TrimSpace(kp); clean != "" {
				b.WriteString("\n- " + clean)
			}
		}
	}
	if len(parsed.ActionItems) > 0 {
		b.WriteString("\n")
		for _, act := range parsed.ActionItems {
			if clean := strings.TrimSpace(act); clean != "" {
				b.WriteString("\n- 待办：" + clean)
			}
		}
	}
	return strings.TrimSpace(b.String())
}

func (e Engine) postSummaryCommentToRecord(ctx context.Context, m platform.Member, sessionID, archiveTurnKey, targetRef, text string, now time.Time) {
	if e.Tools.Host == nil || strings.TrimSpace(targetRef) == "" || strings.TrimSpace(text) == "" {
		return
	}
	b := make([]byte, 9)
	_, _ = rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	commentID := "CMT-CONV-" + tok
	model := cmp.Or(e.voiceSummaryModel(), e.appModel())
	caller := protocol.WithAICaller(m, &protocol.AICaller{
		Kind:  "assistant",
		Name:  "voice-summary",
		Model: model,
		Tool:  "platform.comment.add",
		Run:   sessionID,
	})
	sub := &pb.Submission{
		TenantId:       e.Tools.Host.TenantID(),
		PrincipalId:    m.ID,
		IdempotencyKey: "conv-archive:" + sessionID + ":" + archiveTurnKey + ":" + targetRef,
		Target:         &pb.EntityRef{Type: "platform.comment", Id: commentID},
		Schema:         &pb.SchemaRef{Name: "platform.comment.add", Version: 1},
		Payload: platform.Raw(map[string]any{
			"target": targetRef,
			"text":   text,
		}),
	}
	_, _, _ = e.Tools.Host.SubmitModelAction(ctx, caller, sub, now)
}

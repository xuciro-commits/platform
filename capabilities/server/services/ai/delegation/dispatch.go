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

var activeDelegationsDomain = json.RawMessage(`[["state","=","active"]]`)

func validateDelegation(d *Delegation) *platform.Error {
	d.Name = strings.TrimSpace(d.Name)
	d.Title = strings.TrimSpace(d.Title)
	d.Agent = strings.TrimSpace(d.Agent)
	d.Prompt = strings.TrimSpace(d.Prompt)
	d.Cwd = cmp.Or(strings.TrimSpace(d.Cwd), "/tmp")
	d.Notify = cmp.Or(strings.TrimSpace(d.Notify), "needed")
	if d.Name == "" || d.Title == "" || d.Agent == "" || d.Prompt == "" || d.OnBehalf == "" {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Delegation requires name, title, agent, prompt and onBehalf")
	}
	if !slices.Contains([]string{"needed", "always", "never"}, d.Notify) {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Delegation notify must be needed, always or never")
	}
	for _, act := range d.Actions {
		if platform.StaticControlAction(platform.Action{Schema: act, Target: strings.TrimSuffix(act, "."+lastSegment(act))}) {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Delegations cannot include static platform control actions")
		}
	}
	if d.Actions == nil {
		d.Actions = []string{}
	}
	d.Version = delegationVersion(*d)
	return nil
}

func validateTrigger(d Delegation) *platform.Error {
	switch d.Trigger.Kind {
	case "object_set":
		if strings.TrimSpace(d.Trigger.Object) == "" {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose the object it watches")
		}
	case "state":
		if strings.TrimSpace(d.Trigger.Object) == "" || strings.TrimSpace(d.Trigger.State) == "" {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose the object and the state it waits for")
		}
	case "due":
		if strings.TrimSpace(d.Trigger.Object) == "" || strings.TrimSpace(d.Trigger.Field) == "" {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose the object and its date field")
		}
	case "channel":
		return nil
	case "schedule":
		dur, err := time.ParseDuration(strings.TrimSpace(d.Trigger.Every))
		if err != nil || dur < time.Minute {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Every needs a duration of at least 1m, such as 24h")
		}
	default:
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Unknown delegation trigger kind")
	}
	return nil
}

func lastSegment(s string) string {
	if idx := strings.LastIndexByte(s, '.'); idx >= 0 {
		return s[idx+1:]
	}
	return s
}

func (a *Service) nextEventSeq(c platform.Caller) int {
	rows, total, _ := platform.Find[DelegationEvent](c, platform.Query{Limit: 1})
	best := max(total, 0)
	if len(rows) > 0 && rows[0].Seq > best {
		best = rows[0].Seq
	}
	for {
		next := best + 1
		if _, taken := platform.Get[DelegationEvent](c, fmt.Sprintf("ev-%d", next)); !taken {
			return next
		}
		best = next
	}
}

func (a *Service) nextRunNum(c platform.Caller) int {
	if a.lastRun != nil {
		if n := int(a.lastRun.Load()); n > 0 {
			if _, exists := platform.Get[DelegationJob](c, jobRecordID(n)); exists {
				for {
					n++
					if _, taken := platform.Get[DelegationJob](c, jobRecordID(n)); !taken {
						a.lastRun.Store(int64(n))
						return n
					}
				}
			}
		}
	}
	_, total, _ := platform.Find[DelegationJob](c, platform.Query{Limit: 1})
	n := max(total, 0) + 1
	for {
		if _, taken := platform.Get[DelegationJob](c, jobRecordID(n)); !taken {
			if a.lastRun != nil {
				a.lastRun.Store(int64(n))
			}
			return n
		}
		n++
	}
}

func (a *Service) tokensUsedToday(c platform.Caller, delegationID, day string) int {
	domain, _ := json.Marshal([]any{[]any{"delegationId", "=", delegationID}, []any{"day", "=", day}})
	jobs, _, _ := platform.Find[DelegationJob](c, platform.Query{Domain: domain})
	total := 0
	for _, j := range jobs {
		total += j.TokensUsed
	}
	return total
}

func (a *Service) pauseDelegationForPermission(c platform.Caller, r *pb.ChangeRecord, d Delegation, reason string, now time.Time) {
	ac := a.host.Automation(c, runtimeprotocol.AgentApp)
	d.State = "paused"
	d.PauseReason = reason
	ac.Put(r, d)
	ac.Notify(platform.Notification{
		Category: runtimeprotocol.NotificationSystem,
		Title:    "Delegation paused: " + d.Title,
		Body:     reason,
		Ref:      runtimeprotocol.DelegationType + "/" + d.ID,
		Key:      "delegation-paused:" + d.ID,
	}, now, platform.Recipient{Member: d.OnBehalf})
}

func (a *Service) enqueueDelegationEvent(c platform.Caller, r *pb.ChangeRecord, d Delegation, ev DelegationEvent, answers []DelegationAnswer, session string, now time.Time) (routed bool, paused bool, hopBlocked bool) {
	ac := a.host.Automation(c, runtimeprotocol.AgentApp)
	if d.State != "active" {
		return false, true, false
	}
	member, ok, reason := a.checkDelegatorPermits(d)
	if !ok {
		a.pauseDelegationForPermission(c, r, d, reason, now)
		return false, true, false
	}
	if ev.Hops > maxDelegationHops {
		ac.Notify(platform.Notification{
			Category: runtimeprotocol.NotificationSystem,
			Title:    "Delegation hop limit exceeded: " + d.Title,
			Body:     fmt.Sprintf("Event %s stopped at %d hops (limit %d)", cmp.Or(ev.Subject, ev.ExternalID), ev.Hops, maxDelegationHops),
			Ref:      runtimeprotocol.DelegationType + "/" + d.ID,
			Key:      "delegation-hop:" + d.ID + ":" + ev.ExternalID,
		}, now, platform.Recipient{Member: d.OnBehalf})
		return false, false, true
	}
	day := member.Today(now)
	if d.DailyTokens > 0 && d.ContinuedOn != day && a.tokensUsedToday(ac, d.ID, day) >= d.DailyTokens {
		a.askDelegator(c, "dlgcap-"+d.ID+"-"+day, map[string]any{
			"requester": d.OnBehalf, "title": "Daily token limit reached", "reason": "The delegation used its tokens for today and stopped dispatching. Continue today, or wait until tomorrow.",
			"options": []string{limitContinue, limitWait}, "optionTitles": []string{"Continue today", "Wait until tomorrow"}, "recommend": 1,
			"about": runtimeprotocol.DelegationType + "/" + d.ID, "key": limitKey + day, "delegation": d.ID,
		}, now)
		return false, true, false
	}
	runNum := a.nextRunNum(ac)
	runID := runRecordID(runNum)
	scopes := make([]string, len(d.Actions))
	copy(scopes, d.Actions)
	runRec := runtimeprotocol.AgentRunRecord{
		Record:            platform.Record{ID: runID},
		Agent:             d.Agent,
		Title:             d.Title,
		Goal:              cmp.Or(ev.Summary, d.Title),
		Ref:               ev.Subject,
		OnBehalf:          d.OnBehalf,
		Scopes:            scopes,
		State:             "running",
		Model:             d.Model,
		DefinitionVersion: d.Version,
		Release:           a.host.ActiveRelease(),
		Steps:             []runtimeprotocol.RunStep{},
	}
	job := DelegationJob{
		Record:       platform.Record{ID: jobRecordID(runNum)},
		Run:          runNum,
		RunRecordID:  runID,
		DelegationID: d.ID,
		State:        "queued",
		Attempt:      0,
		Session:      session,
		EventIDs:     []string{ev.ID},
		Answers:      answers,
		Hops:         ev.Hops,
		Day:          day,
	}
	ac.Put(r, runRec)
	ac.Put(r, job)
	return true, false, false
}

func formatRecordDataDetail(rawRecord map[string]any) string {
	clean := map[string]any{}
	for k, v := range rawRecord {
		if k == "withheld" || k == "internal" {
			continue
		}
		clean[k] = v
	}
	b, _ := json.Marshal(clean)
	return "资料:\n" + string(b)
}

func (a *Service) Submit(c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ac := a.host.Automation(c, runtimeprotocol.AgentApp)
	id := s.GetTarget().GetId()
	schema := s.GetSchema().GetName()

	switch schema {
	case runtimeprotocol.SchemaSuspend, runtimeprotocol.SchemaResume:
		var p struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(s.GetPayload(), &p)
		return a.authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
			if id == "" {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
			}
			sw, _ := platform.Get[runtimeprotocol.Switch](ac, id)
			suspend := schema == runtimeprotocol.SchemaSuspend
			if sw.Suspended == suspend {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
			}
			sw.ID, sw.Suspended, sw.By, sw.Reason = id, suspend, c.ID, strings.TrimSpace(p.Reason)
			return func(r *pb.ChangeRecord) { ac.Put(r, sw) }, nil
		})

	case runtimeprotocol.SchemaRunCancel:
		run, known := platform.Get[runtimeprotocol.AgentRunRecord](ac, id)
		allowed := func() bool {
			return c.Roles[runtimeprotocol.AgentApp] == runtimeprotocol.AgentAdmin || c.Holds("platform", "admin") || (known && run.OnBehalf == c.ID)
		}
		return a.authority.Receive(c, s, now, allowed, func() (func(*pb.ChangeRecord), *platform.Error) {
			if !known || run.State == "done" || run.State == "stopped" {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
			}
			run.State = "stopped"
			run.Stopped = "stopped by " + c.ID
			return func(r *pb.ChangeRecord) {
				ac.Put(r, run)
				if numStr, ok := strings.CutPrefix(id, "dlg-"); ok {
					if job, exists := platform.Get[DelegationJob](ac, "job-"+numStr); exists && (job.State == "queued" || job.State == "claimed") {
						job.State = "cancelled"
						ac.Put(r, job)
					}
				}
			}, nil
		})

	case runtimeprotocol.SchemaDelegationWorkerKey:
		var p struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(s.GetPayload(), &p) != nil || strings.TrimSpace(p.Name) == "" {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Worker name is required")
		}
		if !c.Replaying && !HasTokenKey() {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Delegation tokens require a host token signing key")
		}
		allowed := func() bool {
			return c.Holds(runtimeprotocol.AgentApp, runtimeprotocol.AgentAdmin) || c.Holds("platform", "admin")
		}
		return a.authority.Receive(c, s, now, allowed, func() (func(*pb.ChangeRecord), *platform.Error) {
			w := DelegationWorker{Record: platform.Record{ID: id}, Name: strings.TrimSpace(p.Name)}
			return func(r *pb.ChangeRecord) { ac.Put(r, w) }, nil
		})

	case runtimeprotocol.SchemaDelegationCreate:
		var p delegationInput
		if json.Unmarshal(s.GetPayload(), &p) != nil {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		onBehalf := cmp.Or(strings.TrimSpace(p.OnBehalf), c.ID)
		allowed := func() bool {
			return !c.IsAI() && (onBehalf == c.ID || c.Holds(runtimeprotocol.AgentApp, runtimeprotocol.AgentAdmin) || c.Holds("platform", "admin"))
		}
		return a.authority.Receive(c, s, now, allowed, func() (func(*pb.ChangeRecord), *platform.Error) {
			if _, exists := platform.Get[Delegation](ac, id); exists {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
			}
			p.OnBehalf = onBehalf
			d := p.delegation(id)
			if err := validateDelegation(&d); err != nil {
				return nil, err
			}
			if !c.Replaying {
				if _, ok, reason := a.checkDelegatorPermits(d); !ok {
					return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "{why}", reason)
				}
			}
			return func(r *pb.ChangeRecord) { ac.Put(r, d) }, nil
		})

	case runtimeprotocol.SchemaDelegationEdit, schemaDelegationWatch:
		existing, found := platform.Get[Delegation](ac, id)
		allowed := func() bool {
			return found && !c.IsAI() && (existing.OnBehalf == c.ID || c.Holds(runtimeprotocol.AgentApp, runtimeprotocol.AgentAdmin) || c.Holds("platform", "admin"))
		}
		return a.authority.Receive(c, s, now, allowed, func() (func(*pb.ChangeRecord), *platform.Error) {
			if !found {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
			}
			in := inputOf(existing)
			if schema == schemaDelegationWatch {
				in.Object, in.Field, in.State, in.Every, in.Domain = "", "", "", "", nil
			}
			if json.Unmarshal(s.GetPayload(), &in) != nil {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
			}
			in.Name, in.OnBehalf = existing.Name, existing.OnBehalf
			d := in.delegation(id)
			d.Record, d.LastSweep, d.SeenKeys = existing.Record, existing.LastSweep, existing.SeenKeys
			if err := validateDelegation(&d); err != nil {
				return nil, err
			}
			if !c.Replaying {
				if _, ok, reason := a.checkDelegatorPermits(d); !ok {
					return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "{why}", reason)
				}
			}
			return func(r *pb.ChangeRecord) { ac.Put(r, d) }, nil
		})

	case runtimeprotocol.SchemaDelegationPause, runtimeprotocol.SchemaDelegationResume, schemaDelegationPublish:
		existing, found := platform.Get[Delegation](ac, id)
		allowed := func() bool {
			return found && !c.IsAI() && (existing.OnBehalf == c.ID || c.Holds(runtimeprotocol.AgentApp, runtimeprotocol.AgentAdmin) || c.Holds("platform", "admin"))
		}
		return a.authority.Receive(c, s, now, allowed, func() (func(*pb.ChangeRecord), *platform.Error) {
			if !found {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
			}
			var p struct {
				Reason string `json:"reason"`
			}
			_ = json.Unmarshal(s.GetPayload(), &p)
			from := map[string]string{runtimeprotocol.SchemaDelegationPause: "active", runtimeprotocol.SchemaDelegationResume: "paused", schemaDelegationPublish: "draft"}[schema]
			if existing.State != from {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This delegation is not {state}", from)
			}
			if schema == runtimeprotocol.SchemaDelegationPause {
				existing.State = "paused"
				existing.PauseReason = strings.TrimSpace(p.Reason)
			} else {
				if refusal := validateTrigger(existing); schema == schemaDelegationPublish && refusal != nil {
					return nil, refusal
				}
				if !c.Replaying {
					if _, ok, reason := a.checkDelegatorPermits(existing); !ok {
						return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "{why}", reason)
					}
				}
				existing.State = "active"
				existing.PauseReason = ""
			}
			return func(r *pb.ChangeRecord) { ac.Put(r, existing) }, nil
		})

	case runtimeprotocol.SchemaDelegationSweep:
		existing, found := platform.Get[Delegation](ac, id)
		allowed := func() bool {
			return found && (c.Automation || existing.OnBehalf == c.ID || c.Holds(runtimeprotocol.AgentApp, runtimeprotocol.AgentAdmin) || c.Holds("platform", "admin"))
		}
		return a.authority.Receive(c, s, now, allowed, func() (func(*pb.ChangeRecord), *platform.Error) {
			if !found {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
			}
			return func(r *pb.ChangeRecord) {
				a.sweepOneDelegation(c, r, existing, now)
			}, nil
		})

	case runtimeprotocol.SchemaDelegationIngest:
		return a.receiveIngest(c, s, now)
	case runtimeprotocol.SchemaDelegationClaim:
		return a.receiveClaim(c, s, now)
	case runtimeprotocol.SchemaDelegationStarted:
		return a.receiveStarted(c, s, now)
	case runtimeprotocol.SchemaDelegationReceipt:
		return a.receiveReceipt(c, s, now)
	}
	return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_UNKNOWN_SCHEMA}
}

func (a *Service) sweepOneDelegation(c platform.Caller, r *pb.ChangeRecord, d Delegation, now time.Time) {
	ac := a.host.Automation(c, runtimeprotocol.AgentApp)
	if d.State != "active" {
		return
	}
	member, ok, reason := a.checkDelegatorPermits(d)
	if !ok {
		a.pauseDelegationForPermission(c, r, d, reason, now)
		return
	}
	today := member.Today(now)
	switch d.Trigger.Kind {
	case "due":
		rows := a.host.LoadDelegationRecords(member, d.Trigger.Object, d.Trigger.Domain, now)
		lifecycle := a.lifecycleField(d.Trigger.Object)
		changed := false
		nextSeq := 0
		for _, row := range rows {
			if d.Trigger.State != "" && fmt.Sprint(row[lifecycle]) != d.Trigger.State {
				continue
			}
			rowID, _ := row["id"].(string)
			dueVal := fmt.Sprint(cmp.Or(row[d.Trigger.Field], ""))
			if rowID == "" || dueVal == "" || dueVal == "<nil>" {
				continue
			}
			dueDay := dueVal
			if len(dueDay) >= 10 {
				dueDay = dueDay[:10]
			}
			if dueDay > today {
				continue
			}
			seenKey := today + ":" + rowID
			if slices.Contains(d.SeenKeys, seenKey) {
				continue
			}
			d.SeenKeys = append(d.SeenKeys, seenKey)
			if len(d.SeenKeys) > 500 {
				d.SeenKeys = d.SeenKeys[len(d.SeenKeys)-500:]
			}
			changed = true
			if nextSeq == 0 {
				nextSeq = a.nextEventSeq(ac)
			} else {
				nextSeq++
			}
			seq := nextSeq
			ev := DelegationEvent{
				Record:     platform.Record{ID: fmt.Sprintf("ev-%d", seq)},
				Seq:        seq,
				ExternalID: fmt.Sprintf("due:%s:%s:%s", d.ID, rowID, today),
				Source:     "platform",
				SourceName: "platform",
				EventType:  "delegation." + d.Name,
				Subject:    d.Trigger.Object + "/" + rowID,
				Summary:    fmt.Sprintf("Overdue %s %s (%s=%s)", d.Trigger.Object, rowID, d.Trigger.Field, dueDay),
				Detail:     formatRecordDataDetail(row),
				Hops:       0,
				Routed:     []string{d.Name},
				ReceivedAt: now,
			}
			ac.Put(r, ev)
			a.holdIfPaused(ac, r, c, d, ev, now)
		}
		d.LastSweep = now
		if changed || !d.LastSweep.IsZero() {
			ac.Put(r, d)
		}
	case "schedule":
		every, err := time.ParseDuration(d.Trigger.Every)
		if err != nil || (!d.LastSweep.IsZero() && now.Before(d.LastSweep.Add(every))) {
			return
		}
		d.LastSweep = now
		ac.Put(r, d)
		seq := a.nextEventSeq(ac)
		ev := DelegationEvent{
			Record:     platform.Record{ID: fmt.Sprintf("ev-%d", seq)},
			Seq:        seq,
			ExternalID: fmt.Sprintf("schedule:%s:%d", d.ID, now.Unix()),
			Source:     "platform",
			SourceName: "platform",
			EventType:  "delegation." + d.Name,
			Summary:    "Scheduled delegation " + d.Title,
			Detail:     "资料:\n{}",
			Hops:       0,
			Routed:     []string{d.Name},
			ReceivedAt: now,
		}
		ac.Put(r, ev)
		a.holdIfPaused(ac, r, c, d, ev, now)
	}
}

func (a *Service) lifecycleField(object string) string {
	if info, ok := a.host.Entity(object); ok && info.Lifecycle != nil {
		return info.Lifecycle.Field
	}
	return ""
}

func (a *Service) holdIfPaused(ac platform.Caller, r *pb.ChangeRecord, c platform.Caller, d Delegation, ev DelegationEvent, now time.Time) {
	if _, paused, _ := a.enqueueDelegationEvent(c, r, d, ev, nil, "", now); paused {
		ev.Paused = append(ev.Paused, d.Name)
		ac.Put(r, ev)
	}
}

func (a *Service) interestedDelegation(e platform.Event) bool {
	if e.App == runtimeprotocol.AgentApp {
		return false
	}
	s := e.Record.GetSubmission()
	if e.App == runtimeprotocol.WorkApp && s.GetSchema().GetName() == "work.question.answer" {
		return true
	}
	if e.App == runtimeprotocol.WorkApp && s.GetSchema().GetName() == runtimeprotocol.SchemaMessagePost {
		return a.interestedChannelMessage(e)
	}
	if len(e.Changed) == 0 || a.host == nil {
		return false
	}
	c := a.automation(runtimeprotocol.AgentApp, false)
	delegations, _, _ := platform.Find[Delegation](c, platform.Query{Domain: activeDelegationsDomain})
	for _, d := range delegations {
		if d.Trigger.Kind != "object_set" && d.Trigger.Kind != "state" {
			continue
		}
		prefix := d.Trigger.Object + "/"
		for _, ref := range e.Changed {
			if strings.HasPrefix(ref, prefix) {
				return true
			}
		}
	}
	return false
}

func (a *Service) listenDelegation(c platform.Caller, e platform.Event, now time.Time) *platform.Error {
	ac := a.host.Automation(c, runtimeprotocol.AgentApp)
	s := e.Record.GetSubmission()
	if e.App == runtimeprotocol.WorkApp && s.GetSchema().GetName() == runtimeprotocol.SchemaMessagePost {
		return a.listenChannelMessage(c, e, now)
	}
	if e.App == runtimeprotocol.WorkApp && s.GetSchema().GetName() == "work.question.answer" {
		qid := s.GetTarget().GetId()
		q, exists := platform.Get[runtimeprotocol.AgentQuestion](a.host.Automation(c, runtimeprotocol.WorkApp), qid)
		if !exists || q.Delegation == "" || q.Submission != "" {
			return nil
		}
		dlg, found := platform.Get[Delegation](ac, q.Delegation)
		if !found {
			return nil
		}
		if day, limit := strings.CutPrefix(q.Key, limitKey); limit {
			if q.Answer != limitContinue {
				return nil
			}
			_, err := a.continueToday(c, &pb.Submission{
				TenantId: a.tenant, PrincipalId: c.ID, Authority: runtimeprotocol.AgentApp, IdempotencyKey: "delegation-continue:" + qid,
				Target: &pb.EntityRef{Type: runtimeprotocol.DelegationEventType, Id: "limit-" + qid},
				Schema: &pb.SchemaRef{Name: runtimeprotocol.SchemaDelegationIngest, Version: 1}, Payload: platform.Raw(map[string]any{"event": map[string]any{"answerFor": dlg.ID, "continuedOn": day}}),
			}, dlg, day, now)
			return err
		}
		var choiceIdx *int
		var chosenText *string
		if idx := slices.Index(q.Options, q.Answer); idx >= 0 {
			i := idx
			choiceIdx = &i
			val := q.Answer
			chosenText = &val
		}
		by := q.AnsweredBy
		note := q.Outcome
		ans := DelegationAnswer{
			Card:    1,
			Title:   q.Title,
			Options: q.Options,
			Choice:  choiceIdx,
			Chosen:  chosenText,
			Text:    &note,
			About:   q.About,
			By:      &by,
			At:      now.UTC().Format(time.RFC3339),
			Events:  []string{},
		}
		sub := &pb.Submission{
			TenantId:       a.tenant,
			PrincipalId:    c.ID,
			Authority:      runtimeprotocol.AgentApp,
			IdempotencyKey: "delegation-answer:" + qid + ":" + e.Record.GetChangeId(),
			Target:         &pb.EntityRef{Type: runtimeprotocol.DelegationEventType, Id: "ans-" + qid},
			Schema:         &pb.SchemaRef{Name: runtimeprotocol.SchemaDelegationIngest, Version: 1},
			Payload:        platform.Raw(map[string]any{"event": map[string]any{"answerFor": dlg.ID, "answer": ans, "session": q.Key}}),
		}
		_, err := a.receiveAnswerResume(c, sub, dlg, ans, q.Key, now)
		return err
	}

	delegations, _, _ := platform.Find[Delegation](ac, platform.Query{Domain: activeDelegationsDomain, Sort: []string{"id"}})
	hops := a.host.EventHops()
	for _, d := range delegations {
		if d.Trigger.Kind != "object_set" && d.Trigger.Kind != "state" {
			continue
		}
		prefix := d.Trigger.Object + "/"
		for _, ref := range e.Changed {
			rowID, ok := strings.CutPrefix(ref, prefix)
			if !ok || rowID == "" {
				continue
			}
			sub := &pb.Submission{
				TenantId:       a.tenant,
				PrincipalId:    c.ID,
				Authority:      runtimeprotocol.AgentApp,
				IdempotencyKey: fmt.Sprintf("delegation-listen:%s:%s:%s", d.ID, e.Record.GetChangeId(), rowID),
				Target:         &pb.EntityRef{Type: runtimeprotocol.DelegationEventType, Id: fmt.Sprintf("ev-%s-%s", d.ID, e.Record.GetChangeId())},
				Schema:         &pb.SchemaRef{Name: runtimeprotocol.SchemaDelegationIngest, Version: 1},
				Payload:        platform.Raw(map[string]any{"event": map[string]any{"subject": ref, "change": e.Record.GetChangeId()}}),
			}
			_, err := a.authority.Receive(c, sub, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
				currentDlg, exists := platform.Get[Delegation](ac, d.ID)
				if !exists || currentDlg.State != "active" {
					return func(*pb.ChangeRecord) {}, nil
				}
				member, permitted, reason := a.checkDelegatorPermits(currentDlg)
				if !permitted {
					return func(r *pb.ChangeRecord) {
						a.pauseDelegationForPermission(c, r, currentDlg, reason, now)
					}, nil
				}
				var domain json.RawMessage
				idCond := []any{"id", "=", rowID}
				if len(currentDlg.Trigger.Domain) > 0 {
					var rawTerms []any
					if json.Unmarshal(currentDlg.Trigger.Domain, &rawTerms) == nil && len(rawTerms) > 0 {
						domain, _ = json.Marshal(append([]any{idCond}, rawTerms...))
					}
				}
				if len(domain) == 0 {
					domain, _ = json.Marshal([]any{idCond})
				}
				rows := a.host.LoadDelegationRecords(member, currentDlg.Trigger.Object, domain, now)
				if len(rows) == 0 {
					return func(*pb.ChangeRecord) {}, nil
				}
				row := rows[0]
				if currentDlg.Trigger.Kind == "state" && fmt.Sprint(row[a.lifecycleField(currentDlg.Trigger.Object)]) != currentDlg.Trigger.State {
					return func(*pb.ChangeRecord) {}, nil
				}
				return func(r *pb.ChangeRecord) {
					seq := a.nextEventSeq(ac)
					ev := DelegationEvent{
						Record:     platform.Record{ID: fmt.Sprintf("ev-%d", seq)},
						Seq:        seq,
						ExternalID: e.Record.GetChangeId() + ":" + rowID,
						Source:     "platform",
						SourceName: "platform",
						EventType:  "delegation." + currentDlg.Name,
						Subject:    ref,
						Summary:    fmt.Sprintf("%s changed on %s", s.GetSchema().GetName(), ref),
						Detail:     formatRecordDataDetail(row),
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
	}
	return nil
}

const (
	limitKey      = "limit:"
	limitContinue = "continue"
	limitWait     = "wait"
)

func (a *Service) askDelegator(c platform.Caller, id string, question map[string]any, now time.Time) {
	work := a.host.App(runtimeprotocol.WorkApp)
	wc := a.host.Automation(c, runtimeprotocol.WorkApp)
	if _, asked := platform.Get[runtimeprotocol.AgentQuestion](wc, id); work == nil || asked {
		return
	}
	if _, refusal := platform.Decide(wc, work, &pb.Submission{
		TenantId: a.tenant, PrincipalId: wc.ID, Authority: runtimeprotocol.WorkApp, IdempotencyKey: "question:" + id,
		Target: &pb.EntityRef{Type: runtimeprotocol.WorkQuestionType, Id: id},
		Schema: &pb.SchemaRef{Name: runtimeprotocol.WorkQuestionRequestSchema, Version: 1}, Payload: platform.Raw(question),
	}, now); refusal != nil {
		a.host.Automation(c, runtimeprotocol.AgentApp).Notify(platform.Notification{
			Category: runtimeprotocol.NotificationSystem, Title: "A delegation question could not reach the inbox", Body: refusal.Message,
			Ref: runtimeprotocol.WorkQuestionType + "/" + id, Key: "delegation-question:" + id,
		}, now, platform.Recipient{Member: fmt.Sprint(question["requester"])})
	}
}

func (a *Service) continueToday(c platform.Caller, sub *pb.Submission, d Delegation, day string, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	ac := a.host.Automation(c, runtimeprotocol.AgentApp)
	member, _ := a.host.Member(d.OnBehalf)
	return a.authority.Receive(c, sub, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		return func(r *pb.ChangeRecord) {
			d.ContinuedOn = day
			ac.Put(r, d)
			events, _, _ := platform.Find[DelegationEvent](ac, platform.Query{Sort: []string{"seq"}})
			for _, ev := range events {
				if at := slices.Index(ev.Paused, d.Name); at >= 0 && member.Today(ev.ReceivedAt) == day {
					if _, held, _ := a.enqueueDelegationEvent(c, r, d, ev, nil, "", now); !held {
						ev.Paused = slices.Delete(ev.Paused, at, at+1)
						ac.Put(r, ev)
					}
				}
			}
		}, nil
	})
}

func (a *Service) receiveAnswerResume(c platform.Caller, sub *pb.Submission, d Delegation, ans DelegationAnswer, session string, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	ac := a.host.Automation(c, runtimeprotocol.AgentApp)
	return a.authority.Receive(c, sub, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		return func(r *pb.ChangeRecord) {
			seq := a.nextEventSeq(ac)
			ev := DelegationEvent{
				Record:     platform.Record{ID: fmt.Sprintf("ev-%d", seq)},
				Seq:        seq,
				ExternalID: sub.GetIdempotencyKey(),
				Source:     "platform",
				SourceName: "platform",
				EventType:  "delegation." + d.Name + ".answer",
				Summary:    "Answered: " + ans.Title,
				Detail:     "资料:\n{}",
				Hops:       0,
				Routed:     []string{d.Name},
				ReceivedAt: now,
			}
			ac.Put(r, ev)
			a.enqueueDelegationEvent(c, r, d, ev, []DelegationAnswer{ans}, session, now)
		}, nil
	})
}

func (a *Service) SweepDelegations(now time.Time, read runtimeprotocol.AgentReads, submit func(platform.Member, *pb.Submission, time.Time) (*pb.ChangeRecord, *platform.Error)) {
	if a.host == nil {
		return
	}
	var delegations []Delegation
	var findErr error
	a.reading(read, func(_ *Service, c platform.Caller) {
		delegations, _, findErr = platform.Find[Delegation](c, platform.Query{Domain: activeDelegationsDomain, Sort: []string{"id"}})
	})
	if findErr != nil {
		return
	}
	for _, d := range delegations {
		if d.State != "active" || (d.Trigger.Kind != "due" && d.Trigger.Kind != "schedule") {
			continue
		}
		if !d.LastSweep.IsZero() && now.Sub(d.LastSweep) < time.Minute {
			continue
		}
		actor := platform.Member{ID: "app:" + runtimeprotocol.AgentApp, Tenant: a.tenant, Roles: map[string]string{runtimeprotocol.AgentApp: runtimeprotocol.AgentAdmin}}
		sub := &pb.Submission{
			TenantId:       a.tenant,
			PrincipalId:    actor.ID,
			Authority:      runtimeprotocol.AgentApp,
			IdempotencyKey: fmt.Sprintf("auto-sweep:%s:%d", d.ID, now.Unix()/60),
			Target:         &pb.EntityRef{Type: runtimeprotocol.DelegationType, Id: d.ID},
			Schema:         &pb.SchemaRef{Name: runtimeprotocol.SchemaDelegationSweep, Version: 1},
			Payload:        []byte("{}"),
		}
		_, _ = submit(actor, sub, now)
	}
}

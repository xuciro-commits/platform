package authoring

import (
	"encoding/json"
	"fmt"
	"platformserver/kernel/protocol"
	"slices"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
	actioncatalog "platformserver/services/actions/catalog"
	automateowner "platformserver/services/automate"
	"platformserver/services/resources/publication"
)

type Owner struct {
	resolver publication.Resolver
	env      publication.AutomationEnvironment
}

func New(env publication.AutomationEnvironment, resolver publication.Resolver) publication.AutomationAuthoring {
	return &Owner{env: env, resolver: resolver}
}

func (o *Owner) ProcessEntity() platform.RecordType {
	return platform.RecordType{Type: protocol.ProcessType, Title: "Process", Plural: "Processes", Model: protocol.Process{}, Display: "title", Description: "Typed capability blocks compiled to the platform's native flow.",
		Scope:    platform.Scope{Default: platform.ScopeNone, Levels: map[string]string{Builder: platform.ScopeTenant}},
		Standard: platform.Standard{Create: true, Edit: true, Archive: true, Roles: []string{Builder}, Capability: "processes"},
		Lifecycle: &platform.Lifecycle{Field: "state", Initial: "draft", States: []platform.State{{Name: "draft", Title: "Draft", Tone: "warning"}, {Name: "published", Title: "Published", Tone: "success"}},
			Actions: []platform.ActionType{{
				Name:       "publish",
				Title:      "Publish",
				Roles:      []string{Builder},
				Capability: "processes",
				Parameters: []platform.Field{},
				Criteria:   platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"draft", "published"}}},
				Rules:      []platform.ActionRule{{Function: o.publishProcess}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"published"}}}},
			},
				{
					Name:       "run",
					Title:      "Run",
					Roles:      []string{Builder},
					Capability: "processes",
					Parameters: []platform.Field{{Name: "subject", Type: "string", Description: "Record to run the automation on"}, {Name: "key", Type: "string", Description: "Stable run key"}, {Name: "input", Type: "string", Description: "Typed JSON input"}},
					Criteria:   platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"published"}}},
					Rules:      []platform.ActionRule{{Function: o.runProcess}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"published"}}}},
				},
				{
					Name:       "pause",
					Title:      "Pause",
					Roles:      []string{Builder},
					Capability: "processes",
					Parameters: []platform.Field{{Name: "reason", Type: "string"}},
					Criteria:   platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"published"}}},
					Rules: []platform.ActionRule{{Function: func(_ platform.Caller, record any, raw json.RawMessage, _ time.Time) *platform.Error {
						var input struct {
							Reason string `json:"reason"`
						}
						_ = json.Unmarshal(raw, &input)
						record.(*protocol.Process).PauseReason = input.Reason
						record.(*protocol.Process).Paused = true
						return nil
					}}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"published"}}}},
				},
				{
					Name:       "resume",
					Title:      "Resume",
					Roles:      []string{Builder},
					Capability: "processes",
					Parameters: []platform.Field{},
					Criteria:   platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"published"}}},
					Rules: []platform.ActionRule{{Function: func(c platform.Caller, record any, _ json.RawMessage, now time.Time) *platform.Error {
						current := record.(*protocol.Process)
						installed, _ := readPublished[protocol.Process](current.Published)
						if reason := o.automationOwnerRefusal(c, current.ID, installed, now); reason != nil {
							return reason
						}
						record.(*protocol.Process).PauseReason = ""
						record.(*protocol.Process).Paused = false
						return nil
					}}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"published"}}}},
				}}}}
}

func (o *Owner) ProcessActions() []platform.Action {
	return actioncatalog.EntityActions(o.ProcessEntity())
}

func (o *Owner) Entities() []platform.RecordType {
	return []platform.RecordType{o.ProcessEntity()}
}

func (o *Owner) QualifiedName(name string) string {
	return o.env.AppID() + "." + name
}

func (o *Owner) Inventory() ([]protocol.Process, error) {
	c := o.env.Host().Automation(platform.Caller{}, o.env.AppID())
	return readInventory[protocol.Process](c, "process")
}

func (o *Owner) Check(c platform.Caller, p protocol.Process) *platform.Error {
	models, err := o.env.Objects(c)
	if err != nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "The object inventory cannot be checked")
	}
	source := platform.RecordType{}
	if installed, ok := o.env.InstalledObject(p.Object); ok {
		source = installed
	}
	for _, model := range models {
		if model.Type == p.Object {
			source = model
		}
	}
	return o.checkFlow(p, source, models, c.Rules())
}

func (o *Owner) CheckDraft(c platform.Caller, record protocol.Process, source platform.RecordType, models []platform.RecordType, member platform.Member, validate bool) (protocol.Process, platform.AssetRef, platform.AssetRef, bool, error) {
	prior, hadPrior := readPublished[protocol.Process](record.Published)
	priorRef := platform.AssetRef{}
	if hadPrior {
		priorRef = platform.AssetRef{App: o.env.AppID(), Kind: platform.AssetFlow, Name: o.QualifiedName(prior.Name)}
	}
	nextRef := platform.AssetRef{App: o.env.AppID(), Kind: platform.AssetFlow, Name: o.QualifiedName(record.Name)}
	if err := o.checkFlow(record, source, models); err != nil {
		return protocol.Process{}, priorRef, nextRef, hadPrior, fmt.Errorf("%s", err.Message)
	}
	if record.Version >= 64 {
		return protocol.Process{}, priorRef, nextRef, hadPrior, fmt.Errorf("a process may retain at most 64 published versions")
	}
	record.Version++
	if record.Manual {
		record.Scheduler = ""
	} else {
		record.Scheduler = member.ID
	}
	if validate {
		if o.env.Host().BuildProcesses() == nil {
			return protocol.Process{}, priorRef, nextRef, hadPrior, fmt.Errorf("this tenant runs no processes")
		}
		if err := o.validate(record); err != nil {
			return protocol.Process{}, priorRef, nextRef, hadPrior, err
		}
	}
	record.State = "published"
	record.Published = processImage(record)
	record.Versions = append(slices.Clone(record.Versions), record.Published)
	return record, priorRef, nextRef, hadPrior, nil
}

func (o *Owner) checkFlow(p protocol.Process, entity platform.RecordType, objects []platform.RecordType, engines ...platform.RuleEngine) *platform.Error {
	plans, err := o.Inventory()
	if err != nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "The process inventory cannot be checked")
	}
	for _, other := range plans {
		installed, _ := readPublished[protocol.Process](other.Published)
		if other.ID != p.ID && (other.Name == p.Name || installed.Name == p.Name) {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "The process name {name} is already used", p.Name)
		}
	}
	return o.checkFlowOn(p, entity, objects, engines...)
}

func (o *Owner) checkFlowOn(p protocol.Process, entity platform.RecordType, objects []platform.RecordType, engines ...platform.RuleEngine) *platform.Error {
	lookup := ProcessLookup{
		App:           o.env.AppID(),
		Entity:        o.env.Entity,
		Action:        o.env.Host().Action,
		Function:      o.env.Host().Function,
		Operation:     o.env.Host().Operation,
		Query:         o.env.Query,
		ValidateQuery: o.env.ValidateQuery,
	}
	return CheckProcess(p, entity, lookup, objects, engines...)
}

func (o *Owner) publishProcess(c platform.Caller, record any, _ json.RawMessage, _ time.Time) *platform.Error {
	var p *protocol.Process
	switch value := record.(type) {
	case *protocol.Process:
		p = value
	default:
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	procs := o.env.Host().BuildProcesses()
	if procs == nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This tenant runs no processes")
	}
	if !c.Replaying {
		source, _ := o.env.InstalledObject(p.Object)
		if err := o.checkFlow(*p, source, nil, c.Rules()); err != nil {
			return err
		}
		if err := o.env.CheckIntake(c, *p); err != nil {
			return err
		}
	}
	if p.Version >= 64 {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "A process may retain at most 64 published versions")
	}
	p.Version++
	if p.Manual {
		p.Scheduler = ""
	} else {
		p.Scheduler = c.ID
	}
	fl := o.Flow(*p)
	if c.Staging() {
		if err := procs.Validate(o.env.Application(), fl); err != nil {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
		}
	} else if err := procs.Install(o.env.Application(), fl); err != nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
	}
	p.Published = processImage(*p)
	p.Versions = append(p.Versions, p.Published)
	return nil
}

func (o *Owner) runProcess(c platform.Caller, record any, raw json.RawMessage, now time.Time) *platform.Error {
	var p *protocol.Process
	switch value := record.(type) {
	case *protocol.Process:
		p = value
	default:
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	if p.Paused {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The process is paused")
	}
	installed, ok := readPublished[protocol.Process](p.Published)
	if !ok || !installed.Manual && installed.Kind != "automation" || installed.Continuous != nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Publish an automation or manual workflow before running it")
	}
	var request struct {
		Subject string `json:"subject"`
		Key     string `json:"key"`
		Input   string `json:"input"`
	}
	if json.Unmarshal(raw, &request) != nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Use a stable key and JSON input")
	}
	if request.Key == "" {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A manual run needs a stable key")
	}
	if installed.Kind == "automation" {
		if refusal := o.automationOwnerRefusal(c, p.ID, installed, now); refusal != nil {
			return refusal
		}
		member, _ := o.env.Host().Member(installed.Scheduler)
		c = o.env.Host().Caller(c, member, o.env.AppID())
	}
	if installed.Object != "" {
		if request.Subject == "" {
			if installed.Kind == "automation" {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose a subject record to run this automation")
			}
			request.Subject = request.Key
		}
		if _, refusal := c.ReadRecord(installed.Object, request.Subject, now); refusal != nil {
			return refusal
		}
	}
	input := installed.Input
	if installed.Every != "" && request.Input == "" {
		input = platform.Raw(map[string]string{"period": "manual:" + request.Key})
	}
	if request.Input != "" {
		input = json.RawMessage(request.Input)
	}
	if len(input) == 0 {
		input = json.RawMessage("{}")
	}
	if installed.InputSchema != nil && request.Input != "" {
		if err := installed.InputSchema.Validate(input, 64<<10); err != nil {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
		}
	}
	start, ok := o.env.Host().BuildProcesses().(interface {
		StartManual(platform.Caller, string, string, int, string, string, json.RawMessage, time.Time) *platform.Error
	})
	if !ok {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This tenant runs no manual processes")
	}
	return start.StartManual(c, o.env.AppID(), installed.Name, installed.Version, request.Key, request.Subject, input, now)
}

func (o *Owner) Flow(p protocol.Process) platform.Flow {
	execution := ProcessExecution{
		App:            o.env.AppID(),
		FunctionAction: o.env.FunctionCallAction(),
		FunctionResult: o.env.FunctionResult,
		StateField:     "state",
		Refused: func(c platform.Caller, refusal *platform.Error, now time.Time) {
			if p.Kind == "automation" || !p.Manual {
				o.pauseAutomation(c, p.ID, "The automation owner is no longer authorized", now)
			}
		},
		Notify: func(c platform.Caller, r *platform.Run, step string, n protocol.NotificationEffect, subject json.RawMessage) (json.RawMessage, *platform.Error) {
			member, ok := o.env.Host().Member(r.OnBehalf)
			if !ok {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The initiating member is no longer available")
			}
			info, _ := o.env.Entity(p.Object)
			return automateowner.Notify(o.env.Host().Caller(c, member, o.env.AppID()), r, step, n, p.Object, info.Display, subject, r.Now), nil
		},
		Balance: func(c platform.Caller, r *platform.Run, field string, rule protocol.BalanceRule) (string, *platform.Error) {
			member, ok := o.env.Host().Member(r.OnBehalf)
			if !ok {
				return "", platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The initiating member is no longer available")
			}
			info, _ := o.env.Entity(p.Object)
			return automateowner.Balance(o.env.Host().Caller(c, member, o.env.AppID()), info, field, rule, o.env.Host().Holding(rule.App, rule.Role))
		},
		Paused: func(c platform.Caller) bool {
			current, ok := platform.Get[protocol.Process](o.env.Host().Automation(c, o.env.AppID()), p.ID)
			return ok && current.Paused
		},
		ContinuousEnabled: func(c platform.Caller) bool {
			if p.ID == "" || p.Version < 1 {
				return false
			}
			current, ok := platform.Get[protocol.Process](o.env.Host().Automation(c, o.env.AppID()), p.ID)
			return ok && current.State == "published" && current.Version == p.Version && current.Name == p.Name
		},
		Subject: func(c platform.Caller, r *platform.Run) (json.RawMessage, *platform.Error) {
			member, ok := o.env.Host().Member(r.OnBehalf)
			if !ok {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The initiating member is no longer available")
			}
			raw, err := o.env.Host().Caller(c, member, o.env.AppID()).ReadRecord(p.Object, processSubject(p.Object, r), r.Now)
			if err == nil {
				var fields map[string]json.RawMessage
				info, known := o.env.Entity(p.Object)
				if known && json.Unmarshal(raw, &fields) == nil {
					for name := range fields {
						if _, declared := info.Field(name); declared {
							r.Sources = append(r.Sources, p.Object+"/"+processSubject(p.Object, r)+"#"+name)
						}
					}
				}
			}
			return raw, err
		},
		SubjectPath: func(c platform.Caller, r *platform.Run, path []string) (json.RawMessage, []string, *platform.Error) {
			member, known := o.env.Host().Member(r.OnBehalf)
			if !known {
				return nil, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The initiating member is no longer available")
			}
			return o.env.Host().Caller(c, member, o.env.AppID()).ReadRecordPath(p.Object, processSubject(p.Object, r), path, r.Now)
		},
		Query: func(c platform.Caller, r *platform.Run, app, name string, version int, input json.RawMessage) (json.RawMessage, *platform.Error) {
			member, ok := o.env.Host().Member(r.OnBehalf)
			if !ok {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The initiating member is no longer available")
			}
			return o.env.Host().Caller(c, member, app).ReadQueryVersion(app, name, version, input, r.Now)
		},
	}
	if info, ok := o.env.Entity(p.Object); ok {
		execution.DisplayField = info.Display
		if p.Every == "" && !(p.Continuous != nil && p.Continuous.Intake != nil) && !p.Manual && info.Lifecycle != nil {
			execution.StateField = info.Lifecycle.Field
		}
	}
	return CompileProcess(p, execution)
}

func (o *Owner) validate(p protocol.Process) error {
	procs := o.env.Host().BuildProcesses()
	if procs == nil {
		return fmt.Errorf("this tenant runs no processes")
	}
	return procs.Validate(o.env.Application(), o.Flow(p))
}

func (o *Owner) Install(c platform.Caller, p protocol.Process) error {
	procs := o.env.Host().BuildProcesses()
	if procs == nil {
		return fmt.Errorf("this tenant runs no processes")
	}
	if err := procs.Install(o.env.Application(), o.Flow(p)); err != nil {
		return err
	}
	return nil
}

func (o *Owner) Restore() error {
	procs := o.env.Host().BuildProcesses()
	list, err := o.Inventory()
	if err != nil {
		return err
	}
	for _, p := range list {
		if len(p.Versions) == 0 {
			continue
		}
		if procs == nil {
			return fmt.Errorf("published process %s needs the flow app", p.ID)
		}
		image, _ := json.Marshal(p)
		if _, err := ReadProcessImage(image); err != nil {
			return err
		}
		for _, raw := range p.Versions {
			was, ok := readPublished[protocol.Process](raw)
			if !ok {
				return fmt.Errorf("process %s: unreadable version", p.Name)
			}
			if err := procs.Install(o.env.Application(), o.Flow(was)); err != nil {
				return fmt.Errorf("process %s: %v", p.Name, err)
			}
		}
	}
	return nil
}

func (o *Owner) CheckObjectDefinition(c platform.Caller, entity, previous platform.RecordType, changed, compatible bool) error {
	procs := o.env.Host().BuildProcesses()
	if procs != nil && changed && previous.Type != "" {
		running, err := procs.HasUnboundRunningDependency(previous.Type)
		if err != nil {
			return err
		}
		if running && !compatible {
			return fmt.Errorf("finish the running processes before changing their object definition")
		}
	}
	if o.env.JointMode() {
		return nil
	}
	processes, err := o.Inventory()
	if err != nil {
		return err
	}
	for _, process := range processes {
		if process.Archived || process.Published == "" {
			continue
		}
		raw, _ := json.Marshal(process)
		installed, err := ReadProcessImage(raw)
		if err != nil {
			return err
		}
		if installed.Object != entity.Type && installed.Object != previous.Type {
			continue
		}
		if problem := o.checkFlowOn(installed, entity, nil); problem != nil {
			return fmt.Errorf("%s", problem.Message)
		}
	}
	return nil
}

func processImage(p protocol.Process) string {
	p.Paused = false
	p.PauseReason = ""
	p.Published = ""
	p.Versions = nil
	return string(platform.Raw(p))
}

func readPublished[T any](raw string) (T, bool) {
	var out T
	if raw == "" || json.Unmarshal([]byte(raw), &out) != nil {
		return out, false
	}
	return out, true
}

func readInventory[T any](c platform.Caller, label string) ([]T, error) {
	var all []T
	for {
		rows, count, err := platform.Find[T](c, platform.Query{Limit: 500, Offset: len(all), Sort: []string{"id"}})
		if err != nil {
			return nil, err
		}
		if count > 1000 {
			return nil, fmt.Errorf("builder release inventory exceeds 1000 definitions of one kind")
		}
		all = append(all, rows...)
		if len(all) >= count {
			return all, nil
		}
		if len(rows) == 0 {
			return nil, fmt.Errorf("builder definition inventory is incomplete")
		}
	}
}

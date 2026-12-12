package authoring

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"platformserver/kernel/protocol"
	"reflect"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

type Proposal struct {
	run        protocol.FunctionRun
	binding    platform.ProposalAdoption
	amendments json.RawMessage
}

func (o *Owner) PrepareProposal(c platform.Caller, r *pb.ChangeRecord, txn *platform.BusinessTxn, entity platform.RecordType, now time.Time) (protocol.TransactionProposal, *platform.Error) {
	p, err := o.prepareProposal(c, r, txn, entity, now)
	if err != nil {
		return protocol.TransactionProposal{}, err
	}
	return protocol.TransactionProposal{Apply: p.Apply, Finish: p.Finish}, nil
}

func (o *Owner) prepareProposal(c platform.Caller, r *pb.ChangeRecord, txn *platform.BusinessTxn, entity platform.RecordType, now time.Time) (*Proposal, *platform.Error) {
	if entity.Lifecycle == nil {
		return nil, nil
	}
	name := strings.TrimPrefix(r.GetSubmission().GetSchema().GetName(), txn.Subject+".")
	var action *platform.ActionType
	for i := range entity.Lifecycle.Actions {
		if entity.Lifecycle.Actions[i].Name == name {
			action = &entity.Lifecycle.Actions[i]
			break
		}
	}
	if action == nil || action.Adoption == nil {
		return nil, nil
	}
	fail := func(message string) (*Proposal, *platform.Error) {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, message)
	}
	if c.Simulating() {
		return fail("Proposal adoption does not execute in isolated trials")
	}
	if !c.Replaying && c.IsAI() && action.Approval != nil {
		return fail("A checkpointed proposal must be adopted through its human approval path")
	}
	var values map[string]json.RawMessage
	if json.Unmarshal(r.GetSubmission().GetPayload(), &values) != nil {
		return fail("Adoption inputs are invalid")
	}
	binding := *action.Adoption
	var id string
	if json.Unmarshal(values[binding.Input], &id) != nil || id == "" {
		return fail("Choose a retained proposal for this action")
	}
	visible, problem := c.ReadRecord(protocol.FunctionCallType, id, now)
	var readable protocol.FunctionRun
	if problem != nil || json.Unmarshal(visible, &readable) != nil || readable.Withheld || readable.Output == "" {
		return fail("The proposal and its current sources must be readable")
	}
	run, ok := platform.Get[protocol.FunctionRun](c, id)
	if !ok || run.State != "ready" || run.Contract.Proposal == nil || run.Decision != "pending" || run.Source != txn.Subject+"/"+r.GetSubmission().GetTarget().GetId() || run.Function != binding.Function.Name || cmp.Or(run.App, o.env.App()) != cmp.Or(binding.Function.App, o.env.App()) || binding.Function.Version != 0 && run.Version != binding.Function.Version {
		return fail("The proposal is not pending for this action and source")
	}
	if run.ExpiresAt.IsZero() || !now.Before(run.ExpiresAt) {
		return fail("The proposal has expired")
	}
	if len(run.SourceValues) != len(run.Contract.Fields) {
		return fail("The proposal has no accepted input evidence")
	}
	for _, field := range run.Contract.Fields {
		current, _, problem := c.ReadRecordPath(txn.Subject, r.GetSubmission().GetTarget().GetId(), []string{field}, now)
		if problem != nil || string(current) != string(run.SourceValues[field]) {
			return fail("The proposal source changed; request a new proposal")
		}
	}

	var output map[string]json.RawMessage
	if run.Contract.ValidateOutput([]byte(run.Output)) != nil || json.Unmarshal([]byte(run.Output), &output) != nil {
		return fail("The retained proposal output is invalid")
	}
	policy := run.Contract.Proposal
	if NeedsHandover(run) && !c.Holds(o.env.App(), policy.HandoffRole) {
		checkpoint := action.Approval != nil && slices.ContainsFunc(action.Approval.Levels, func(level platform.ApprovalLevel) bool {
			return level.AppRole == policy.HandoffRole
		})
		if !checkpoint {
			return fail("This proposal needs its designated reviewer or approval checkpoint")
		}
	}
	if err := binding.CheckMapping(run.Contract, action.Parameters); err != nil {
		return fail(err.Error())
	}
	amendments := map[string]json.RawMessage{}
	for _, mapping := range binding.Mapping {
		if string(values[mapping.Input]) != string(output[mapping.Output]) {
			amendments[mapping.Input] = values[mapping.Input]
		}
	}
	return &Proposal{run: run, binding: binding, amendments: platform.Raw(amendments)}, nil
}

func (p *Proposal) Finish(c platform.Caller, r *pb.ChangeRecord, now time.Time) *platform.Error {
	if p == nil {
		return nil
	}
	run := p.run
	run.Decision = "adopted"
	run.DecidedBy = c.ID
	run.DecidedAt = now
	run.AdoptedAction = r.GetSubmission().GetSchema().GetName()
	run.AdoptedChange = r.GetChangeId()
	authorization, _ := protocol.CanonicalDigest([]any{c.ID, c.Tenant, c.Roles, c.Grants, c.Scopes, c.Status})
	if run.TrainingAuthorization != authorization {
		run.TrainingAuthorization = ""
	}
	run.TrainingSources = map[string]uint32{}
	for _, ref := range run.Sources {
		typ, id, ok := strings.Cut(strings.Split(ref, "#")[0], "/")
		if !ok {
			continue
		}
		raw, problem := c.ReadRecord(typ, id, now)
		if problem != nil {
			continue
		}
		var header struct {
			Revision uint32 `json:"revision"`
		}
		_ = json.Unmarshal(raw, &header)
		run.TrainingSources[strings.Split(ref, "#")[0]] = header.Revision
	}

	run.Amendments = p.amendments
	if NeedsHandover(run) {
		if err := c.Assign(r, platform.Assignment{Key: "proposal:" + run.ID, Close: true}); err != nil {
			return err
		}
	}
	return c.Put(r, run)
}

func (p *Proposal) Apply(entity platform.RecordType, info platform.RecordTypeInfo, changed map[string]any, extra []string) (platform.RecordType, map[string]any) {
	if p == nil {
		return entity, changed
	}
	payload := maps.Clone(changed)
	generated := map[string]any{}
	for name, value := range changed {
		if field, ok := info.Field(name); ok && field.ReadOnly && field.SourceType == "generated" {
			generated[name] = value
			delete(payload, name)
		}
	}
	compute := entity.ComputeAt
	entity.ComputeAt = func(c platform.Caller, record, previous any, at time.Time) *platform.Error {
		reflectRecord := reflect.ValueOf(record).Elem()
		for name, value := range generated {
			field, _ := info.Field(name)
			if err := assignProposalField(reflectRecord.FieldByIndex(field.Index), value); err != nil {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
			}
		}
		if compute != nil {
			if err := compute(c, record, previous, at); err != nil {
				return err
			}
		}
		sources := append(slices.Clone(p.run.Sources), extra...)
		sources = append(sources, protocol.FunctionCallType+"/"+p.run.ID+"#output")
		slices.Sort(sources)
		sources = slices.Compact(sources)
		for field := range changed {
			destination := reflectRecord.FieldByName("AISources" + proposalGoName(field))
			if destination.IsValid() && destination.CanSet() {
				destination.Set(reflect.ValueOf(sources))
			}
		}
		return nil
	}
	return entity, payload
}

func assignProposalField(field reflect.Value, value any) error {
	if !field.IsValid() {
		return fmt.Errorf("no such field")
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	target := reflect.New(field.Type())
	if err := json.Unmarshal(raw, target.Interface()); err != nil {
		return fmt.Errorf("%v does not fit a %s", value, field.Type())
	}
	field.Set(target.Elem())
	return nil
}

func proposalGoName(name string) string {
	return strings.ToUpper(name[:1]) + name[1:]
}

type stagedOperationProposal struct {
	Engine       string                       `json:"engine"`
	App          string                       `json:"app"`
	Function     string                       `json:"function"`
	Title        string                       `json:"title,omitempty"`
	Version      int                          `json:"version,omitempty"`
	Member       string                       `json:"member"`
	Definition   string                       `json:"definition,omitempty"`
	Dependencies string                       `json:"dependencies,omitempty"`
	InputHash    string                       `json:"inputHash,omitempty"`
	Release      string                       `json:"release,omitempty"`
	Sources      []string                     `json:"sources,omitempty"`
	Output       string                       `json:"output"`
	FileRef      string                       `json:"fileRef,omitempty"`
	SHA256       string                       `json:"sha256,omitempty"`
	Size         int                          `json:"size,omitempty"`
	Summary      platform.EditProposalSummary `json:"summary"`
}

func (o *Owner) answerOperationProposal(c platform.Caller, app platform.Service, effect platform.Effect, out platform.Outcome, now time.Time) *platform.Error {
	if out.Result != "delivered" || len(out.Answer) == 0 {
		return nil
	}
	var env platform.EditProposalEnvelope
	isRef := bytes.Contains(out.Answer, []byte(platform.EditProposalRefVersion)) && json.Unmarshal(out.Answer, &env) == nil && env.Kind == platform.EditProposalRefVersion
	var inline platform.EditProposal
	isInline := !isRef && bytes.Contains(out.Answer, []byte(platform.EditProposalVersion))
	if isInline {
		var ok bool
		inline, ok = platform.ParseEditProposal(out.Answer, platform.MaxInlineProposalBytes)
		if !ok {
			return nil
		}
	}
	if !isRef && !isInline {
		return nil
	}
	var binding struct {
		Definition platform.Operation     `json:"definition"`
		Call       platform.OperationCall `json:"call"`
		Member     string                 `json:"member"`
	}
	if json.Unmarshal([]byte(effect.Body), &binding) != nil || binding.Member == "" {
		return nil
	}
	o.env.AddActions(functionCallActions(o.env.AllRoles())...)
	stage := stagedOperationProposal{
		Engine:       "compute",
		App:          cmp.Or(effect.App, o.env.App()),
		Function:     binding.Definition.Name,
		Title:        cmp.Or(binding.Definition.Title, binding.Definition.Name),
		Version:      binding.Call.Version,
		Member:       binding.Member,
		Definition:   binding.Call.Definition,
		Dependencies: binding.Call.Dependencies,
		InputHash:    binding.Call.InputHash,
		Release:      binding.Call.Release,
		Sources:      slices.Clone(binding.Call.Sources),
		Output:       string(out.Answer),
	}
	if isRef {
		stage.FileRef = env.FileRef
		stage.SHA256 = env.SHA256
		stage.Size = env.Size
		stage.Summary = env.Summary
	} else {
		sum := sha256.Sum256(out.Answer)
		stage.SHA256 = hex.EncodeToString(sum[:])
		stage.Size = len(out.Answer)
		stage.Summary = platform.SummarizeEditProposal(inline)
	}
	payload, _ := json.Marshal(stage)
	_, err := platform.Decide(c, app, &pb.Submission{
		TenantId:       c.Tenant,
		PrincipalId:    c.ID,
		Authority:      o.env.App(),
		IdempotencyKey: "proposal-stage:" + effect.ID,
		Target:         &pb.EntityRef{Type: protocol.FunctionCallType, Id: effect.ID},
		Schema:         &pb.SchemaRef{Name: protocol.SchemaProposalStage, Version: 1},
		Payload:        payload,
	}, now)
	return err
}

func (o *Owner) submitProposalStage(c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	return o.env.Ledger().Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		if !c.Automation {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Batch proposals are staged only by settled solver runs")
		}
		id := s.GetTarget().GetId()
		if _, exists := platform.Get[protocol.FunctionRun](c, id); exists {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
		}
		var stage stagedOperationProposal
		if json.Unmarshal(s.GetPayload(), &stage) != nil || stage.Member == "" || stage.Function == "" || stage.Summary.Total < 1 {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		return func(r *pb.ChangeRecord) {
			due := now.Add(24 * time.Hour)
			summary := stage.Summary
			run := protocol.FunctionRun{
				Record:          platform.Record{ID: id},
				Engine:          cmp.Or(stage.Engine, "compute"),
				App:             cmp.Or(stage.App, o.env.App()),
				Function:        stage.Function,
				Version:         stage.Version,
				Member:          stage.Member,
				State:           "ready",
				Decision:        "pending",
				ExpiresAt:       due,
				Output:          stage.Output,
				FileRef:         stage.FileRef,
				OutputSHA256:    stage.SHA256,
				OutputSize:      stage.Size,
				ProposalSummary: &summary,
				Definition:      stage.Definition,
				Dependencies:    stage.Dependencies,
				InputHash:       stage.InputHash,
				Release:         stage.Release,
				Sources:         slices.Clone(stage.Sources),
			}
			_ = c.Assign(r, platform.Assignment{
				Title: "Review batch proposal: " + cmp.Or(stage.Title, stage.Function),
				Ref:   "read:proposal:" + run.Engine + ":" + id,
				To:    []platform.Recipient{{Member: stage.Member}},
				Due:   due,
				Key:   "proposal:" + id,
			})
			c.Put(r, run)
		}, nil
	})
}

func (o *Owner) submitProposalAdopt(c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	return o.env.Ledger().Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		raw, err := c.ReadRecord(protocol.FunctionCallType, s.GetTarget().GetId(), now)
		var visible protocol.FunctionRun
		run, ok := platform.Get[protocol.FunctionRun](c, s.GetTarget().GetId())
		if err != nil || json.Unmarshal(raw, &visible) != nil || visible.Withheld || !ok || run.ProposalSummary == nil || run.State != "ready" {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The batch proposal is not available for adoption")
		}
		if c.ID != run.Member && !c.Holds(o.env.App(), "builder") && !slices.Contains(run.Reviewers, c.ID) {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The batch proposal is not available for adoption")
		}
		if run.Decision != "pending" {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This batch proposal has already been decided")
		}
		return func(r *pb.ChangeRecord) {
			run.Decision = "adopted"
			run.DecidedBy = c.ID
			run.DecidedAt = now
			run.AdoptedAction = "composite"
			run.AdoptedChange = r.GetChangeId()
			_ = c.Assign(r, platform.Assignment{Key: "proposal:" + run.ID, Close: true})
			c.Put(r, run)
		}, nil
	})
}

package runtime

import (
	"encoding/json"
	"fmt"
	"maps"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
	actioncatalog "platformserver/services/actions/catalog"
	"platformserver/services/resources/publication"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	ID                        = runtimeprotocol.FlowApp
	InstanceType              = runtimeprotocol.FlowInstanceType
	Admin                     = "admin"
	SchemaFlowStart           = "flow.instance.start"
	SchemaFlowStep            = "flow.instance.step"
	SchemaFlowBatch           = "flow.instance.batch"
	SchemaFlowRetry           = "flow.instance.retry"
	SchemaFlowSkip            = "flow.instance.skip"
	SchemaFlowStop            = "flow.instance.cancel"
	SchemaFlowResume          = "flow.instance.resume"
	SchemaFlowRetire          = "flow.instance.retire"
	SchemaFlowReplay          = "flow.dead-letter.replay"
	SchemaFlowMove            = "flow.instance.move"
	SchemaFlowArtifactCleanup = "flow.instance.artifact-cleanup"
	stepAttempts              = 5
	Compensate                = platform.Compensate
)

type FlowInstance = runtimeprotocol.FlowInstance

type Token = runtimeprotocol.FlowToken

type LoopFrame = runtimeprotocol.FlowLoopFrame

type UndoEntry = runtimeprotocol.FlowUndoEntry

type TraceLine = runtimeprotocol.FlowTraceLine

type flowDef struct {
	app string
	platform.Flow
	steps map[string]*platform.Step
}

type Flows struct {
	resolver     publication.Resolver
	mu           sync.Mutex
	host         runtimeprotocol.FlowHost
	authority    platform.Authority
	authorities  platform.Authorities
	defs         map[string][]*flowDef
	chosen, pins map[string]int
}

var _ ContinuousFlowOwner = (*Flows)(nil)

var _ runtimeprotocol.OwnerAttacher = (*Flows)(nil)

func (f *Flows) version(c platform.Caller, flow string) (*flowDef, *platform.Error) {
	if c.Replaying {
		if v, ok := f.pins[flow]; ok {
			if d := f.def(flow, v); d != nil {
				return d, nil
			}
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
	}
	d, ok := f.latest(flow)
	if !ok {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	if f.chosen == nil {
		f.chosen = map[string]int{}
	}
	f.chosen[flow] = d.Version
	return d, nil
}

func (f *Flows) AttachFlow(h runtimeprotocol.FlowHost) { f.host = h }

func (f *Flows) AttachOwner(bindings runtimeprotocol.OwnerBindings) { f.AttachFlow(bindings.Flow) }

func New(tenant string, authorities platform.Authorities, resolver publication.Resolver) *Flows {
	admin := []string{Admin}
	var actions []platform.Action
	for _, e := range flowEntities() {
		if e.Type == InstanceType {
			actions = append(actions, actioncatalog.EntityActions(e)...)
		}
	}
	byHost := "Made by the host as the flow runs."
	actions = append(actions,
		platform.Action{Schema: SchemaFlowStart, Target: InstanceType, Capability: "flows", Title: "Start flow", Description: byHost, Payload: []platform.Field{}, Roles: admin},
		platform.Action{Schema: SchemaFlowStep, Target: InstanceType, Capability: "flows", Title: "Take step", Description: byHost, Payload: []platform.Field{}, Roles: admin},
		platform.Action{Schema: SchemaFlowBatch, Target: InstanceType, Capability: "flows", Title: "Accept source batch", Description: byHost, Automation: true,
			Payload: []platform.Field{{Name: "batch", Type: "text", Required: true}, {Name: "digest", Type: "text", Required: true}}},
		platform.Action{Schema: SchemaFlowRetry, Target: InstanceType, Capability: "flows", Title: "Retry", Payload: []platform.Field{}, Roles: admin,
			Description: "Try a stuck or waiting instance's steps again, with fresh attempts."},
		platform.Action{Schema: SchemaFlowSkip, Target: InstanceType, Capability: "flows", Title: "Skip step", Roles: admin,
			Description: "Leave the step a stuck path is at, as if it had ended, and go on.", Payload: []platform.Field{{Name: "token", Type: "integer", Required: true, Description: "The path"}}},
		platform.Action{Schema: SchemaFlowStop, Target: InstanceType, Capability: "flows", Title: "Cancel", Payload: []platform.Field{}, Roles: admin,
			Description: "Stop a running instance; its open tasks close. Nothing is undone."},
		platform.Action{Schema: SchemaFlowResume, Target: InstanceType, Capability: "flows", Title: "Resume continuous flow", Payload: []platform.Field{}, Roles: admin,
			Description: "Continue a stopped stream from its accepted source checkpoint and retained version."},
		platform.Action{Schema: SchemaFlowRetire, Target: InstanceType, Capability: "flows", Title: "Retire continuous state", Payload: []platform.Field{}, Roles: admin,
			Description: "Release a terminal stream's frame and checkpoint; this permanently ends same-version resumption."},
		platform.Action{Schema: SchemaFlowReplay, Target: "flow.dead-letter", Capability: "flows", Title: "Replay dead letter", Payload: []platform.Field{}, Roles: admin,
			Description: "Retry the original rejected action under current authorization and its original logical key."},
		platform.Action{Schema: SchemaFlowMove, Target: InstanceType, Capability: "flows", Title: "Move to the next version", Payload: []platform.Field{}, Roles: admin,
			Description: "Move a running instance to its flow's next version, as that version's mapping says."},
		platform.Action{Schema: SchemaFlowArtifactCleanup, Target: InstanceType, Capability: "flows", Title: "Retire superseded Flow artifacts", Payload: []platform.Field{{Name: "digest", Type: "text", Required: true}}, Automation: true,
			Description: "Acknowledge host deletion of already-superseded frame and checkpoint artifacts."})
	return &Flows{resolver: resolver, authorities: authorities, authority: authorities(tenant, ID, platform.NewCatalog(actions...), InstanceType, "flow.output", "flow.dead-letter"), defs: map[string][]*flowDef{}}
}

func flowEntities() []platform.RecordType {
	return []platform.RecordType{{Type: InstanceType, Title: "Flow instance", Model: FlowInstance{}, Display: "title",
		Scope:   platform.Scope{Participants: func(record any) []string { return []string{record.(FlowInstance).OnBehalf} }},
		Derived: []platform.Derivation{{From: "sources", Fields: []string{"data", "outputs", "tokens", "trace", "answer", "batch"}}}, Withheld: "withheld"},
		{Type: "flow.output", Title: "Flow output", Model: runtimeprotocol.FlowOutput{}, Display: "name",
			Scope:   platform.Scope{Participants: func(record any) []string { return []string{record.(runtimeprotocol.FlowOutput).OnBehalf} }},
			Derived: []platform.Derivation{{From: "sources", Fields: []string{"value"}}}, Withheld: "withheld"},
		{Type: "flow.dead-letter", Title: "Flow dead letter", Model: runtimeprotocol.FlowDeadLetterAsset{}, Display: "instance",
			Scope:   platform.Scope{Participants: func(record any) []string { return []string{record.(runtimeprotocol.FlowDeadLetterAsset).OnBehalf} }},
			Derived: []platform.Derivation{{From: "sources", Fields: []string{"letter", "payload", "target"}}}, Withheld: "withheld"}}
}

func (*Flows) ManifestID() string { return ID }

func (f *Flows) Manifest() platform.Manifest {
	return platform.Manifest{ID: f.ManifestID(), Title: platform.BuiltinManifestTitle(ID), Version: "1", Actions: f.authority.Catalog(), Entities: flowEntities(), Reads: []string{"flows"},
		ReadSources: map[string]string{"flows": "record"},
		Jobs:        []platform.Job{{Name: "timers", Title: "Take flows' due steps: retries, timeouts, times and conditions", Every: time.Second}}}
}

func (f *Flows) Declarations() []*pb.AuthorityDeclaration { return f.authority.Declarations() }

func (f *Flows) Authority() platform.Authority { return f.authority }

func (f *Flows) SnapshotFormat() string { return "platform.ledger.v1" }

func (f *Flows) Snapshot() (json.RawMessage, error) { return f.authority.Snapshot() }

func (f *Flows) Restore(raw json.RawMessage) error { return f.authority.Restore(raw) }

func (f *Flows) Declare(a platform.Service) error {
	m := a.Manifest()
	for _, fl := range m.Flows {
		d, err := f.check(m, fl)
		if err != nil {
			return err
		}
		f.defs[m.ID+"."+fl.Name] = append(f.defs[m.ID+"."+fl.Name], d)
	}
	return nil
}

func (f *Flows) Install(a platform.Service, fl platform.Flow) error {
	d, err := f.check(a.Manifest(), fl)
	if err != nil {
		return err
	}
	id := a.Manifest().ID + "." + fl.Name
	f.defs[id] = append(f.defs[id], d)
	return nil
}

func (f *Flows) HasPublishedFlow(id string) bool { _, ok := f.latest(id); return ok }

func (f *Flows) latest(id string) (*flowDef, bool) {
	v := f.defs[id]
	if len(v) == 0 {
		return nil, false
	}
	return v[len(v)-1], true
}

func (f *Flows) def(id string, version int) *flowDef {
	for _, d := range f.defs[id] {
		if d.Version == version {
			return d
		}
	}
	return nil
}

func (f *Flows) Versions() map[string]int {
	v := f.chosen
	f.chosen = nil
	return v
}

func (f *Flows) Pin(versions map[string]int) { f.pins = versions }

func (f *Flows) eachRunning(c platform.Caller, visit func(FlowInstance) error) error {
	live, _ := json.Marshal([]any{"|", []any{"state", "=", "running"}, "|", []any{"state", "=", "waiting"}, "|", []any{"state", "=", "compensating"}, []any{"state", "=", "stuck"}})
	for offset := 0; ; {
		rows, total, err := platform.Find[FlowInstance](c, platform.Query{Domain: live, Sort: []string{"id"}, Limit: 500, Offset: offset})
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err := visit(row); err != nil {
				return err
			}
		}
		offset += len(rows)
		if offset >= total {
			return nil
		}
		if len(rows) == 0 {
			return fmt.Errorf("cannot read all running flow instances")
		}
	}
}

func (f *Flows) running(c platform.Caller) ([]FlowInstance, *platform.Error) {
	var out []FlowInstance
	if err := f.eachRunning(c, func(x FlowInstance) error { out = append(out, x); return nil }); err != nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT, Message: err.Error()}
	}
	return out, nil
}

func (f *Flows) HasRunningDependency(typ string) (bool, error) {
	return f.hasRunningDependency(typ, false)
}

func (f *Flows) HasUnboundRunningDependency(typ string) (bool, error) {
	return f.hasRunningDependency(typ, true)
}

func (f *Flows) UnboundRunningClosures(typ string) (map[string][]string, error) {
	if f == nil || f.host == nil {
		return nil, nil
	}
	c := f.host.Automation(platform.Caller{Replaying: true}, ID)
	var out map[string][]string
	scan := scanBindings{}
	err := f.eachRunning(c, func(row FlowInstance) error {
		if row.Release != "" || row.Dependencies == "" {
			return nil
		}
		d := f.def(row.Flow, row.Version)
		if d == nil {
			return nil
		}
		depends := typ == "" || strings.HasPrefix(row.Subject, typ+"/")
		if !depends {
			binding, err := f.binding(scan, row)
			if err != nil {
				return nil
			}
			depends = slices.ContainsFunc(binding.Assets, func(ref platform.AssetRef) bool {
				return ref.Kind == platform.AssetObject && ref.Name == typ
			})
		}
		if !depends {
			return nil
		}
		ref := platform.AssetRef{App: d.app, Kind: platform.AssetFlow, Name: row.Flow}
		out = runtimeprotocol.MergeFlowClosures(out, map[string][]string{runtimeprotocol.FlowClosureKey(ref, row.Version): {row.Dependencies}})
		return nil
	})
	return out, err
}

func (f *Flows) hasRunningDependency(typ string, unboundOnly bool) (bool, error) {
	c := f.host.Automation(platform.Caller{Replaying: true}, ID)
	found := false
	scan := scanBindings{}
	err := f.eachRunning(c, func(row FlowInstance) error {
		binding, err := f.binding(scan, row)
		depends := strings.HasPrefix(row.Subject, typ+"/") || slices.ContainsFunc(binding.Assets, func(ref platform.AssetRef) bool {
			return ref.Kind == platform.AssetObject && ref.Name == typ
		})
		found = found || depends && (!unboundOnly || binding.Release == "")
		return err
	})
	return found, err
}

type FlowDefinition = platform.FlowDefinition

type FlowStep = platform.FlowStep

func (f *Flows) Read(c platform.Caller, _ string) (any, *platform.Error) {
	out := []FlowDefinition{}
	for _, id := range slices.Sorted(maps.Keys(f.defs)) {
		for _, d := range f.defs[id] {
			v := flowDefinitionOf(d)
			out = append(out, v)
		}
	}
	return out, nil
}

func (f *Flows) StartManual(c platform.Caller, app, name string, version int, key, subject string, input json.RawMessage, now time.Time) *platform.Error {
	d := f.def(app+"."+name, version)
	if d == nil || (!d.Start.Manual && d.Start.OnBehalf == "" || d.Start.Continuous) || key == "" || len(key) > 256 || len(input) > 64<<10 || !json.Valid(input) {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose an installed manual flow, bounded key and JSON input")
	}
	if !d.Start.Manual {
		key = "manual:" + key
	}
	return f.start(f.host.Automation(c, ID), d, key, input, c.ID, nil, "", subject, now, true)
}

func (f *Flows) HasDefinition(app, name string, version int) bool {
	return f.def(app+"."+name, version) != nil
}

func (f *Flows) Fork(authority platform.Authority) (platform.Service, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	defs := maps.Clone(f.defs)
	for id, versions := range defs {
		defs[id] = slices.Clone(versions)
	}
	return &Flows{host: f.host, authority: authority, authorities: f.authorities, resolver: f.resolver, defs: defs,
		chosen: maps.Clone(f.chosen), pins: maps.Clone(f.pins)}, nil
}

func (a *Flows) NewSimulationApp(tenant string) platform.Service {
	return New(tenant, a.authorities, a.resolver)
}

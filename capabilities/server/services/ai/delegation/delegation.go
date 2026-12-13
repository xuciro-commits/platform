package delegation

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
)

//go:embed i18n
var languageFiles embed.FS

var languages = platform.LoadLanguages(languageFiles, "i18n")

const (
	maxDelegationHops       = 8
	schemaDelegationPublish = runtimeprotocol.DelegationType + ".publish"
	schemaDelegationWatch   = runtimeprotocol.DelegationType + ".watch"
	readDateFields          = "delegation-date-fields"
	readStates              = "delegation-states"
)

var delegationSecret struct {
	sync.RWMutex
	key []byte
}

func UseTokenKey(key []byte) {
	delegationSecret.Lock()
	defer delegationSecret.Unlock()
	if len(key) < 32 {
		delegationSecret.key = nil
		return
	}
	delegationSecret.key = append([]byte("platform-delegation-v1|"), key...)
}

func HasTokenKey() bool {
	delegationSecret.RLock()
	defer delegationSecret.RUnlock()
	return len(delegationSecret.key) > 0
}

type Service struct {
	host        runtimeprotocol.AgentHost
	mu          sync.Mutex
	tenant      string
	authority   platform.Authority
	authorities platform.Authorities
	lastRun     *atomic.Int64
}

func New(tenant string, authorities platform.Authorities) *Service {
	actions := append([]platform.Action{}, delegationActions()...)
	actions = append(actions,
		platform.Action{
			Schema:      runtimeprotocol.SchemaRunCancel,
			Target:      runtimeprotocol.RunType,
			Capability:  "runs",
			Title:       "Stop run",
			Description: "Stop a run; what it did stays done. Anyone may stop a run on their behalf.",
			Roles:       []string{runtimeprotocol.AgentAdmin, platform.AnyMember},
			Payload:     []platform.Field{},
		},
		platform.Action{
			Schema:      runtimeprotocol.SchemaSuspend,
			Target:      runtimeprotocol.SwitchType,
			New:         true,
			Capability:  "switch",
			Title:       "Suspend agent",
			Description: "Stop an agent: active delegations pause and external decisions are refused.",
			Roles:       []string{runtimeprotocol.AgentAdmin},
			Payload:     []platform.Field{{Name: "reason", Type: "string", Description: "Why, for the audit and whom its runs were for"}},
		},
		platform.Action{
			Schema:      runtimeprotocol.SchemaResume,
			Target:      runtimeprotocol.SwitchType,
			Capability:  "switch",
			Title:       "Resume agent",
			Description: "Let a suspended agent work again.",
			Roles:       []string{runtimeprotocol.AgentAdmin},
			Payload:     []platform.Field{},
		},
	)
	return &Service{
		tenant:      tenant,
		authorities: authorities,
		lastRun:     &atomic.Int64{},
		authority: authorities(
			tenant,
			runtimeprotocol.AgentApp,
			platform.NewCatalog(actions...),
			runtimeprotocol.RunType,
			runtimeprotocol.SwitchType,
			runtimeprotocol.DelegationType,
			runtimeprotocol.DelegationWorkerType,
			runtimeprotocol.DelegationEventType,
			runtimeprotocol.DelegationJobType,
		),
	}
}

func (a *Service) AttachAgent(h runtimeprotocol.AgentHost)            { a.host = h }
func (a *Service) AttachOwner(bindings runtimeprotocol.OwnerBindings) { a.AttachAgent(bindings.Agent) }
func (a *Service) NewSimulationApp(tenant string) platform.Service    { return New(tenant, a.authorities) }
func (a *Service) Declarations() []*pb.AuthorityDeclaration           { return a.authority.Declarations() }
func (a *Service) Authority() platform.Authority                      { return a.authority }
func (a *Service) SnapshotFormat() string                             { return "platform.ledger.v1" }
func (a *Service) Snapshot() (json.RawMessage, error)                 { return a.authority.Snapshot() }
func (a *Service) Restore(raw json.RawMessage) error {
	if a.lastRun != nil {
		a.lastRun.Store(0)
	}
	return a.authority.Restore(raw)
}

func (a *Service) Fork(authority platform.Authority) (platform.Service, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return &Service{tenant: a.tenant, host: a.host, authority: authority, authorities: a.authorities, lastRun: a.lastRun}, nil
}

func (*Service) ManifestID() string { return runtimeprotocol.AgentApp }

func (a *Service) Manifest() platform.Manifest {
	return platform.Manifest{
		Languages: languages,
		ID:        a.ManifestID(),
		Title:     platform.BuiltinManifestTitle(runtimeprotocol.AgentApp),
		Version:   "1",
		Actions:   a.authority.Catalog(),
		Entities:  serviceEntities(),
		Reads:     []string{"runs", readDateFields, readStates},
		Everyone:  []string{"runs", readDateFields, readStates},
		ReadInputs: map[string][]platform.Field{
			readDateFields: {{Name: "object", Type: "string", Description: "Object type"}},
			readStates:     {{Name: "object", Type: "string", Description: "Object type"}},
		},
		Settings: []platform.Setting{
			{Name: runtimeprotocol.SettingAgentModel, Title: "Model for agents", Type: "text", Default: "", Description: "The enabled model agents call, <provider>/<model>; it must call tools. Empty: agents stop and hand their goal to a person."},
			{Name: runtimeprotocol.SettingAgentModel + "-options", Title: "Agent model options", Type: "text", Default: "", Description: "Input, generation and thinking overrides configured in AI configuration."},
			{Name: runtimeprotocol.SettingAgentDaily, Title: "Tokens per agent per day", Type: "integer", Default: "200000", Description: "An agent that has used this many tokens today stops its runs until tomorrow."},
			{
				Name:        runtimeprotocol.SettingTranscriptDays,
				Title:       "Days transcripts are kept",
				Type:        "integer",
				Default:     "30",
				Description: "Every model call's full request and answer are kept this many days outside the journal, for agent administrators; they may hold personal data. 0: none are kept, and what was kept is forgotten.",
			},
		},
	}
}

func (a *Service) Read(c platform.Caller, name string) (any, *platform.Error) {
	if name == "runs" {
		mine, _ := json.Marshal([]any{[]any{"onBehalf", "=", c.ID}})
		out, _, _ := platform.Find[runtimeprotocol.AgentRunRecord](a.host.Automation(c, runtimeprotocol.AgentApp), platform.Query{Domain: mine, Sort: []string{"-created"}, Limit: 50})
		return out, nil
	}
	return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
}

type option struct {
	Value string `json:"value" source:"record"`
	Label string `json:"label" source:"record"`
}

func (a *Service) ReadWith(c platform.Caller, name string, inputs json.RawMessage) (any, *platform.Error) {
	if name != readStates && name != readDateFields {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	var in struct{ Object string }
	if len(inputs) > 0 && json.Unmarshal(inputs, &in) != nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Read inputs are not valid")
	}
	out := []option{}
	info, ok := a.host.Entity(in.Object)
	roles := c.Member.RolesIn(in.Object)
	if !ok || len(roles) == 0 {
		return out, nil
	}
	if name == readStates {
		if info.Lifecycle != nil {
			for _, state := range info.Lifecycle.States {
				out = append(out, option{Value: state.Name, Label: cmp.Or(state.Title, state.Name)})
			}
		}
		return out, nil
	}
	for _, field := range info.Fields {
		if (field.Type == "date" || field.Type == "datetime") && !field.Internal && field.ReadableFor(c.Member, roles) {
			out = append(out, option{Value: field.Name, Label: cmp.Or(field.Title, field.Name)})
		}
	}
	return out, nil
}

func (a *Service) Start(c platform.Caller, _ *pb.ChangeRecord, _ platform.RunStart, _ time.Time) {
	c.FailDecision(platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "In-host agent runs are replaced by delegations"))
}

func (a *Service) Signal(_ platform.Caller, _ *pb.ChangeRecord, _ string, _ platform.RunSignal, _ time.Time) {
}
func (a *Service) Finished(_ platform.Caller, _, _ string) []string { return nil }
func (a *Service) ApplyAgentStep(_ runtimeprotocol.AgentResultStep, _ time.Time, _ bool) *platform.Error {
	return nil
}

func (a *Service) Interested(_ []string, e platform.Event) bool {
	return a.interestedDelegation(e)
}

func (a *Service) Listen(c platform.Caller, e platform.Event, _ []string, now time.Time) *platform.Error {
	return a.listenDelegation(c, e, now)
}

func (a *Service) automation(app string, replaying bool) platform.Caller {
	c := a.host.Automation(platform.Caller{}, app)
	c.Replaying = replaying
	return c
}

func (a *Service) reading(read runtimeprotocol.AgentReads, do func(*Service, platform.Caller)) {
	read(func(h runtimeprotocol.AgentHost) {
		s := &Service{host: h, tenant: a.tenant, authority: a.authority, authorities: a.authorities, lastRun: a.lastRun}
		do(s, s.automation(runtimeprotocol.AgentApp, false))
	})
}

func (a *Service) workerExists(read runtimeprotocol.AgentReads, id string) (found bool) {
	a.reading(read, func(_ *Service, c platform.Caller) { _, found = platform.Get[DelegationWorker](c, id) })
	return found
}

type DelegationTrigger struct {
	Kind   string          `json:"kind"`
	Object string          `json:"object,omitempty"`
	Domain json.RawMessage `json:"domain,omitempty"`
	State  string          `json:"state,omitempty"`
	Field  string          `json:"field,omitempty"`
	Every  string          `json:"every,omitempty"`
}

type Delegation struct {
	platform.Record
	Name        string            `json:"name" field:"required,search" source:"record"`
	Title       string            `json:"title" field:"required,search" source:"record"`
	Trigger     DelegationTrigger `json:"trigger" field:"required" type:"json"`
	Agent       string            `json:"agent" field:"required" source:"record"`
	Model       string            `json:"model,omitempty" source:"record"`
	Prompt      string            `json:"prompt" field:"required" type:"longtext" source:"record"`
	Cwd         string            `json:"cwd,omitempty" source:"record"`
	Program     string            `json:"program,omitempty" source:"record"`
	OnBehalf    string            `json:"onBehalf" field:"required" source:"record"`
	Actions     []string          `json:"actions" type:"json"`
	Notify      string            `json:"notify" choices:"needed,always,never"`
	DailyTokens int               `json:"dailyTokens,omitempty"`
	State       string            `json:"state" field:"readonly" choices:"draft,active,paused" choiceTitles:"Draft,Active,Paused"`
	PauseReason string            `json:"pauseReason,omitempty" field:"readonly" source:"record"`
	Version     string            `json:"version,omitempty" field:"readonly" source:"record"`
	LastSweep   time.Time         `json:"lastSweep,omitzero" field:"readonly"`
	ContinuedOn string            `json:"continuedOn,omitempty" field:"readonly" type:"date"`
	SeenKeys    []string          `json:"seenKeys,omitempty" field:"readonly,internal" type:"json"`
}

type DelegationWorker struct {
	platform.Record
	Name string `json:"name" field:"required,search" source:"record"`
}

type DelegationEvent struct {
	platform.Record
	Seq        int       `json:"seq" field:"readonly"`
	ExternalID string    `json:"externalId" field:"readonly" source:"record"`
	Source     string    `json:"source" field:"readonly" source:"record"`
	SourceName string    `json:"sourceName" field:"readonly" source:"record"`
	EventType  string    `json:"eventType" field:"readonly" source:"record"`
	Subject    string    `json:"subject,omitempty" field:"readonly" source:"record"`
	Summary    string    `json:"summary,omitempty" field:"readonly" source:"record"`
	Detail     string    `json:"detail,omitempty" field:"readonly" type:"longtext" source:"user-input"`
	Link       string    `json:"link,omitempty" field:"readonly" source:"record"`
	Hops       int       `json:"hops" field:"readonly"`
	HopBlocked bool      `json:"hopBlocked,omitempty" field:"readonly"`
	Routed     []string  `json:"routed,omitempty" field:"readonly" type:"json"`
	Paused     []string  `json:"paused,omitempty" field:"readonly" type:"json"`
	ReceivedAt time.Time `json:"receivedAt" field:"readonly"`
}

type DelegationAnswer struct {
	Card    int      `json:"card"`
	Title   string   `json:"title"`
	Options []string `json:"options"`
	Choice  *int     `json:"choice"`
	Chosen  *string  `json:"chosen"`
	Text    *string  `json:"text"`
	About   string   `json:"about"`
	By      *string  `json:"by"`
	At      string   `json:"at"`
	Events  []string `json:"events"`
}

type DelegationJob struct {
	platform.Record
	Run           int                `json:"run" field:"readonly"`
	RunRecordID   string             `json:"runRecordId" field:"readonly" source:"record"`
	DelegationID  string             `json:"delegationId" field:"readonly" source:"record"`
	State         string             `json:"state" field:"readonly" choices:"queued,claimed,done,nothing,failed,cancelled"`
	Attempt       int                `json:"attempt" field:"readonly"`
	ClaimKey      string             `json:"claimKey,omitempty" field:"readonly" source:"record"`
	Token         string             `json:"token,omitempty" field:"readonly,internal" source:"record"`
	Session       string             `json:"session,omitempty" field:"readonly" source:"record"`
	Link          string             `json:"link,omitempty" field:"readonly" source:"record"`
	EventIDs      []string           `json:"eventIds,omitempty" field:"readonly" type:"json"`
	Answers       []DelegationAnswer `json:"answers,omitempty" field:"readonly" type:"json"`
	Hops          int                `json:"hops" field:"readonly"`
	ReceiptDigest string             `json:"receiptDigest,omitempty" field:"readonly" source:"record"`
	Summary       string             `json:"summary,omitempty" field:"readonly" source:"user-input"`
	ErrorText     string             `json:"errorText,omitempty" field:"readonly" source:"user-input"`
	TokensUsed    int                `json:"tokensUsed,omitempty" field:"readonly"`
	Day           string             `json:"day,omitempty" field:"readonly" source:"record"`
}

func serviceEntities() []platform.RecordType {
	return []platform.RecordType{
		{
			Type:    runtimeprotocol.RunType,
			Title:   "Agent run",
			Model:   runtimeprotocol.AgentRunRecord{},
			Display: "title",
			Derived: []platform.Derivation{
				{From: "ref", Fields: []string{"seen", "citations"}},
				{From: "steps.sources", Fields: []string{"arguments", "outcome", "calls", "content"}},
				{From: "citations.document", Element: true},
				{From: "draft.type/target", Element: true},
				{From: "*", Fields: []string{"result", "pending"}},
			},
			Withheld: "withheld",
			Scope:    platform.Scope{Participants: func(record any) []string { return []string{record.(runtimeprotocol.AgentRunRecord).OnBehalf} }},
		},
		{
			Type:        runtimeprotocol.SwitchType,
			Title:       "Agent switch",
			Model:       runtimeprotocol.Switch{},
			Description: "An agent's off switch: suspended by an administrator, or working.",
		},
		{
			Type:    runtimeprotocol.DelegationType,
			Title:   "Agent delegation",
			Plural:  "Agent delegations",
			Model:   Delegation{},
			Display: "title",
			Scope: platform.Scope{
				Default: platform.ScopeOwn,
				Owner:   "onBehalf",
				Levels:  map[string]string{runtimeprotocol.AgentAdmin: platform.ScopeTenant},
				Participants: func(record any) []string {
					d := record.(Delegation)
					return []string{d.OnBehalf, d.Created.By}
				},
			},
		},
		{
			Type:    runtimeprotocol.DelegationWorkerType,
			Title:   "Delegation worker",
			Plural:  "Delegation workers",
			Model:   DelegationWorker{},
			Display: "name",
			Scope:   platform.Scope{Levels: map[string]string{runtimeprotocol.AgentAdmin: platform.ScopeTenant}},
		},
		{
			Type:    runtimeprotocol.DelegationEventType,
			Title:   "Delegation event",
			Plural:  "Delegation events",
			Model:   DelegationEvent{},
			Display: "summary",
			Scope:   platform.Scope{Levels: map[string]string{runtimeprotocol.AgentAdmin: platform.ScopeTenant}},
		},
		{
			Type:    runtimeprotocol.DelegationJobType,
			Title:   "Delegation job",
			Plural:  "Delegation jobs",
			Model:   DelegationJob{},
			Display: "runRecordId",
			Scope:   platform.Scope{Levels: map[string]string{runtimeprotocol.AgentAdmin: platform.ScopeTenant}},
		},
	}
}

func delegationActions() []platform.Action {
	return []platform.Action{
		{
			Schema:      runtimeprotocol.SchemaDelegationCreate,
			Target:      runtimeprotocol.DelegationType,
			New:         true,
			Capability:  "delegations",
			Title:       "Create delegation",
			Description: "Delegate matching events, due records or schedules to an external agent within selected actions.",
			Roles:       []string{platform.AnyMember, runtimeprotocol.AgentAdmin},
			Payload:     append([]platform.Field{{Name: "name", Type: "string", Required: true, Description: "Stable rule identifier"}}, delegationInputs(true)...),
		},
		{
			Schema:      runtimeprotocol.SchemaDelegationEdit,
			Target:      runtimeprotocol.DelegationType,
			Capability:  "delegations",
			Title:       "Edit delegation",
			Description: "Update a delegation's trigger, instructions, allowed actions or notification policy; it runs again after it is published.",
			Roles:       []string{platform.AnyMember, runtimeprotocol.AgentAdmin},
			Payload:     delegationInputs(false),
		},
		{
			Schema:      schemaDelegationWatch,
			Target:      runtimeprotocol.DelegationType,
			Capability:  "delegations",
			Title:       "Choose what it watches",
			Description: "The object, its date field or state, or a schedule; it runs again after it is published.",
			Roles:       []string{platform.AnyMember, runtimeprotocol.AgentAdmin},
			Payload:     delegationWatchInputs(),
		},
		{
			Schema:      schemaDelegationPublish,
			Target:      runtimeprotocol.DelegationType,
			Capability:  "delegations",
			Title:       "Publish delegation",
			Description: "Start dispatching: the delegation runs as published until it is paused or edited.",
			Roles:       []string{platform.AnyMember, runtimeprotocol.AgentAdmin},
			Payload:     []platform.Field{},
		},
		{
			Schema:      runtimeprotocol.SchemaDelegationPause,
			Target:      runtimeprotocol.DelegationType,
			Capability:  "delegations",
			Title:       "Pause delegation",
			Description: "Pause new dispatches for this delegation while retaining recorded events.",
			Roles:       []string{platform.AnyMember, runtimeprotocol.AgentAdmin},
			Payload:     []platform.Field{{Name: "reason", Type: "string"}},
		},
		{
			Schema:      runtimeprotocol.SchemaDelegationResume,
			Target:      runtimeprotocol.DelegationType,
			Capability:  "delegations",
			Title:       "Resume delegation",
			Description: "Resume an active delegation once the delegator holds the required permissions.",
			Roles:       []string{platform.AnyMember, runtimeprotocol.AgentAdmin},
			Payload:     []platform.Field{},
		},
		{
			Schema:      runtimeprotocol.SchemaDelegationSweep,
			Target:      runtimeprotocol.DelegationType,
			Capability:  "delegations",
			Title:       "Evaluate due delegations",
			Description: "Evaluate due-date and scheduled triggers for a delegation and enqueue matching work.",
			Roles:       []string{platform.AnyMember, runtimeprotocol.AgentAdmin},
			Automation:  true,
			Payload:     []platform.Field{},
		},
		{
			Schema:      runtimeprotocol.SchemaDelegationWorkerKey,
			Target:      runtimeprotocol.DelegationType,
			New:         true,
			Capability:  "delegations",
			Title:       "Register delegation worker",
			Description: "Authorize an outbound autoloop worker to claim jobs and submit receipts.",
			Roles:       []string{runtimeprotocol.AgentAdmin},
			Payload:     []platform.Field{{Name: "name", Type: "string", Required: true}},
		},
		{
			Schema:      runtimeprotocol.SchemaDelegationIngest,
			Target:      runtimeprotocol.DelegationEventType,
			New:         true,
			Capability:  "delegations",
			Title:       "Record delegation event",
			Description: "Record an inbound or downstream delegation event and route matching active delegations.",
			Automation:  true,
			Payload:     []platform.Field{{Name: "event", Type: "json", Required: true}},
		},
		{
			Schema:      runtimeprotocol.SchemaDelegationClaim,
			Target:      runtimeprotocol.DelegationJobType,
			Capability:  "delegations",
			Title:       "Claim delegation job",
			Description: "Assign the next queued delegation run to an authenticated outbound worker.",
			Automation:  true,
			Payload:     []platform.Field{{Name: "claim", Type: "string", Required: true}},
		},
		{
			Schema:      runtimeprotocol.SchemaDelegationStarted,
			Target:      runtimeprotocol.DelegationJobType,
			Capability:  "delegations",
			Title:       "Mark delegation run started",
			Description: "Record the worker session and resume link for an active delegation attempt.",
			Automation:  true,
			Payload: []platform.Field{
				{Name: "token", Type: "string", Required: true},
				{Name: "session", Type: "string"},
				{Name: "link", Type: "string"},
			},
		},
		{
			Schema:      runtimeprotocol.SchemaDelegationReceipt,
			Target:      runtimeprotocol.DelegationJobType,
			Capability:  "delegations",
			Title:       "Accept delegation receipt",
			Description: "Atomically settle one turn receipt from an outbound worker.",
			Automation:  true,
			Payload: []platform.Field{
				{Name: "token", Type: "string", Required: true},
				{Name: "digest", Type: "string", Required: true},
				{Name: "receipt", Type: "json", Required: true},
			},
		},
	}
}

func delegationWatchInputs() []platform.Field {
	return []platform.Field{
		{Name: "object", Type: "string", Label: "Object", Description: "The object type whose records it watches", From: "/v1/entities", Key: "type"},
		{Name: "field", Type: "string", Label: "Date field", Description: "Each day, records whose date in this field has passed go to the agent", From: "/v1/" + readDateFields + "?object={object}"},
		{Name: "state", Type: "string", Label: "State", Description: "With a date field, only records in this state; without one, records that reach it", From: "/v1/" + readStates + "?object={object}"},
		{Name: "every", Type: "string", Label: "Every", Description: "Run on a schedule instead, such as 24h"},
		{Name: "domain", Type: "json", Description: "Further conditions on the records"},
	}
}

func delegationInputs(create bool) []platform.Field {
	out := []platform.Field{
		{Name: "title", Type: "string", Required: create, Label: "Title", Description: "Human-readable title"},
	}
	out = append(out, delegationWatchInputs()...)
	return append(out, []platform.Field{
		{Name: "agent", Type: "string", Required: create, Label: "Agent", Description: "Target agent CLI or identifier"},
		{Name: "prompt", Type: "longtext", Required: create, Label: "Instructions", Description: "Instructions for the agent"},
		{Name: "onBehalf", Type: "member", Default: platform.Raw("member"), Label: "On behalf of", Description: "Member whose permissions bound the run"},
		{Name: "actions", Type: "action[]", From: "/v1/actions", Label: "Allowed actions", Description: "Actions the agent may call"},
		{Name: "dailyTokens", Type: "integer", Label: "Tokens per day", Description: "Tokens per day; when they are used up, dispatch stops until tomorrow"},
		{Name: "notify", Type: "string", Label: "Notify", Choices: []string{"needed", "always", "never"}, Description: "When to notify the delegator"},
		{Name: "model", Type: "string", Label: "Model", Description: "Optional model identifier"},
		{Name: "cwd", Type: "string", Label: "Working directory", Description: "Working directory on the worker"},
		{Name: "program", Type: "string", Label: "Program", Description: "Optional CLI executable path"},
	}...)
}

type delegationInput struct {
	Name        string          `json:"name"`
	Title       string          `json:"title"`
	Channel     string          `json:"channel,omitempty"`
	Object      string          `json:"object"`
	Field       string          `json:"field"`
	State       string          `json:"state"`
	Every       string          `json:"every"`
	Domain      json.RawMessage `json:"domain"`
	Agent       string          `json:"agent"`
	Model       string          `json:"model"`
	Prompt      string          `json:"prompt"`
	Cwd         string          `json:"cwd"`
	Program     string          `json:"program"`
	OnBehalf    string          `json:"onBehalf"`
	Actions     []string        `json:"actions"`
	Notify      string          `json:"notify"`
	DailyTokens int             `json:"dailyTokens"`
}

func inputOf(d Delegation) delegationInput {
	ch := ""
	obj := d.Trigger.Object
	if d.Trigger.Kind == "channel" {
		ch = cmp.Or(d.Trigger.Object, "*")
		obj = ""
	}
	return delegationInput{Name: d.Name, Title: d.Title, Channel: ch, Object: obj, Field: d.Trigger.Field, State: d.Trigger.State, Every: d.Trigger.Every, Domain: d.Trigger.Domain,
		Agent: d.Agent, Model: d.Model, Prompt: d.Prompt, Cwd: d.Cwd, Program: d.Program, OnBehalf: d.OnBehalf, Actions: d.Actions, Notify: d.Notify, DailyTokens: d.DailyTokens}
}

func (in delegationInput) delegation(id string) Delegation {
	ch := strings.TrimSpace(in.Channel)
	t := DelegationTrigger{Object: strings.TrimSpace(in.Object), Field: strings.TrimSpace(in.Field), State: strings.TrimSpace(in.State), Every: strings.TrimSpace(in.Every), Domain: in.Domain}
	switch {
	case ch != "":
		t.Kind = "channel"
		if ch == "*" {
			t.Object = ""
		} else {
			t.Object = strings.TrimPrefix(ch, "work.channel/")
		}
	case strings.HasPrefix(t.Object, "work.channel/"):
		t.Kind = "channel"
		t.Object = strings.TrimPrefix(t.Object, "work.channel/")
	case t.Every != "":
		t.Kind = "schedule"
	case t.Field != "":
		t.Kind = "due"
	case t.State != "":
		t.Kind = "state"
	default:
		t.Kind = "object_set"
	}
	return Delegation{Record: platform.Record{ID: id}, Name: in.Name, Title: in.Title, Trigger: t, Agent: in.Agent, Model: in.Model, Prompt: in.Prompt, Cwd: in.Cwd,
		Program: in.Program, OnBehalf: in.OnBehalf, Actions: in.Actions, Notify: in.Notify, DailyTokens: in.DailyTokens, State: "draft"}
}

func signToken(parts ...string) (string, bool) {
	delegationSecret.RLock()
	defer delegationSecret.RUnlock()
	if len(delegationSecret.key) == 0 {
		return "", false
	}
	mac := hmac.New(sha256.New, delegationSecret.key)
	mac.Write([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(mac.Sum(nil))[:24], true
}

func validSignature(sig string, parts ...string) bool {
	want, ok := signToken(parts...)
	return ok && hmac.Equal([]byte(sig), []byte(want))
}

func signedToken(prefix string, parts ...string) string {
	sig, ok := signToken(parts...)
	if !ok {
		return ""
	}
	return prefix + strings.Join(parts[1:], "_") + "_" + sig
}

func eventRecordID(tenant, id string) string {
	sum := sha256.Sum256([]byte(tenant + "|" + id))
	return "ev-in-" + hex.EncodeToString(sum[:])[:16]
}

func (a *Service) MintWorkerToken(read runtimeprotocol.AgentReads, id string) string {
	if strings.TrimSpace(id) == "" || !a.workerExists(read, id) {
		return ""
	}
	return signedToken("dwkr_", "worker", a.tenant, id)
}

func (a *Service) verifyWorkerToken(read runtimeprotocol.AgentReads, token string) (string, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(token), "dwkr_"+a.tenant+"_")
	if !ok {
		return "", false
	}
	idx := strings.LastIndexByte(rest, '_')
	if idx <= 0 {
		return "", false
	}
	id, sig := rest[:idx], rest[idx+1:]
	if !validSignature(sig, "worker", a.tenant, id) {
		return "", false
	}
	if !a.workerExists(read, id) {
		return "", false
	}
	return id, true
}

func (a *Service) mintAttemptToken(run int, attempt int) string {
	r, att := strconv.Itoa(run), strconv.Itoa(attempt)
	return signedToken("drun_", "attempt", a.tenant, r, att)
}

func (a *Service) MintRunMCPToken(run int, attempt int) string {
	r, att := strconv.Itoa(run), strconv.Itoa(attempt)
	return signedToken("dmcp_", "mcp", a.tenant, r, att)
}

func (a *Service) ResolveDelegationMCP(read runtimeprotocol.AgentReads, token string, now time.Time) (platform.Member, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(token), "dmcp_"+a.tenant+"_")
	if !ok {
		return platform.Member{}, false
	}
	parts := strings.Split(rest, "_")
	if len(parts) != 3 {
		return platform.Member{}, false
	}
	runStr, attStr, sig := parts[0], parts[1], parts[2]
	if !validSignature(sig, "mcp", a.tenant, runStr, attStr) {
		return platform.Member{}, false
	}
	runNum, err1 := strconv.Atoi(runStr)
	attNum, err2 := strconv.Atoi(attStr)
	if err1 != nil || err2 != nil || runNum < 1 || attNum < 1 {
		return platform.Member{}, false
	}
	var member platform.Member
	var delegated bool
	a.reading(read, func(s *Service, c platform.Caller) { member, delegated = s.delegatedMember(c, runNum, attNum) })
	_ = now
	return member, delegated
}

func (a *Service) delegatedMember(c platform.Caller, runNum, attNum int) (platform.Member, bool) {
	job, exists := platform.Get[DelegationJob](c, jobRecordID(runNum))
	if !exists || job.Attempt != attNum || (job.State != "claimed" && job.State != "queued") {
		return platform.Member{}, false
	}
	dlg, exists := platform.Get[Delegation](c, job.DelegationID)
	if !exists || dlg.State != "active" || (a.host != nil && a.host.AgentSuspended(dlg.OnBehalf)) {
		return platform.Member{}, false
	}
	member, permitted, _ := a.checkDelegatorPermits(dlg)
	if !permitted {
		return platform.Member{}, false
	}
	scopes := make([]string, len(dlg.Actions))
	copy(scopes, dlg.Actions)
	member.Scopes = scopes
	eventID := ""
	if len(job.EventIDs) > 0 {
		eventID = job.EventIDs[0]
	}
	var chID, threadRoot string
	if eventID != "" {
		if ev, ok := platform.Get[DelegationEvent](c, eventID); ok && ev.Source == "channel" {
			chID, threadRoot = ev.SourceName, ev.Link
		}
	}
	member = runtimeprotocol.WithAICaller(member, &runtimeprotocol.AICaller{
		Kind:       "delegation",
		Name:       dlg.Name,
		Version:    dlg.Version,
		Model:      cmp.Or(dlg.Model, "external"),
		Event:      eventID,
		Run:        job.RunRecordID,
		Channel:    chID,
		ThreadRoot: threadRoot,
		Hops:       job.Hops + 1,
	})
	return member, true
}

func jobRecordID(run int) string { return fmt.Sprintf("job-%d", run) }
func runRecordID(run int) string { return fmt.Sprintf("dlg-%d", run) }

func delegationVersion(d Delegation) string {
	digest, _ := runtimeprotocol.CanonicalDigest([]any{d.Name, d.Title, d.Trigger, d.Agent, d.Model, d.Prompt, d.Cwd, d.Program, d.OnBehalf, d.Actions, d.Notify, d.DailyTokens})
	return "dlg.sha256." + digest[:16]
}

func (a *Service) checkDelegatorPermits(d Delegation) (platform.Member, bool, string) {
	if a.host == nil {
		return platform.Member{}, false, "host unavailable"
	}
	member, ok := a.host.Member(d.OnBehalf)
	if !ok || !member.Active() {
		return platform.Member{}, false, "The delegator account is no longer active"
	}
	if a.host.AgentSuspended("agent:" + d.Agent) {
		return platform.Member{}, false, "The target agent is suspended"
	}
	permitted := a.host.PermittedActions(member)
	for _, schema := range d.Actions {
		if !slices.Contains(permitted, schema) {
			return member, false, "The delegator no longer holds permission for " + schema
		}
	}
	return member, true, ""
}

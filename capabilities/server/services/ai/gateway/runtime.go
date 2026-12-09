package gateway

import (
	"platformserver/kernel/protocol"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	acceptedformat "platformserver/kernel/acceptedformat"
	"platformserver/platform"
	"platformserver/services/ai/gateway/providers"
)

type Runtime struct {
	Tenant          string
	Models          Models
	Inference       protocol.AIInferencePolicy
	Settings        func(string, string) string
	Resolver        Resolver
	Suspended       func(string) bool
	DesignAllowed   func(platform.Member) *platform.Error
	ModelAllowed    func(platform.Member, string) *platform.Error
	FunctionAllowed func(string, ModelAsk, time.Time) bool
	Available       func(string, time.Time, bool) bool
	Report          func(string, bool, time.Time)
	Provider        func(platform.AIProvider, func()) providers.Client
	Transcribe      func(time.Time, string, string, string, []byte, []byte, string)
	Reserve         func(platform.Member, platform.AIModel, platform.ChatRequest, int, int, time.Time) *platform.AIError
	Release         func(string, time.Time) *platform.Error
	Meter           func(platform.Member, platform.AIUsage) *platform.Error
	Call            func(platform.AIProvider, platform.AIModel, platform.Member, platform.ChatRequest, time.Time) (platform.ChatAnswer, *platform.AIError)
	Queued          func(func(platform.Effect) bool) int
	ProviderOf      func(string) platform.AIProvider
	Simulation      bool
	App             func(string) platform.Service
	Authority       func(string) string
	Read            func(func(Runtime) *platform.Error) *platform.Error
}

func (r Runtime) Limits() protocol.AIDefaults {
	return Limits(func(app, name string) string { return r.Settings(app, name) })
}

func (r Runtime) Chat(m platform.Member, req platform.ChatRequest, stage string, now time.Time, delta ...func(string)) (platform.ChatAnswer, *platform.Error, *platform.AIError) {
	var triedModel string
	runOnce := func(creq platform.ChatRequest) (platform.ChatAnswer, *platform.Error, *platform.AIError) {
		return ChatRun{Available: r.Models != nil, Call: r.Call, Meter: r.Meter,
			Setup: func(inReq platform.ChatRequest) (model platform.AIModel, pv platform.AIProvider, prepared platform.ChatRequest, refusal *platform.Error) {
				read := r.Read(func(current Runtime) *platform.Error {
					model, pv, prepared, refusal = ChatSetup{
						Design: func() *platform.Error {
							if stage != protocol.AIStageDesign {
								return nil
							}
							return current.DesignAllowed(m)
						},
						Suspended: current.Suspended,
						Callable:  current.Models.Callable,
						Authorize: func(name string) *platform.Error {
							return current.ModelAllowed(m, name)
						},
						Resolver: current.Resolver,
					}.Prepare(m, inReq, stage)
					if refusal == nil {
						triedModel = model.Name()
					}
					return refusal
				})
				if refusal == nil {
					refusal = read
				}
				return
			}}.Run(m, creq, now, delta...)
	}
	ans, refusal, failure := runOnce(req)
	if refusal == nil && failure != nil && !failure.Quota && (failure.Status == 0 || failure.Status >= 500) && r.Settings != nil {
		fb := ""
		_ = r.Read(func(current Runtime) *platform.Error {
			if current.Settings != nil {
				fb = current.Settings(protocol.AIApp, protocol.AISettingFallbackModel)
			}
			return nil
		})
		if fb != "" && fb != triedModel && fb != req.Model {
			fbReq := req
			fbReq.Model = fb
			fbReq.Call = ""
			fbReq.Binding = nil
			fbReq.Options.Thinking = ""
			fbReq.Options.Effort = ""
			if fbAns, fbRefusal, fbFailure := runOnce(fbReq); fbRefusal == nil && fbFailure == nil {
				return fbAns, nil, nil
			}
		}
	}
	return ans, refusal, failure
}

func (r Runtime) Calls(mostTokens func() int) Calls {
	return Calls{Inference: r.Inference, MostTokens: mostTokens, Reserve: r.Reserve, Release: r.Release, Meter: r.Meter,
		Available: r.Available, Report: r.Report, Provider: r.Provider, Transcribe: r.Transcribe}
}

func (r Runtime) Embed(member platform.Member, name string, model platform.AIModel, pv platform.AIProvider, input []string, now time.Time) ([][]float32, error) {
	return r.Calls(nil).Embed(member, name, model, pv, input, now)
}

func (r Runtime) Plan(c platform.Caller, rec *pb.ChangeRecord, q platform.Request, pending []platform.Effect) platform.Effect {
	return ModelPlanning{
		Resolver:   r.Resolver,
		Provider:   r.ProviderOf,
		Default:    func() string { return r.Settings(protocol.AIApp, protocol.AISettingAppModel) },
		Simulation: r.Simulation,
		Queued:     r.Queued,
	}.Effect(r.Tenant, c, rec, q, pending, acceptedformat.ModelEndpoint)
}

func (r Runtime) Send(x platform.Effect, now time.Time) (platform.Outcome, *platform.AIUsage) {
	return ModelDispatch{Call: r.Call,
		Gate: func(ask ModelAsk, m platform.Member, out platform.Outcome) (platform.Outcome, platform.AIModel, platform.AIProvider, bool, *platform.Error) {
			var gated platform.Outcome
			var enabled platform.AIModel
			var pv platform.AIProvider
			var ready bool
			refusal := r.Read(func(current Runtime) *platform.Error {
				gated, enabled, pv, ready = ask.Ready(out, ModelSend{
					Allowed:   func() bool { return current.FunctionAllowed(x.App, ask, now) },
					Available: current.Models != nil,
					Model:     current.Models.Model,
					Authorize: func(name string) *platform.Error {
						return current.ModelAllowed(m, name)
					},
					Resolver: current.Resolver,
				})
				return nil
			})
			return gated, enabled, pv, ready, refusal
		}}.Send(r.Tenant, x, now)
}

func (r Runtime) Answer(x platform.Effect, o platform.Outcome, usage *platform.AIUsage) (platform.Service, *pb.Submission) {
	return AnswerSubmission(r.Tenant, x, o, usage, r.App, r.Authority)
}

type AgentCall struct {
	Authorize func(platform.Member, platform.ChatRequest) *platform.AIError
	Call      func(platform.AIProvider, platform.AIModel, platform.Member, platform.ChatRequest, time.Time) (platform.ChatAnswer, *platform.AIError)
	Answer    func(platform.ChatRequest, platform.ChatAnswer) platform.ChatAnswer
}

func (c AgentCall) Run(provider platform.AIProvider, model platform.AIModel, member platform.Member, request platform.ChatRequest, now time.Time) (platform.ChatAnswer, *platform.AIError) {
	if failure := c.Authorize(member, request); failure != nil {
		return platform.ChatAnswer{}, failure
	}
	answer, failure := c.Call(provider, model, member, request, now)
	return c.Answer(request, answer), failure
}

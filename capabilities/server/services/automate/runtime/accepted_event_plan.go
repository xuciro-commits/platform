package runtime

import (
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"slices"
)

type Subscription struct {
	App   string
	Names []string
}

type AcceptedEventPlanner struct {
	Routed        func(platform.Event) []string
	Effects       func(e platform.Event, names []string) ([]platform.Effect, *platform.Error)
	Subscriptions []Subscription
	Active        func(string) bool
	Listeners     []string
	Listener      func(id string) platform.Listener
}

func (p AcceptedEventPlanner) Plan(e platform.Event) (protocol.AcceptedEventPlan, *platform.Error) {
	names := append([]string{e.Record.GetSubmission().GetSchema().GetName()}, p.Routed(e)...)
	effects, refusal := p.Effects(e, names)
	if refusal != nil {
		return protocol.AcceptedEventPlan{}, refusal
	}
	plan := protocol.AcceptedEventPlan{App: e.App, Changed: slices.Clone(e.Changed), Names: names, Effects: effects}
	for _, a := range p.Subscriptions {
		if p.Active(a.App) && slices.ContainsFunc(a.Names, func(x string) bool { return slices.Contains(names, x) }) {
			plan.Subscribers = append(plan.Subscribers, a.App)
		}
	}
	for _, id := range p.Listeners {
		if (id != e.App || protocol.Continues(e.Record.GetSubmission().GetIdempotencyKey())) && p.Listener(id).Interested(names, e) && !slices.Contains(plan.Subscribers, id) {
			plan.Subscribers = append(plan.Subscribers, id)
		}
	}
	return plan, nil
}

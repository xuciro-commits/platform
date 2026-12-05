package kernel

import (
	"encoding/json"
	"maps"
	"slices"

	"platformserver/kernel/acceptedformat"
	"platformserver/platform"
)

func (d Decision) Fork(owner func(string) platform.Service) (Decision, bool) {
	fork := d
	fork.finalChecked = false
	fork.BusinessFacts = slices.Clone(d.BusinessFacts)
	for i := range fork.BusinessFacts {
		fork.BusinessFacts[i] = acceptedformat.CloneBusinessFact(fork.BusinessFacts[i])
	}
	fork.BusinessRefusals = maps.Clone(d.BusinessRefusals)
	for key, fact := range fork.BusinessRefusals {
		fork.BusinessRefusals[key] = acceptedformat.CloneBusinessFact(fact)
	}
	fork.CallbackWrites = maps.Clone(d.CallbackWrites)
	fork.AIWrites = maps.Clone(d.AIWrites)
	if d.CallbackOrigin != nil {
		origin := *d.CallbackOrigin
		origin.Output = slices.Clone(origin.Output)
		fork.CallbackOrigin = &origin
	}
	fork.OperationCancels = maps.Clone(d.OperationCancels)
	fork.OperationAnswers = maps.Clone(d.OperationAnswers)
	for id, answer := range fork.OperationAnswers {
		answer.Output = slices.Clone(answer.Output)
		if answer.Ref != nil {
			ref := *answer.Ref
			answer.Ref = &ref
		}
		fork.OperationAnswers[id] = answer
	}
	fork.InputIssues = maps.Clone(d.InputIssues)
	fork.ConstraintWrites = maps.Clone(d.ConstraintWrites)
	for refusal, issues := range fork.InputIssues {
		issues = slices.Clone(issues)
		for i := range issues {
			issues[i].Translations = maps.Clone(issues[i].Translations)
			issues[i].Values = maps.Clone(issues[i].Values)
			for name, raw := range issues[i].Values {
				issues[i].Values[name] = slices.Clone(raw)
			}
			issues[i].Path = slices.Clone(issues[i].Path)
			issues[i].RelatedPaths = slices.Clone(issues[i].RelatedPaths)
			for j := range issues[i].RelatedPaths {
				issues[i].RelatedPaths[j] = slices.Clone(issues[i].RelatedPaths[j])
			}
		}
		fork.InputIssues[refusal] = issues
	}
	fork.Records = d.Records.ForkRecords()
	fork.Records.InheritDecision(d.Records)
	fork.Logs = map[platform.Authority]platform.ChangeLog{}
	for ledger, log := range d.Logs {
		suspended := d.Receiving[ledger]
		for id := range d.Active {
			if app := owner(id); app != nil && app.Authority() == ledger {
				suspended = true
				break
			}
		}
		if suspended {
			fork.Logs[ledger] = log
		} else {
			fork.Logs[ledger] = log.Fork()
		}
	}
	fork.Events, fork.Notices = slices.Clone(d.Events), d.Notices.Clone()
	fork.Definitions = maps.Clone(d.Definitions)
	fork.Sequences, fork.Allocated, fork.SequenceBases = maps.Clone(d.Sequences), maps.Clone(d.Allocated), maps.Clone(d.SequenceBases)
	fork.Writers, fork.Changed = cloneLists(d.Writers), cloneLists(d.Changed)
	fork.Publications = maps.Clone(d.Publications)
	fork.Intents = slices.Clone(d.Intents)
	fork.Iterations = slices.Clone(d.Iterations)
	fork.Authorizations = slices.Clone(d.Authorizations)
	fork.Observations = slices.Clone(d.Observations)
	fork.Active = maps.Clone(d.Active)
	fork.Receiving = maps.Clone(d.Receiving)
	fork.RequestCounts = maps.Clone(d.RequestCounts)
	fork.Connectors = CloneConnectors(d.Connectors)
	fork.PrivateApps = map[string]platform.Service{}
	fork.States, fork.StateBases, fork.StateBaseDigests = map[string]platform.AcceptedStateApp{}, map[string]json.RawMessage{}, maps.Clone(d.StateBaseDigests)
	for id, base := range d.StateBases {
		fork.StateBases[id] = slices.Clone(base)
	}
	for id, state := range d.States {
		if d.Shared(id, state) {
			fork.States[id], fork.PrivateApps[id] = state, state
			continue
		}
		app, err := state.Fork(state.Authority())
		if err != nil {
			return Decision{}, false
		}
		var copy platform.AcceptedStateApp
		switch value := app.(type) {
		case platform.AcceptedStateApp:
			copy = value
		default:
			return Decision{}, false
		}
		fork.States[id], fork.PrivateApps[id] = copy, app
	}
	for id, app := range d.PrivateApps {
		if d.Shared(id, app) {
			fork.PrivateApps[id] = app
			continue
		}
		if fork.PrivateApps[id] != nil {
			continue
		}
		copy, err := app.Fork(app.Authority())
		if err != nil || copy == nil || copy.Manifest().ID != id || copy.Authority() != app.Authority() {
			return Decision{}, false
		}
		fork.PrivateApps[id] = copy
	}
	return fork, true
}

func (d *Decision) Shared(id string, app platform.Service) bool {
	return d.Active[id] || d.Receiving[app.Authority()]
}

func cloneLists(src map[string][]string) map[string][]string {
	dst := make(map[string][]string, len(src))
	for key, list := range src {
		dst[key] = slices.Clone(list)
	}
	return dst
}

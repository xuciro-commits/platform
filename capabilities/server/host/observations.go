package host

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/transport"
	"platformserver/platform"
	dataowner "platformserver/services/data"
	build "platformserver/services/resources/authoring"
	controlowner "platformserver/services/security/control"
)

type ObservationDecisionEvidence = platform.ObservationDecisionEvidence

type ObservationEvaluation struct {
	Observation *platform.ObservationResult `json:"observation,omitempty"`
	Matched     bool                        `json:"matched"`
	Receipt     *SubmissionAnswer           `json:"receipt,omitempty"`
	Reused      bool                        `json:"reused,omitempty"`
}

func (t *Tenant) Observations(m platform.Member) ([]dataowner.ObservationInfo, *platform.Error) {
	return recordRead(t, context.Background(), func(t *Tenant) ([]dataowner.ObservationInfo, *platform.Error) { return t.scopedObservations(m) })
}

func (t *Tenant) scopedObservations(m platform.Member) ([]dataowner.ObservationInfo, *platform.Error) {
	if refusal := t.Admits(m); refusal != nil {
		return nil, refusal
	}
	definitions, err := t.observationDefinitions(m)
	if err != nil {
		return nil, dataowner.ObservationUnavailable(err)
	}
	return dataowner.ObservationInfos(definitions), nil
}

func (t *Tenant) observationDefinitions(m platform.Member) ([]platform.Definition, error) {
	definitions, err := t.ownedAssetDefinitions(t.definitions)
	if err != nil {
		return nil, err
	}
	definitions = slices.DeleteFunc(definitions, func(def platform.Definition) bool { return def.Observation == nil })
	return t.definitionsFrom(m, definitions), nil
}

func (t *Tenant) ReadObservation(ctx context.Context, m platform.Member, ref platform.AssetRef, q dataowner.ObservationRead, now time.Time) (platform.ObservationResult, *platform.Error) {
	return t.observationSources().Read(ctx, q, now, func() (dataowner.ObservationPlan, *platform.Error) {
		return recordRead(t, ctx, func(t *Tenant) (dataowner.ObservationPlan, *platform.Error) {
			return t.observationSources().Prepare(m, ref, q.Record, now, false)
		})
	})
}

func (t *Tenant) IngestObservationSamples(ctx context.Context, m platform.Member, ref platform.AssetRef, req dataowner.ObservationIngestRequest, now time.Time) (dataowner.ObservationIngestAnswer, *platform.Error) {
	return t.observationSources().Ingest(req, now, func() (dataowner.ObservationIngestPlan, *platform.Error) {
		return recordRead(t, ctx, func(t *Tenant) (dataowner.ObservationIngestPlan, *platform.Error) {
			return t.observationSources().PrepareIngest(m, ref, now)
		})
	})
}

func (t *Tenant) StreamObservations(w http.ResponseWriter, r *http.Request, m platform.Member, now func() time.Time) {
	t.observationSources().ServeStream(w, r, transport.StreamClosing(r), now, func(ref platform.AssetRef, ids []string, at time.Time) ([]dataowner.ObservationPlan, *platform.Error) {
		return recordRead(t, r.Context(), func(t *Tenant) ([]dataowner.ObservationPlan, *platform.Error) {
			return t.observationSources().PrepareMany(m, ref, ids, at)
		})
	}, func(w http.ResponseWriter, refusal *platform.Error) {
		transport.Answer(w, nil, t.i18n.Said(refusal, t.Language(m, r)))
	})
}

func (t *Tenant) observationSources() dataowner.Observations {
	caller := func(m platform.Member, app string) platform.Caller {
		return platform.NewCaller(runtime{t: t, scoped: true}, m, app, false, false)
	}
	return dataowner.NewObservations(dataowner.ObservationHost{
		ObservationMember: func(m platform.Member) (platform.Member, *platform.Error) {
			m = t.authorizationMember(m)
			return m, t.Admits(m)
		},
		ObservationDefinitions:  t.observationDefinitions,
		ObservationSourceActive: func(record string) bool { return t.Projection.ObservationSourceActive(record) },
		Entity:                  t.Entity,
		AuthorizeObservation: func(m platform.Member, app, permission, kind string, roles []string, at time.Time) *platform.Error {
			return authorizationRefusal(t.authorizeNative(caller(m, app), permission, kind, roles, true, authorizationDetails{At: at}))
		},
		AuthorizeRead: func(m platform.Member, app string, q platform.AuthzRequest, at time.Time) (bool, *platform.Error) {
			d := t.authorizeFrom(t.Projection, caller(m, app), q, at, false)
			return len(d.Withheld) > 0, authorizationRefusal(d)
		},
		ReadRecord: func(m platform.Member, app, typ, id string, at time.Time) (json.RawMessage, *platform.Error) {
			return t.objectOwner(t.Projection).ReadRecordFrom(t.Projection, caller(m, app), typ, id, at)
		},
		QueryRecords: func(m platform.Member, typ string, q platform.Query, at time.Time) ([]any, *platform.Error) {
			page, err := t.objectOwner(t.Projection).SelectionFrom(t.Projection, m, typ, q, at)
			return page.Records, err
		},
		ObservationConnections: func() ([]dataowner.Connection, int, *platform.Error) {
			return platform.Find[dataowner.Connection](t.automation(build.ID, false), platform.Query{Limit: 500})
		},
		DataOwner: t.DataOwner, CredentialHeader: t.CredentialHeader,
		ActionSchemaVersion: func(ref platform.AssetRef) (platform.SchemaVersion, error) {
			owner := t.App(ref.App)
			if owner == nil {
				return platform.SchemaVersion{}, fmt.Errorf("observation decision owner is unavailable")
			}
			action, exists := owner.Manifest().Actions.Action(ref.Name)
			if !exists {
				return platform.SchemaVersion{}, fmt.Errorf("observation decision action is unavailable")
			}
			return t.actionSchemaVersion(owner, action)
		},
		Send:  func(r *http.Request, allowPrivate bool) (*http.Response, error) { return t.sender()(r, allowPrivate) },
		Rules: func() platform.RuleEngine { return t.services.Rules },
	})
}

func (t *Tenant) visibleObservationEvidence(m platform.Member, evidence *platform.ObservationDecisionEvidence, now time.Time) *platform.ObservationDecisionEvidence {
	caller := platform.NewCaller(runtime{t: t, scoped: true}, m, evidence.Definition.Ref.App, false, false)
	return dataowner.VisibleObservationEvidence(evidence,
		func() (definition platform.ObservationDefinition, found bool) {
			registry, err := t.assetRegistryLocked()
			if err != nil {
				return definition, false
			}
			asset, err := registry.ResolvePinned(evidence.Definition.Ref, evidence.Definition.SourceVersion)
			return definition, err == nil && json.Unmarshal(asset.Body, &definition) == nil
		},
		func(name string, roles []string) bool {
			return t.authorizeNative(caller, name, "read", roles, true).Allow
		},
		func(typ, id string, fields []string) bool {
			p := t.authorizeFrom(t.Projection, caller, platform.AuthzRequest{Principal: m.ID, Tenant: t.ID, Kind: "read", Type: typ, Record: id, Fields: fields}, now, false)
			return p.Allow && len(p.Withheld) == 0
		})
}

func (t *Tenant) observationPrior(m platform.Member, key, identity string) (*pb.ChangeRecord, *platform.Error, bool) {
	return t.Committed.ReusedPrior(t.apps, t.ID, key, m.ID, identity)
}

func (t *Tenant) observationDecision() dataowner.ObservationDecision {
	return dataowner.ObservationDecision{Tenant: t.ID, Sources: t.observationSources(), Admits: t.Admits, Prior: t.observationPrior, App: t.App,
		Authorize: func(m platform.Member, app string, action platform.Action, targets bool, at time.Time, sources []string) *platform.Error {
			caller := platform.NewCaller(runtime{t: t, scoped: true}, m, app, false, false)
			return authorizationRefusal(t.authorizeCapability(caller, app, action.Schema, action.Roles, targets, authorizationDetails{At: at, Sources: sources}))
		},
		Accept: func(m platform.Member, submission *pb.Submission, evidence *platform.ObservationDecisionEvidence, at time.Time) (*pb.ChangeRecord, *platform.Error) {
			if refusal := t.delegatedBound(m, submission); refusal != nil {
				return nil, refusal
			}
			owner := t.App(submission.GetAuthority())
			if owner == nil {
				return nil, unknown()
			}
			return t.accept(owner, m, t.CurrentSchema(owner, submission), at, acceptOptions{observation: evidence})
		}}
}

func observationEvaluation(a dataowner.ObservationAnswer) ObservationEvaluation {
	answer := ObservationEvaluation{Observation: a.Observation, Matched: a.Matched, Reused: a.Reused}
	if a.Receipt != nil {
		answer.Receipt = &SubmissionAnswer{Record: a.Receipt}
	}
	return answer
}

func (t *Tenant) EvaluateObservation(ctx context.Context, m platform.Member, ref platform.AssetRef, q dataowner.ObservationEvaluate, now time.Time) (ObservationEvaluation, *platform.Error) {
	key, identity, err := dataowner.ObservationRequestIdentity(ref, q)
	if err != nil {
		return ObservationEvaluation{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
	}
	initial, refusal := recordRead(t, ctx, func(t *Tenant) (dataowner.ObservationPrepared, *platform.Error) {
		m = t.authorizationMember(m)
		return t.observationDecision().Prepare(m, ref, q, key, identity, now)
	})
	if refusal != nil || initial.Answer.Reused {
		return observationEvaluation(initial.Answer), refusal
	}
	m = initial.Member
	outcome, refusal := t.observationDecision().Observe(ctx, initial, now)
	if refusal != nil {
		return ObservationEvaluation{}, refusal
	}
	answer, refusal := decideOnImage(t, ctx, "observation:answer", func(t *Tenant) (dataowner.ObservationAnswer, *platform.Error) {
		m = t.authorizationMember(m)
		return t.observationDecision().Commit(m, ref, q, key, identity, initial, outcome, now)
	}, func(t *Tenant, decision preparedAccepted, value dataowner.ObservationAnswer, refusal *platform.Error) (dataowner.ObservationAnswer, *platform.Error) {
		if len(decision.entry.Body) == 0 {
			return value, refusal
		}
		receipt, refusal := t.finishPreparedSubmission(m, decision, nil, refusal)
		if receipt != nil {
			value.Receipt = receipt
		}
		return value, refusal
	})
	return observationEvaluation(answer), refusal
}

func (t *Tenant) EvaluateObservations(at time.Time) {
	if t.businessStopped() || !t.OwnerActive(controlowner.BuildApp) {
		return
	}
	t.observationSchedule().RunDue(at)
}

func (t *Tenant) observationSchedule() dataowner.ObservationSchedule {
	return dataowner.ObservationSchedule{Member: t.Member, Windows: &t.schedules.Windows,
		Definitions: func() ([]platform.Definition, error) {
			definitions, _ := coordinatedRecordRead(t, context.Background(), func(t *Tenant) ([]platform.Definition, *platform.Error) {
				defs, _ := t.ownedAssetDefinitions(t.definitions)
				return defs, nil
			})
			return definitions, nil
		},
		Active: t.Projection.ObservationSourceActive, Publisher: t.Projection.ObservationPublisher,
		Records: func(member platform.Member, object string, query platform.Query, at time.Time) ([]any, int, *platform.Error) {
			page, refusal := t.Records(context.Background(), member, object, query, at)
			return page.Records, page.Total, refusal
		},
		Evaluate: func(member platform.Member, ref platform.AssetRef, query dataowner.ObservationEvaluate, at time.Time) *platform.Error {
			_, refusal := t.EvaluateObservation(context.Background(), member, ref, query, at)
			return refusal
		}}
}

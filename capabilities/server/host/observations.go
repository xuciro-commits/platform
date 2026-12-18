package host

import (
	"context"
	"encoding/json"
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

type ObservationEvaluation struct {
	Observation *platform.ObservationResult `json:"observation,omitempty"`
	Matched     bool                        `json:"matched"`
	Receipt     *SubmissionAnswer           `json:"receipt,omitempty"`
	Reused      bool                        `json:"reused,omitempty"`
}

func (t *Tenant) Observations(m platform.Member) ([]dataowner.ObservationInfo, *platform.Error) {
	return recordRead(t, context.Background(), func(t *Tenant) ([]dataowner.ObservationInfo, *platform.Error) { return t.observationSources().Infos(m) })
}
func (t *Tenant) observationDefinitions(m platform.Member) ([]platform.Definition, error) {
	defs, err := t.ownedAssetDefinitions(t.definitions)
	return t.definitionsFrom(m, slices.DeleteFunc(defs, func(def platform.Definition) bool { return def.Observation == nil })), err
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
			return t.observationSources().PrepareIngest(m, ref, req, now)
		})
	})
}
func (t *Tenant) StreamObservations(w http.ResponseWriter, r *http.Request, m platform.Member, now func() time.Time) {
	t.observationSources().ServeStream(w, r, transport.StreamClosing(r), now, func(ref platform.AssetRef, ids []string, at time.Time) ([]dataowner.ObservationPlan, *platform.Error) {
		return recordRead(t, r.Context(), func(t *Tenant) ([]dataowner.ObservationPlan, *platform.Error) {
			return t.observationSources().PrepareMany(m, ref, ids, at)
		})
	}, func(w http.ResponseWriter, err *platform.Error) {
		transport.Answer(w, nil, t.i18n.Said(err, t.Language(m, r)))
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
		AuthorizeObservation: func(m platform.Member, app, perm, kind string, roles []string, at time.Time) *platform.Error {
			return authorizationRefusal(t.authorizeNative(caller(m, app), perm, kind, roles, true, authorizationDetails{At: at}))
		},
		AuthorizeRead: func(m platform.Member, app string, q platform.AuthzRequest, at time.Time) (bool, *platform.Error) {
			d := t.authorizeFrom(t.Projection, caller(m, app), q, at, false)
			return len(d.Withheld) > 0, authorizationRefusal(d)
		},
		ReadRecord: func(m platform.Member, app, typ, id string, at time.Time) (json.RawMessage, *platform.Error) {
			return t.objectOwner(t.Projection).ReadRecordFrom(t.Projection, caller(m, app), typ, id, at)
		},
		QueryRecords: func(m platform.Member, typ string, q platform.Query, at time.Time) ([]any, *platform.Error) {
			p, e := t.objectOwner(t.Projection).SelectionFrom(t.Projection, m, typ, q, at)
			return p.Records, e
		},
		ObservationConnections: func() ([]dataowner.Connection, int, *platform.Error) {
			return platform.Find[dataowner.Connection](t.automation(build.ID, false), platform.Query{Limit: 500})
		},
		DataOwner: t.DataOwner, CredentialHeader: t.CredentialHeader,
		ActionSchemaVersion: func(ref platform.AssetRef) (platform.SchemaVersion, error) {
			return dataowner.ObservationSchema(ref, t.App, t.actionSchemaVersion)
		},
		Send:  func(r *http.Request, allowPrivate bool) (*http.Response, error) { return t.sender()(r, allowPrivate) },
		Rules: func() platform.RuleEngine { return t.services.Rules },
	})
}
func (t *Tenant) visibleObservationEvidence(m platform.Member, evidence *platform.ObservationDecisionEvidence, now time.Time) *platform.ObservationDecisionEvidence {
	caller := platform.NewCaller(runtime{t: t, scoped: true}, m, evidence.Definition.Ref.App, false, false)
	return dataowner.VisibleObservationEvidence(evidence, func() (def platform.ObservationDefinition, found bool) {
		if reg, err := t.assetRegistryLocked(); err == nil {
			asset, e := reg.ResolvePinned(evidence.Definition.Ref, evidence.Definition.SourceVersion)
			return def, e == nil && json.Unmarshal(asset.Body, &def) == nil
		}
		return def, false
	}, func(name string, roles []string) bool {
		return t.authorizeNative(caller, name, "read", roles, true).Allow
	}, func(typ, id string, fields []string) bool {
		p := t.authorizeFrom(t.Projection, caller, platform.AuthzRequest{Principal: m.ID, Tenant: t.ID, Kind: "read", Type: typ, Record: id, Fields: fields}, now, false)
		return p.Allow && len(p.Withheld) == 0
	})
}
func (t *Tenant) observationDecision() dataowner.ObservationDecision {
	return dataowner.ObservationDecision{Tenant: t.ID, Sources: t.observationSources(), Admits: t.Admits, App: t.App,
		Prior: func(m platform.Member, k, id string) (*pb.ChangeRecord, *platform.Error, bool) {
			return t.Committed.ReusedPrior(t.apps, t.ID, k, m.ID, id)
		},
		Authorize: func(m platform.Member, app string, act platform.Action, targets bool, at time.Time, src []string) *platform.Error {
			return authorizationRefusal(t.authorizeCapability(platform.NewCaller(runtime{t: t, scoped: true}, m, app, false, false), app, act.Schema, act.Roles, targets, authorizationDetails{At: at, Sources: src}))
		},
		Accept: func(m platform.Member, sub *pb.Submission, ev *platform.ObservationDecisionEvidence, at time.Time) (*pb.ChangeRecord, *platform.Error) {
			if err := t.delegatedBound(m, sub); err != nil {
				return nil, err
			}
			if owner := t.App(sub.GetAuthority()); owner != nil {
				return t.accept(owner, m, t.CurrentSchema(owner, sub), at, acceptOptions{observation: ev})
			}
			return nil, unknown()
		}}
}
func observationEvaluation(a dataowner.ObservationAnswer) (out ObservationEvaluation) {
	if out = (ObservationEvaluation{Observation: a.Observation, Matched: a.Matched, Reused: a.Reused}); a.Receipt != nil {
		out.Receipt = &SubmissionAnswer{Record: a.Receipt}
	}
	return out
}
func (t *Tenant) EvaluateObservation(ctx context.Context, m platform.Member, ref platform.AssetRef, q dataowner.ObservationEvaluate, now time.Time) (ObservationEvaluation, *platform.Error) {
	key, identity, err := dataowner.ObservationRequestIdentity(ref, q)
	if err != nil {
		return ObservationEvaluation{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
	}
	initial, refusal := recordRead(t, ctx, func(t *Tenant) (dataowner.ObservationPrepared, *platform.Error) {
		return t.observationDecision().Prepare(t.authorizationMember(m), ref, q, key, identity, now)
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
	}, func(t *Tenant, decision preparedAccepted, val dataowner.ObservationAnswer, ref *platform.Error) (dataowner.ObservationAnswer, *platform.Error) {
		if len(decision.entry.Body) > 0 {
			if rec, e := t.finishPreparedSubmission(m, decision, nil, ref); rec != nil || e != nil {
				val.Receipt, ref = rec, e
			}
		}
		return val, ref
	})
	return observationEvaluation(answer), refusal
}
func (t *Tenant) EvaluateObservations(at time.Time) {
	if t.businessStopped() || !t.OwnerActive(controlowner.BuildApp) {
		return
	}
	(dataowner.ObservationSchedule{Member: t.Member, Windows: &t.schedules.Windows, Active: t.Projection.ObservationSourceActive, Publisher: t.Projection.ObservationPublisher,
		Definitions: func() ([]platform.Definition, error) {
			defs, _ := coordinatedRecordRead(t, context.Background(), func(t *Tenant) ([]platform.Definition, *platform.Error) {
				d, _ := t.ownedAssetDefinitions(t.definitions)
				return d, nil
			})
			return defs, nil
		},
		Records: func(m platform.Member, obj string, q platform.Query, at time.Time) ([]any, int, *platform.Error) {
			p, e := t.Records(context.Background(), m, obj, q, at)
			return p.Records, p.Total, e
		},
		Evaluate: func(m platform.Member, ref platform.AssetRef, q dataowner.ObservationEvaluate, at time.Time) *platform.Error {
			_, e := t.EvaluateObservation(context.Background(), m, ref, q, at)
			return e
		},
	}).RunDue(at)
}
func (t *Tenant) FieldRows(ctx context.Context, m platform.Member, typ string, q platform.Query, at time.Time) ([]any, *platform.Error) {
	page, err := t.Records(ctx, m, typ, q, at)
	if err == nil && (page.Partial || page.Total != len(page.Records)) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
	}
	return page.Records, err
}

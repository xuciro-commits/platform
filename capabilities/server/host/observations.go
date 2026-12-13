package host

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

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

package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	acceptedformat "platformserver/kernel/acceptedformat"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
)

type TenantImage[Job, Endpoint any] struct {
	Runtime             *SQLCheckpoint                          `json:"runtime,omitempty"`
	Checkpoint          *SnapshotCheckpoint                     `json:"checkpoint,omitempty"`
	DecisionDefinitions map[string]*platform.DecisionDefinition `json:"decisionDefinitions,omitempty"`
	SubmissionSchemas   map[string]platform.SchemaVersion       `json:"submissionSchemas,omitempty"`
	Apps                map[string]json.RawMessage              `json:"apps"`
	Records             map[string][]records.StoredState        `json:"records"`
	Facts               json.RawMessage                         `json:"facts,omitempty"`
	Identities          *protocol.IdentityState                 `json:"identities,omitempty"`
	Audit               []protocol.AuditEntry                   `json:"audit"`
	Refusals            map[string]acceptedformat.Refusal       `json:"refusals,omitempty"`
	AcceptedAnswers     map[string]json.RawMessage              `json:"acceptedAnswers,omitempty"`
	AcceptedInputs      map[string]json.RawMessage              `json:"acceptedInputs,omitempty"`
	ReleaseCandidates   map[string]json.RawMessage              `json:"releaseCandidates,omitempty"`
	ReleaseRequests     map[string]string                       `json:"releaseRequests,omitempty"`
	ReleaseApplied      map[string]string                       `json:"releaseApplied,omitempty"`
	ActiveRelease       string                                  `json:"activeRelease,omitempty"`
	Deliveries          []protocol.Delivery                     `json:"deliveries"`
	Acted               int                                     `json:"acted"`
	Bindings            map[string]string                       `json:"bindings"`
	Works               json.RawMessage                         `json:"works"`
	Queues              map[string][]string                     `json:"queues"`
	Failed              []string                                `json:"failed"`
	Tasks               []protocol.ScheduledTaskState           `json:"tasks"`
	Jobs                []Job                                   `json:"jobs"`
	Connectors          json.RawMessage                         `json:"connectors"`
	Marks               []protocol.ConnectorMark                `json:"marks"`
	LastError           map[string]ConnectorError               `json:"lastError"`
	Notices             []platform.Notification                 `json:"notices"`
	NoticeSeq           int                                     `json:"noticeSeq"`
	Settings            map[string]string                       `json:"settings"`
	Words               map[string]map[string]string            `json:"words,omitempty"`
	Endpoints           []*Endpoint                             `json:"endpoints"`
	Outbound            []acceptedformat.EffectState            `json:"outbound"`
	HostRequests        map[string]protocol.HostControlReceipt  `json:"hostRequests,omitempty"`
	HostLifecycle       string                                  `json:"hostLifecycle,omitempty"`
	RuntimeSelection    map[string]string                       `json:"runtimeSelection,omitempty"`
	DisabledOwners      []string                                `json:"disabledOwners,omitempty"`
	Support             []protocol.SupportGrant                 `json:"support,omitempty"`
	Sealed              map[string]platform.SealedArtifact      `json:"sealed,omitempty"`
	ReleaseOrigins      map[string]platform.ReleaseOrigin       `json:"releaseOrigins,omitempty"`
	Migrations          []protocol.MigrationManifest            `json:"migrations,omitempty"`
	CompositeAnswers    map[string]json.RawMessage              `json:"compositeAnswers,omitempty"`
	Composites          map[string]string                       `json:"composites,omitempty"`
	Staged              map[string]platform.StagedResult        `json:"staged,omitempty"`
	Sequences           map[string]int                          `json:"sequences,omitempty"`
}

func (s *TenantImage[Job, Endpoint]) CaptureEvidence(q *Sequence) error {
	s.Audit, s.Deliveries = q.AuditLog.SnapshotState()
	if facts := q.Claims.Facts.Records(q.ID); len(facts) > 0 {
		var err error
		if s.Facts, err = protocol.Protos(facts); err != nil {
			return err
		}
	}
	if identities := q.Claims.Identity.State(); len(identities.Entities) > 0 || len(identities.Redirects) > 0 {
		s.Identities = &identities
	}
	return nil
}

func (s *TenantImage[Job, Endpoint]) RestoreEvidence(q *Sequence) error {
	if len(s.Facts) > 0 {
		facts, err := protocol.Unprotos[*pb.FactRecord](s.Facts)
		if err != nil {
			return err
		}
		q.Claims.Facts.Restore(q.ID, facts)
	}
	if s.Identities != nil {
		q.Claims.Identity.Restore(*s.Identities)
	}
	return nil
}

func (s *TenantImage[Job, Endpoint]) CaptureOperations(q *Sequence) error {
	var err error
	if s.Works, err = protocol.Protos(q.Works.All()); err != nil {
		return err
	}
	descriptors, marks := q.ConnectorRoster.State()
	if s.Connectors, err = protocol.Protos(descriptors); err != nil {
		return err
	}
	s.Marks = marks
	s.LastError = q.ConnectorRoster.LastErrors()
	s.Notices, s.NoticeSeq = q.Notices.State()
	s.Sequences = q.Sequences.Clone()
	return nil
}

func (s *TenantImage[Job, Endpoint]) RestoreOperations(q *Sequence) error {
	works, err := protocol.Unprotos[*pb.Work](s.Works)
	if err != nil {
		return err
	}
	descriptors, err := protocol.Unprotos[*pb.ConnectorDescriptor](s.Connectors)
	if err != nil {
		return err
	}
	q.Works.Restore(works)
	q.ConnectorRoster.Restore(descriptors, s.Marks, s.LastError)
	q.Notices.Restore(s.Notices, s.NoticeSeq)
	q.Sequences.Restore(s.Sequences)
	return nil
}

type TenantSnapshots[Job, Endpoint any] struct {
	Compatibility func() (SnapshotCompatibility, error)
	Build         func() string
	Apps          []platform.Service
	AppOf         func(string) platform.Service
	Inputs        func(string) platform.AcceptedInputApp
	ReadCandidate func(string, []byte) (protocol.ReleaseCandidate, error)
	Quarantined   func() bool
	Pending       func() bool
	Scopes        func() bool
	Detach        func()
	Invalidate    func()
	CheckRecord   func(any) error
	Capture       func(image *TenantImage[Job, Endpoint]) (func(), error)
	Definitions   func(image *TenantImage[Job, Endpoint], held map[string][]records.StoredState) error
	Services      func(image *TenantImage[Job, Endpoint]) error
	Operations    func(image *TenantImage[Job, Endpoint]) error
}

func (c SnapshotCompatibility) StorageKey(code string, raw []byte) (string, error) {
	runtime, err := ReadCheckpoint(raw)
	if err != nil {
		return "", err
	}
	if runtime != nil {
		return c.RuntimeKey(code)
	}
	return c.Key(code)
}

func (h TenantSnapshots[Job, Endpoint]) Snapshot(q *Sequence, position func() int64) (json.RawMessage, int64, error) {
	compatibility, err := h.Compatibility()
	if err != nil {
		return nil, 0, err
	}
	var read persistence.StateReadView
	var ownsRead bool
	defer func() {
		if read != nil && ownsRead {
			_ = read.Close()
		}
	}()
	s, seq, err := h.capture(q, position, true, func() (func(), error) {
		if q.Projection.Current().View() != nil {
			read = q.Projection.Current().View()
			if h.Scopes() {
				ownsRead = true
				return h.Detach, nil
			}
			return nil, nil
		}
		var views persistence.StateReadViews
		switch value := q.Projection.Current().Backend().(type) {
		case persistence.StateReadViews:
			views = value
		default:
			return nil, nil
		}
		var err error
		read, err = views.BeginStateRead(context.Background(), q.ID, q.Projection.Current().Applied())
		if err != nil {
			return nil, err
		}
		ownsRead = true
		q.Projection.Current().Bind(read)
		return h.Detach, nil
	})
	if err != nil {
		return nil, 0, err
	}
	if compatibility.Host != "" {
		s.Checkpoint = &SnapshotCheckpoint{SnapshotCompatibility: compatibility, Tenant: q.ID, Position: seq, Build: h.Build()}
	}
	raw, err := json.Marshal(s)
	return raw, seq, err
}

func (h TenantSnapshots[Job, Endpoint]) SnapshotRuntime(q *Sequence, ctx context.Context, j persistence.Journals) (json.RawMessage, int64, error) {
	raw, seq, _, release, err := h.SnapshotRuntimePinned(q, ctx, j)
	release()
	return raw, seq, err
}

// SnapshotRuntimePinned captures like SnapshotRuntime. When the capture owns its SQL read view, the
// view stays open and its PostgreSQL snapshot is exported, so the checkpoint can copy the SQL state at
// exactly the captured position while later writes go on. The caller calls release after saving.
func (h TenantSnapshots[Job, Endpoint]) SnapshotRuntimePinned(q *Sequence, ctx context.Context, j persistence.Journals) (json.RawMessage, int64, string, func(), error) {
	none := func() {}
	var views persistence.StateReadViews
	switch value := j.(type) {
	case persistence.StateReadViews:
		views = value
	}
	if views == nil || q.Projection.Current().Backend() == nil {
		raw, seq, err := h.Snapshot(q, func() int64 { return j.Position(q.ID) })
		return raw, seq, "", none, err
	}
	compatibility, err := h.Compatibility()
	if err != nil {
		return nil, 0, "", none, err
	}
	var view persistence.StateReadView
	var viewErr error
	var ownsRead bool
	var forkedApps []platform.Service
	s, seq, err := h.captureWithApps(q, func() int64 {
		position := j.Position(q.ID)
		if q.Projection.Current().View() != nil {
			if openErr := q.Projection.Current().EnsureOpen(); openErr != nil {
				viewErr = openErr
				return position
			}
			view = q.Projection.Current().View()
			if view.Position() != position {
				viewErr = fmt.Errorf("tenant %s: SQL snapshot view position differs", q.ID)
				return position
			}
			forkedApps, viewErr = ForkApps(h.Apps)
			if h.Scopes() {
				ownsRead = true
				h.Detach()
			}
		} else {
			view, viewErr = views.BeginStateRead(ctx, q.ID, position)
			ownsRead = true
			if viewErr == nil {
				forkedApps, viewErr = ForkApps(h.Apps)
				if viewErr == nil {
					for _, fa := range forkedApps {
						fa.Authority().UseChangeArchive(NewChangeArchive(ctx, view, q.ID, fa.Manifest().ID, nil))
					}
				}
			}
		}
		return position
	}, false, false, nil)
	if err != nil {
		if view != nil && ownsRead {
			_ = view.Close()
		}
		return nil, 0, "", none, err
	}
	if viewErr != nil {
		if view != nil && ownsRead {
			_ = view.Close()
		}
		return nil, 0, "", none, viewErr
	}
	if view == nil {
		return nil, 0, "", none, fmt.Errorf("tenant %s: SQL snapshot read view unavailable", q.ID)
	}
	release := none
	if ownsRead {
		release = func() { _ = view.Close() }
	}
	for _, a := range forkedApps {
		appRaw, snapErr := a.Snapshot()
		if snapErr != nil {
			release()
			return nil, 0, "", none, fmt.Errorf("tenant %s: app %s: %v", q.ID, a.Manifest().ID, snapErr)
		}
		s.Apps[a.Manifest().ID] = appRaw
	}
	digest, err := view.Checkpoint(ctx, q.ID)
	if err != nil {
		release()
		return nil, 0, "", none, err
	}
	pinned := ""
	if ownsRead {
		pinned, _ = view.ExportSnapshot(ctx)
	}
	s.Runtime = &SQLCheckpoint{Format: SQLCheckpointFormat, Position: seq, Records: digest}
	compatibility.Host = TenantSQLSnapshotFormat
	s.Checkpoint = &SnapshotCheckpoint{SnapshotCompatibility: compatibility, Tenant: q.ID, Position: seq, Build: h.Build()}
	raw, err := json.Marshal(s)
	if err != nil {
		release()
		return nil, 0, "", none, err
	}
	return raw, seq, pinned, release, nil
}

func (h TenantSnapshots[Job, Endpoint]) Checkpoint(q *Sequence, ctx context.Context, j persistence.Journals, code string) (int64, error) {
	state, seq, pinned, release, err := h.SnapshotRuntimePinned(q, ctx, j)
	if err != nil {
		return 0, err
	}
	defer release()
	compatibility, err := h.Compatibility()
	if err != nil {
		return 0, err
	}
	key, err := compatibility.StorageKey(code, state)
	if err != nil {
		return 0, err
	}
	if err = SaveCheckpoint(persistence.WithSnapshot(ctx, pinned), j, q.ID, seq, key, state); err != nil {
		return 0, err
	}
	return seq, nil
}

func (h TenantSnapshots[Job, Endpoint]) capture(q *Sequence, position func() int64, includeRows bool, prepare func() (func(), error)) (TenantImage[Job, Endpoint], int64, error) {
	return h.captureWithApps(q, position, includeRows, true, prepare)
}

func (h TenantSnapshots[Job, Endpoint]) captureWithApps(q *Sequence, position func() int64, includeRows, snapshotApps bool, prepare func() (func(), error)) (TenantImage[Job, Endpoint], int64, error) {
	q.Lane.Lock()
	defer q.Lane.Unlock()
	var none TenantImage[Job, Endpoint]
	if h.Quarantined() {
		return none, 0, fmt.Errorf("tenant %s is quarantined", q.ID)
	}
	if h.Pending() {
		return none, 0, fmt.Errorf("tenant %s: events pending", q.ID)
	}
	if prepare != nil {
		cleanup, err := prepare()
		if err != nil {
			return none, 0, err
		}
		if cleanup != nil {
			defer cleanup()
		}
	}
	s := TenantImage[Job, Endpoint]{Apps: map[string]json.RawMessage{}, Records: map[string][]records.StoredState{}, Bindings: map[string]string{}, Queues: map[string][]string{}}
	if snapshotApps {
		for _, a := range h.Apps {
			raw, err := a.Snapshot()
			if err != nil {
				return none, 0, fmt.Errorf("tenant %s: app %s: %v", q.ID, a.Manifest().ID, err)
			}
			s.Apps[a.Manifest().ID] = raw
		}
	}
	if includeRows {
		rows := map[string][]*records.Row{}
		func() {
			q.Projection.Lock()
			defer q.Projection.Unlock()
			for typ, et := range q.Projection.Types() {
				rows[typ] = make([]*records.Row, 0, et.Rows().Len())
				for _, value := range et.Rows().All() {
					rows[typ] = append(rows[typ], value)
				}
			}
		}()
		for typ, list := range rows {
			saved := make([]records.StoredState, len(list))
			for i, r := range list {
				raw, err := r.Image()
				if err != nil {
					return none, 0, err
				}
				head, err := r.HistoryDigest()
				if err != nil {
					return none, 0, err
				}
				saved[i] = records.StoredState{HistoryHead: head, Value: raw, Format: r.Format, History: r.RecordHistory(), Projection: records.CloneProjection(r.Projection), Extraction: r.Extraction}
			}
			slices.SortFunc(saved, func(a, b records.StoredState) int { return strings.Compare(string(a.Value), string(b.Value)) })
			s.Records[typ] = saved
		}
		state := q.Committed.SnapshotState()
		s.DecisionDefinitions, s.SubmissionSchemas, s.CompositeAnswers = state.DecisionDefinitions, state.SubmissionSchemas, state.CompositeAnswers
		s.Refusals, s.AcceptedAnswers, s.AcceptedInputs, s.Composites = state.Refusals, state.AcceptedAnswers, state.AcceptedInputs, state.Composites
	}
	unlock, err := h.Capture(&s)
	if err != nil {
		return none, 0, err
	}
	defer unlock()
	seq := position()
	if seq == 0 {
		seq = q.SnapshotPosition
	}
	q.SnapshotPosition = seq
	return s, seq, nil
}

func (h TenantSnapshots[Job, Endpoint]) Restore(q *Sequence, raw json.RawMessage) error {
	return h.restore(q, raw, true)
}

// RestoreUnpublished requires an isolated recovery target or the live tenant lane.
func (h TenantSnapshots[Job, Endpoint]) RestoreUnpublished(q *Sequence, raw json.RawMessage) error {
	return h.restore(q, raw, false)
}

func (h TenantSnapshots[Job, Endpoint]) restore(q *Sequence, raw json.RawMessage, published bool) error {
	var s TenantImage[Job, Endpoint]
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	if s.Runtime != nil && (s.Runtime.Format != SQLCheckpointFormat || len(s.Records) != 0 || q.Projection.Current().Backend() == nil || q.Projection.Current().View() == nil || q.Projection.Current().View().Position() != s.Runtime.Position) {
		return fmt.Errorf("tenant %s: SQL checkpoint requires its matching runtime store", q.ID)
	}
	if s.Checkpoint != nil {
		compatibility, err := h.Compatibility()
		if err != nil {
			return err
		}
		if err := compatibility.Check(q.ID, raw, s.Checkpoint.Position, h.Build()); err != nil {
			return err
		}
	}
	if published {
		q.Lane.Lock()
		defer q.Lane.Unlock()
	}
	h.Invalidate()
	if s.Checkpoint != nil {
		q.SnapshotPosition = s.Checkpoint.Position
	}
	q.Projection.Current().SelectRelease(s.ActiveRelease)
	if len(s.Apps) != len(h.Apps) {
		return fmt.Errorf("tenant %s: the snapshot has %d apps, the tenant %d", q.ID, len(s.Apps), len(h.Apps))
	}
	for _, a := range h.Apps {
		raw, saved := s.Apps[a.Manifest().ID]
		if !saved {
			return fmt.Errorf("tenant %s: app %s has no snapshot", q.ID, a.Manifest().ID)
		}
		if err := a.Restore(raw); err != nil {
			return fmt.Errorf("tenant %s: app %s: %v", q.ID, a.Manifest().ID, err)
		}
	}
	held, err := q.RestoreRecords(s.Records, h.CheckRecord)
	if err != nil {
		return err
	}
	if err := h.Definitions(&s, held); err != nil {
		return err
	}
	if err := q.Projection.RebuildLedgerBalances(); err != nil {
		return err
	}
	if err := q.Projection.ValidateLinkConstraints(); err != nil {
		return err
	}
	if err := h.Services(&s); err != nil {
		return err
	}
	if err := q.RestoreCommitted(CommittedState{DecisionDefinitions: s.DecisionDefinitions, SubmissionSchemas: s.SubmissionSchemas, CompositeAnswers: s.CompositeAnswers, Refusals: s.Refusals, AcceptedAnswers: s.AcceptedAnswers, AcceptedInputs: s.AcceptedInputs, Composites: s.Composites},
		ReleaseSnapshot{Requests: s.ReleaseRequests, Applied: s.ReleaseApplied, Candidates: s.ReleaseCandidates, Active: s.ActiveRelease},
		h.Apps, h.AppOf, h.Inputs, h.ReadCandidate); err != nil {
		return err
	}
	return h.Operations(&s)
}

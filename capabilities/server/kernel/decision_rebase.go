package kernel

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
)

type RebaseInput struct {
	Sequence      *Sequence
	LiveStore     *records.Store
	LiveAuthority platform.Authority
	Sources       ResultSources
	App           string
	Member        platform.Member
	Submission    *pb.Submission
	OldReceipt    *pb.ChangeRecord
	Binding       *platform.SchemaVersion
	Source        *ClaimSet
	SubmittedAt   time.Time
}

func (d *Decision) Rebase(in RebaseInput) (persistence.Entry, *pb.ChangeRecord, string) {
	if d.Failure != nil || in.OldReceipt == nil || in.Source != nil ||
		in.Sources.Controlled || in.Sources.Pending ||
		len(d.Installations) > 0 || len(d.Publications) > 0 ||
		len(d.Intents) > 0 || d.Notices.Changed() ||
		len(d.OperationCancels) > 0 || len(d.OperationAnswers) > 0 ||
		len(d.CallbackWrites) > 0 || len(d.BusinessFacts) > 0 ||
		len(d.Iterations) > 0 || d.Hops > 0 || d.TransactionSteps > 0 ||
		d.ObservationInput != nil {
		return persistence.Entry{}, nil, "state"
	}
	if savedStates, err := SavedStatesWithDigests(d.States, d.StateBases, d.StateBaseDigests); err != nil || len(savedStates) > 0 {
		return persistence.Entry{}, nil, "state"
	}
	if len(d.Allocated) > 0 {
		return persistence.Entry{}, nil, "sequence"
	}
	for _, obs := range d.Observations {
		if string(bytes.TrimSpace(obs.Body)) != "[]" {
			return persistence.Entry{}, nil, "state"
		}
	}
	if len(d.Events) != 1 || len(d.Logs) != 1 || d.Events[0].App != in.App || !proto.Equal(d.Events[0].Record, in.OldReceipt) {
		return persistence.Entry{}, nil, "state"
	}
	if in.LiveAuthority == nil {
		return persistence.Entry{}, nil, "state"
	}
	stagedLog := in.LiveAuthority.ForkAcceptedChanges()
	key := in.OldReceipt.GetSubmission().GetIdempotencyKey()
	if in.Sequence != nil {
		in.Sequence.setFreshKey(in.App, key, true)
	}
	newReceipt, refusal := stagedLog.SubmitChecked(in.OldReceipt.GetSubmission(), in.SubmittedAt, func() *platform.Error { return nil }, nil)
	if in.Sequence != nil {
		in.Sequence.setFreshKey(in.App, key, false)
	}
	if refusal != nil || newReceipt.GetRevision() != in.OldReceipt.GetRevision() {
		return persistence.Entry{}, nil, "record_conflict"
	}
	newChangeID := newReceipt.GetChangeId()
	oldChangeID := in.OldReceipt.GetChangeId()
	oldRecorded := in.OldReceipt.GetRecordedTime().AsTime()
	oldRecordedText := ""
	if !oldRecorded.Equal(newReceipt.GetRecordedTime().AsTime()) && !oldRecorded.IsZero() {
		oldRecordedText = oldRecorded.UTC().Format(time.RFC3339Nano)
	}

	writes := slices.Sorted(d.Records.Writes())
	if len(writes) == 0 {
		return persistence.Entry{}, nil, "state"
	}
	priors := make(map[string]*records.Row, len(writes))
	values := make(map[string]any, len(writes))

	d.Records.Lock()
	for _, ref := range writes {
		if oldChangeID != "" && strings.Contains(ref, oldChangeID) {
			d.Records.Unlock()
			return persistence.Entry{}, nil, "change_stamp"
		}
		cw, exists := d.ConstraintWrites[ref]
		if !exists || len(d.Writers[ref]) != 1 || d.Writers[ref][0] != in.App {
			d.Records.Unlock()
			return persistence.Entry{}, nil, "state"
		}
		typ, id, _ := strings.Cut(ref, "/")
		et := d.Records.Type(typ)
		if et == nil || et.Info().Ledger != nil {
			d.Records.Unlock()
			return persistence.Entry{}, nil, "state"
		}
		after := et.Rows().Get(id)
		if after == nil {
			d.Records.Unlock()
			return persistence.Entry{}, nil, "state"
		}
		cleanCopy := records.Copy(et.Info().Go, after.Value.Interface())
		hdr := records.Header(cleanCopy)
		hdr.Created, hdr.Changed = platform.Stamp{}, platform.Stamp{}
		cleanJSON, err := json.Marshal(cleanCopy.Interface())
		if err != nil {
			d.Records.Unlock()
			return persistence.Entry{}, nil, "state"
		}
		if oldChangeID != "" && bytes.Contains(cleanJSON, []byte(oldChangeID)) {
			d.Records.Unlock()
			return persistence.Entry{}, nil, "change_stamp"
		}
		if oldRecordedText != "" && bytes.Contains(cleanJSON, []byte(oldRecordedText)) {
			d.Records.Unlock()
			return persistence.Entry{}, nil, "change_stamp"
		}
		priors[ref] = cw.Before
		values[ref] = after.Value.Interface()
	}
	d.Records.Unlock()

	d.Records.RebaseOnto(in.LiveStore, priors)
	d.Records.Lock()
	for _, ref := range writes {
		typ, id, _ := strings.Cut(ref, "/")
		et := d.Records.Type(typ)
		v := records.Copy(et.Info().Go, values[ref])
		rewritten, refusal := records.Write(et.Info(), newReceipt, priors[ref], v)
		if refusal != nil {
			d.Records.Unlock()
			return persistence.Entry{}, nil, "state"
		}
		if err := et.SetRow(id, rewritten); err != nil {
			d.Records.Unlock()
			return persistence.Entry{}, nil, "state"
		}
		d.Records.RememberChange(in.App+"/"+newChangeID, ref)
	}
	d.Records.Unlock()

	d.Logs = map[platform.Authority]platform.ChangeLog{in.LiveAuthority: stagedLog}
	d.Events[0].Record = newReceipt

	oldKey := in.App + "/" + oldChangeID
	newKey := in.App + "/" + newChangeID
	if oldKey != newKey {
		if def, exists := d.Definitions[oldKey]; exists {
			delete(d.Definitions, oldKey)
			d.Definitions[newKey] = def
		}
		if chg, exists := d.Changed[oldKey]; exists {
			delete(d.Changed, oldKey)
			d.Changed[newKey] = chg
		}
		if len(d.AIWrites) > 0 {
			up := make(map[string]AIWrite, len(d.AIWrites))
			for k, w := range maps.All(d.AIWrites) {
				if w.Change == oldChangeID {
					w.Change = newChangeID
					k = w.Target + "\x00" + newChangeID
				}
				up[k] = w
			}
			d.AIWrites = up
		}
	}
	if d.finalChecked {
		d.finalStore = d.Records
		d.finalMutation = d.Records.Mutation()
	}

	if len(d.EventPlans) == 1 && len(d.EventPlans[0].Effects) == 0 {
		cachedPlan := d.EventPlans[0]
		in.Sources.Plan = func(platform.Event) (protocol.AcceptedEventPlan, *platform.Error) {
			return cachedPlan, nil
		}
	}
	raw, refusal, err := d.Outcome(in.Sources, d.outcomeHooks, in.App, in.Submission, newReceipt, nil, in.Binding, nil, in.SubmittedAt)
	if err != nil || refusal != nil {
		return persistence.Entry{}, nil, "state"
	}
	return AcceptedEntry(in.App, in.Member, raw, in.SubmittedAt, nil), newReceipt, ""
}

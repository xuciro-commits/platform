package objects

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"platformserver/kernel/protocol"
	"slices"
	"strings"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

type ApplyEditsRequest struct {
	Key  string `json:"key"`
	Step string `json:"step,omitempty"`
}

type EditProposalSource struct {
	Operation   func() (platform.OperationResult, *platform.Error)
	AI          func() (platform.OperationResult, *platform.Error)
	FlowRun     func() (protocol.FlowInstance, *platform.Error)
	RetainedRun func() (protocol.FunctionRun, bool)
	ReadStaged  func(platform.StagedResult) ([]byte, error)
	Entity      func(typ string) (platform.RecordTypeInfo, bool)
	ActionTitle func(schema string) string
	Record      func(typ, id string) (RecordView, bool)
}

func (s EditProposalSource) loadRaw(engine, step string) (platform.EditProposal, *platform.Error) {
	var raw json.RawMessage
	switch engine {
	case "compute":
		result, refusal := s.Operation()
		if refusal != nil {
			return platform.EditProposal{}, refusal
		}
		if result.State != "completed" {
			return platform.EditProposal{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Wait for the function to finish before reviewing edits")
		}
		raw = result.Output
	case "ai":
		result, refusal := s.AI()
		if refusal != nil {
			return platform.EditProposal{}, refusal
		}
		if result.State != "completed" {
			return platform.EditProposal{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Wait for the function to finish before reviewing edits")
		}
		raw = result.Output
	case "flow":
		run, refusal := s.FlowRun()
		if refusal != nil {
			return platform.EditProposal{}, refusal
		}
		if run.State != "done" || step == "" {
			return platform.EditProposal{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Choose an edit proposal from a completed flow step")
		}
		raw = run.Outputs[step]
	default:
		return platform.EditProposal{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose a function call")
	}

	var env platform.EditProposalEnvelope
	if bytes.Contains(raw, []byte(platform.EditProposalRefVersion)) && json.Unmarshal(raw, &env) == nil && env.Kind == platform.EditProposalRefVersion {
		if s.ReadStaged == nil || env.Staged == nil {
			return platform.EditProposal{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The externalized edit proposal is unavailable")
		}
		stagedBytes, err := s.ReadStaged(*env.Staged)
		if err != nil {
			return platform.EditProposal{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The externalized edit proposal failed verification")
		}
		sum := sha256.Sum256(stagedBytes)
		actualSHA := hex.EncodeToString(sum[:])
		if env.SHA256 != "" && actualSHA != env.SHA256 || env.Size > 0 && len(stagedBytes) != env.Size {
			return platform.EditProposal{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The externalized edit proposal digest differs")
		}
		if err := platform.EditProposalSchema().Validate(stagedBytes, 16<<20); err != nil {
			return platform.EditProposal{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "This function did not return an edit proposal")
		}
		var proposal platform.EditProposal
		if err := json.Unmarshal(stagedBytes, &proposal); err != nil {
			return proposal, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
		}
		summary := env.Summary
		proposal.FileRef = env.FileRef
		proposal.SHA256 = actualSHA
		proposal.Size = len(stagedBytes)
		proposal.Summary = &summary
		return proposal, nil
	}

	var legacyStaged struct {
		Staged *platform.StagedResult `json:"staged"`
	}
	if bytes.Contains(raw, []byte(`"staged"`)) && json.Unmarshal(raw, &legacyStaged) == nil && legacyStaged.Staged != nil && s.ReadStaged != nil {
		stagedBytes, err := s.ReadStaged(*legacyStaged.Staged)
		if err != nil {
			return platform.EditProposal{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The externalized edit proposal failed verification")
		}
		if err := platform.EditProposalSchema().Validate(stagedBytes, 16<<20); err != nil {
			return platform.EditProposal{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "This function did not return an edit proposal")
		}
		var proposal platform.EditProposal
		if err := json.Unmarshal(stagedBytes, &proposal); err != nil {
			return proposal, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
		}
		sum := sha256.Sum256(stagedBytes)
		summary := platform.SummarizeEditProposal(proposal)
		proposal.FileRef = legacyStaged.Staged.Key
		proposal.SHA256 = hex.EncodeToString(sum[:])
		proposal.Size = len(stagedBytes)
		proposal.Summary = &summary
		return proposal, nil
	}

	notProposalMsg := "This function did not return an edit proposal"
	if engine == "flow" {
		notProposalMsg = "This flow step did not return an edit proposal"
	}
	if err := platform.EditProposalSchema().Validate(raw, 48<<10); err != nil {
		return platform.EditProposal{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, notProposalMsg)
	}
	var proposal platform.EditProposal
	if err := json.Unmarshal(raw, &proposal); err != nil {
		return proposal, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
	}
	sum := sha256.Sum256(raw)
	summary := platform.SummarizeEditProposal(proposal)
	proposal.SHA256 = hex.EncodeToString(sum[:])
	proposal.Size = len(raw)
	proposal.Summary = &summary
	return proposal, nil
}

func (s EditProposalSource) Read(engine, step string) (platform.EditProposal, *platform.Error) {
	proposal, refusal := s.loadRaw(engine, step)
	if refusal != nil {
		return proposal, refusal
	}
	if s.RetainedRun != nil {
		if run, ok := s.RetainedRun(); ok {
			proposal.Decision = run.Decision
			proposal.DecidedBy = run.DecidedBy
		}
	}
	summary := platform.EditProposalSummary{Total: len(proposal.Edits), Types: map[string]int{}}
	for i := range proposal.Edits {
		edit := &proposal.Edits[i]
		if edit.Type != "" {
			summary.Types[edit.Type]++
		}
		op := platform.ClassifyProposedSchema(edit.Schema, edit.Revision)
		var info platform.RecordTypeInfo
		var hasInfo bool
		if s.Entity != nil {
			info, hasInfo = s.Entity(edit.Type)
			if hasInfo {
				edit.TypeTitle = info.Title
			}
		}
		nextState := ""
		if hasInfo && info.Lifecycle != nil {
			for _, tr := range info.Lifecycle.Transitions {
				if tr.Schema == edit.Schema {
					if edit.ActionTitle == "" {
						edit.ActionTitle = tr.Title
					}
					if len(tr.To) == 1 {
						nextState = tr.To[0]
						if nextState == "voided" || nextState == "reversed" {
							op = "reverse"
						}
					}
					break
				}
			}
		}
		if edit.ActionTitle == "" && s.ActionTitle != nil {
			edit.ActionTitle = s.ActionTitle(edit.Schema)
		}
		edit.Operation = op
		switch op {
		case "create":
			summary.Creates++
		case "reverse":
			summary.Reversals++
		default:
			summary.Updates++
		}

		var payloadMap map[string]any
		_ = json.Unmarshal([]byte(edit.Payload), &payloadMap)

		if s.Record == nil {
			if op == "create" {
				edit.After = payloadMap
			}
			continue
		}

		var view RecordView
		exists := false
		if edit.ID != "" {
			view, exists = s.Record(edit.Type, edit.ID)
		}
		var currentRev uint32
		if exists && view.Record != nil {
			var hdr struct {
				Revision uint32 `json:"revision"`
			}
			_ = json.Unmarshal(platform.Raw(view.Record), &hdr)
			currentRev = hdr.Revision
		}
		edit.CurrentRevision = currentRev
		if exists && hasInfo && info.Display != "" {
			if disp, ok := view.Values[info.Display]; ok && disp != nil {
				edit.TargetTitle = fmt.Sprint(disp)
			}
		}
		if edit.TargetTitle == "" {
			edit.TargetTitle = edit.ID
		}
		edit.Refs = view.Refs

		isDecided := proposal.Decision == "adopted" || proposal.Decision == "rejected" || proposal.Decision == "expired"
		if op == "create" {
			if !isDecided && edit.ID != "" && exists {
				edit.Conflict = fmt.Sprintf("Record %s/%s already exists at revision %d", edit.Type, edit.ID, currentRev)
				proposal.Conflicts++
			}
			edit.After = payloadMap
			continue
		}

		if !exists {
			if !isDecided {
				edit.Conflict = fmt.Sprintf("Record %s/%s is missing or unreadable", edit.Type, edit.ID)
				proposal.Conflicts++
			}
			edit.After = payloadMap
			continue
		}

		if !isDecided && currentRev != edit.Revision {
			edit.Conflict = fmt.Sprintf("Revision drifted on %s/%s: expected %d, current %d", edit.Type, edit.ID, edit.Revision, currentRev)
			proposal.Conflicts++
		}

		before := cloneProposalValues(view.Values)
		after := cloneProposalValues(view.Values)
		for k, v := range payloadMap {
			if !hasInfo {
				after[k] = v
				continue
			}
			if _, isField := info.Field(k); isField {
				after[k] = v
			}
		}
		if hasInfo && info.Lifecycle != nil && nextState != "" {
			after[info.Lifecycle.Field] = nextState
		}
		if strings.HasSuffix(edit.Schema, ".reverse") {
			after["reversed"] = true
			if hasInfo && info.Ledger != nil {
				for _, bal := range info.Ledger.Balances {
					for _, m := range bal.Measures {
						if slices.Contains(bal.Measures, m) {
							after[m] = negatePreviewMeasure(after[m])
						}
					}
				}
			}
		}
		edit.Before = before
		edit.After = after
	}
	proposal.Summary = &summary
	return proposal, nil
}

func (s EditProposalSource) PrepareApply(engine, key, step string) ([]protocol.CompositeEdit, *platform.Error) {
	if strings.TrimSpace(key) == "" {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose a stable request key")
	}
	proposal, refusal := s.loadRaw(engine, step)
	if refusal != nil {
		return nil, refusal
	}
	edits := make([]protocol.CompositeEdit, 0, len(proposal.Edits)+1)
	for _, edit := range proposal.Edits {
		if !json.Valid([]byte(edit.Payload)) {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A proposed action needs JSON inputs")
		}
		revision := edit.Revision
		edits = append(edits, protocol.CompositeEdit{
			Schema:           edit.Schema,
			Target:           &pb.EntityRef{Type: edit.Type, Id: edit.ID},
			Payload:          json.RawMessage(edit.Payload),
			ExpectedRevision: &revision,
		})
	}
	if s.RetainedRun != nil {
		if run, ok := s.RetainedRun(); ok && run.ID != "" {
			edits = append(edits, protocol.CompositeEdit{
				Schema:  protocol.SchemaProposalAdopt,
				Target:  &pb.EntityRef{Type: protocol.FunctionCallType, Id: run.ID},
				Payload: json.RawMessage("{}"),
			})
		}
	}
	return edits, nil
}

func cloneProposalValues(in map[string]any) map[string]any {
	if len(in) == 0 {
		return map[string]any{}
	}
	out := maps.Clone(in)
	for k, v := range out {
		if m, ok := v.(map[string]any); ok {
			if kind, hasKind := m["kind"].(string); hasKind && m["value"] != nil && len(m) == 2 && (kind == "decimal" || kind == "integer") {
				out[k] = m["value"]
			} else {
				out[k] = maps.Clone(m)
			}
		}
	}
	return out
}

func negatePreviewMeasure(v any) any {
	switch x := v.(type) {
	case float64:
		return -x
	case int64:
		return -x
	case int:
		return -x
	case string:
		if strings.HasPrefix(x, "-") {
			return strings.TrimPrefix(x, "-")
		}
		if x != "" && x != "0" {
			return "-" + x
		}
		return x
	case map[string]any:
		cp := maps.Clone(x)
		if amt, ok := cp["amount"].(float64); ok {
			cp["amount"] = -amt
		} else if amtStr, ok := cp["amount"].(string); ok {
			cp["amount"] = negatePreviewMeasure(amtStr)
			if baseStr, ok := cp["baseAmount"].(string); ok {
				cp["baseAmount"] = negatePreviewMeasure(baseStr)
			}
		}
		return cp
	}
	return v
}

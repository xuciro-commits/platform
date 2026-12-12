package platform

import (
	"bytes"
	"encoding/json"
	"strings"
)

const (
	EditProposalVersion    = "edit-proposal/v1"
	EditProposalRefVersion = "edit-proposal-ref/v1"
	MaxInlineProposalBytes = 16 << 10
	MaxProposedActions     = 256
)

type EditProposalSummary struct {
	Total     int            `json:"total"`
	Creates   int            `json:"creates"`
	Updates   int            `json:"updates"`
	Reversals int            `json:"reversals"`
	Types     map[string]int `json:"types,omitempty"`
}

type EditProposalEnvelope struct {
	Kind    string              `json:"kind"`
	FileRef string              `json:"fileRef"`
	SHA256  string              `json:"sha256"`
	Size    int                 `json:"size"`
	Staged  *StagedResult       `json:"staged,omitempty"`
	Summary EditProposalSummary `json:"summary"`
}

type EditProposal struct {
	Kind      string               `json:"kind"`
	Edits     []ProposedAction     `json:"edits"`
	FileRef   string               `json:"fileRef,omitempty"`
	SHA256    string               `json:"sha256,omitempty"`
	Size      int                  `json:"size,omitempty"`
	Summary   *EditProposalSummary `json:"summary,omitempty"`
	Conflicts int                  `json:"conflicts,omitempty"`
	Decision  string               `json:"decision,omitempty"`
	DecidedBy string               `json:"decidedBy,omitempty"`
}

type ProposedAction struct {
	Schema          string                       `json:"schema"`
	Type            string                       `json:"type"`
	ID              string                       `json:"id"`
	Payload         string                       `json:"payload"`
	Revision        uint32                       `json:"revision"`
	Operation       string                       `json:"operation,omitempty"`
	TypeTitle       string                       `json:"typeTitle,omitempty"`
	ActionTitle     string                       `json:"actionTitle,omitempty"`
	TargetTitle     string                       `json:"targetTitle,omitempty"`
	CurrentRevision uint32                       `json:"currentRevision,omitempty"`
	Conflict        string                       `json:"conflict,omitempty"`
	Before          map[string]any               `json:"before,omitempty"`
	After           map[string]any               `json:"after,omitempty"`
	Refs            map[string]map[string]string `json:"refs,omitempty"`
}

func EditProposalSchema() ValueSchema {
	return ValueSchema{Type: "object", Required: []string{"kind", "edits"}, Properties: map[string]ValueSchema{
		"kind": {Type: "string", Enum: []string{EditProposalVersion}},
		"edits": {Type: "array", MinItems: 1, MaxItems: MaxProposedActions, Items: &ValueSchema{Type: "object", Required: []string{"schema", "type", "id", "payload", "revision"}, Properties: map[string]ValueSchema{
			"schema": {Type: "string"}, "type": {Type: "string"}, "id": {Type: "string"}, "payload": {Type: "string", Description: "The proposed action's JSON inputs"}, "revision": {Type: "integer"},
		}}},
	}}
}

func ClassifyProposedSchema(schema string, revision uint32) string {
	if strings.HasSuffix(schema, ".create") {
		return "create"
	}
	verb := strings.ToLower(schema[strings.LastIndex(schema, ".")+1:])
	if verb == "reverse" || strings.HasPrefix(verb, "reverse") || strings.HasPrefix(verb, "void") {
		return "reverse"
	}
	if revision == 0 {
		return "create"
	}
	return "update"
}

func SummarizeEditProposal(p EditProposal) EditProposalSummary {
	s := EditProposalSummary{Total: len(p.Edits), Types: map[string]int{}}
	for _, e := range p.Edits {
		if e.Type != "" {
			s.Types[e.Type]++
		}
		switch ClassifyProposedSchema(e.Schema, e.Revision) {
		case "create":
			s.Creates++
		case "reverse":
			s.Reversals++
		default:
			s.Updates++
		}
	}
	return s
}

func ParseEditProposal(raw []byte, maxBytes int) (EditProposal, bool) {
	if !bytes.Contains(raw, []byte(EditProposalVersion)) {
		return EditProposal{}, false
	}
	if maxBytes < 1 || EditProposalSchema().Validate(raw, maxBytes) != nil {
		return EditProposal{}, false
	}
	var p EditProposal
	if json.Unmarshal(raw, &p) != nil || p.Kind != EditProposalVersion || len(p.Edits) == 0 {
		return EditProposal{}, false
	}
	return p, true
}

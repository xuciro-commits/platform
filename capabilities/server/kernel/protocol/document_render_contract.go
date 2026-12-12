package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

const (
	DocumentRenderProtocol = "document.render/1"
	SchemaFileRender       = "files.file.render"
)

type DocumentRenderField struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type DocumentRenderSection struct {
	Title  string                `json:"title"`
	Fields []DocumentRenderField `json:"fields"`
}

type DocumentRenderColumn struct {
	Label   string `json:"label"`
	Numeric bool   `json:"numeric,omitempty"`
}

type DocumentRenderTable struct {
	Title     string                 `json:"title"`
	Columns   []DocumentRenderColumn `json:"columns"`
	Rows      [][]string             `json:"rows"`
	Totals    []string               `json:"totals,omitempty"`
	HasTotals bool                   `json:"hasTotals,omitempty"`
}

type DocumentRenderSnapshot struct {
	Target        string                  `json:"target"`
	RecordID      string                  `json:"recordId"`
	Revision      uint32                  `json:"revision"`
	FileName      string                  `json:"fileName"`
	Heading       string                  `json:"heading"`
	Subtitle      string                  `json:"subtitle,omitempty"`
	Status        string                  `json:"status,omitempty"`
	Sections      []DocumentRenderSection `json:"sections,omitempty"`
	Tables        []DocumentRenderTable   `json:"tables,omitempty"`
	Footer        string                  `json:"footer,omitempty"`
	RenderedBy    string                  `json:"renderedBy,omitempty"`
	RenderedAt    string                  `json:"renderedAt"`
	LabelRecordID string                  `json:"labelRecordId"`
	LabelRevision string                  `json:"labelRevision"`
	LabelBy       string                  `json:"labelBy"`
	LabelAt       string                  `json:"labelAt"`
	LabelTotals   string                  `json:"labelTotals"`
	LabelPage     string                  `json:"labelPage"`
}

func BuildRenderedDocumentPost(tenant, principal, channel, body, target string, att MessageAttachment) *pb.Submission {
	sum := sha256.Sum256([]byte(tenant + "\x00" + channel + "\x00" + att.ID + "\x00" + att.Hash))
	tok := strings.ToUpper(hex.EncodeToString(sum[:6]))
	return &pb.Submission{
		TenantId:       tenant,
		PrincipalId:    principal,
		Authority:      WorkApp,
		IdempotencyKey: "doc-render-post:" + tok,
		Target:         &pb.EntityRef{Type: WorkMessageType, Id: "MSG-PDF-" + tok},
		Schema:         &pb.SchemaRef{Name: SchemaMessagePost, Version: 1},
		Payload: platform.Raw(map[string]any{
			"channel":       channel,
			"body":          body,
			"refs":          []string{target},
			"attachments":   []MessageAttachment{att},
			"clientBatchId": "docpdf:" + tok,
		}),
	}
}

func DocumentRenderContract() ProtocolContract {
	return ProtocolContract{
		Name:        "document.render",
		Major:       1,
		Title:       "Managed document PDF rendering",
		Description: "Render a single authorized business record and its visible print detail sets into a deterministic A4 PDF archived in FileStore.",
		Actions: []ContractAction{
			{
				Name:        "render",
				Title:       "Render official PDF",
				Description: "Render one readable record's print layout into an archived PDF attachment under the caller's field permissions.",
				Payload: []platform.Field{
					{Name: "target", Type: "string", Required: true, Description: "<type>/<id> of the source record"},
					{Name: "title", Type: "string", Description: "Optional document title override"},
					{Name: "channel", Type: "string", Description: "Optional conversation channel ID to post the rendered PDF into"},
					{Name: "body", Type: "longtext", Description: "Optional message note when posting into a conversation channel"},
				},
			},
		},
		Tests: []ContractTest{
			{
				Name:   "render_probe",
				Title:  "Render record PDF",
				Action: "render",
				Payload: map[string]any{
					"target": "files.file/probe",
				},
				Expect: []string{"hash"},
			},
		},
	}
}

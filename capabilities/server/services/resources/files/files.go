package files

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"

	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
)

const (
	ID             = "files"
	FileType       = "files.file"
	SchemaAttach   = "files.file.attach"
	SchemaDetach   = "files.file.detach"
	SchemaAnnotate = "files.file.annotate"
	SchemaRender   = runtimeprotocol.SchemaFileRender
	SettingMax     = "max-size-mb"
)

type File = platform.File

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Files struct {
	mu        sync.Mutex
	host      runtimeprotocol.MediaFileHost
	authority platform.Authority
}

func (f *Files) AttachFiles(h runtimeprotocol.MediaFileHost) { f.host = h }

func (f *Files) AttachOwner(bindings runtimeprotocol.OwnerBindings) { f.AttachFiles(bindings.Files) }

func (f *Files) ProtocolContracts() []runtimeprotocol.ProtocolContract {
	return []runtimeprotocol.ProtocolContract{runtimeprotocol.DocumentRenderContract()}
}

func New(tenant string, authorities platform.Authorities) *Files {
	any := []string{platform.AnyMember}
	renderContract := runtimeprotocol.DocumentRenderContract()
	var renderPayload []platform.Field
	if len(renderContract.Actions) > 0 {
		renderPayload = renderContract.Actions[0].Payload
	}
	return &Files{authority: authorities(tenant, ID, platform.NewCatalog(
		platform.Action{Schema: SchemaAttach, Target: FileType, Capability: "files", Title: "Attach file", Roles: any,
			Description: "Attach an uploaded file to a record you may read; whoever may read the record may read the file.",
			Payload: []platform.Field{{Name: "hash", Type: "string", Required: true, Description: "The SHA-256 the upload answered with"},
				{Name: "name", Type: "string", Required: true, Description: "File name"},
				{Name: "contentType", Type: "string", Description: "Media type"},
				{Name: "size", Type: "integer", Required: true, Description: "Bytes"},
				{Name: "target", Type: "string", Required: true, Description: "<type>/<id> of the record"}}},
		platform.Action{Schema: SchemaDetach, Target: FileType, Capability: "files", Title: "Remove file", Roles: any,
			Description: "Remove a file you attached from its record; it stays in the record's history.", Payload: []platform.Field{}},
		platform.Action{Schema: SchemaAnnotate, Target: FileType, Capability: "files", Title: "Save image regions", Roles: any,
			Description: "Replace normalized regions on your readable original raster attachment at its current revision.", Payload: []platform.Field{{Name: "hash", Type: "string", Required: true, Description: "The confirmed original attachment hash"}, {Name: "regions", Type: "json", Required: true, Description: "Stable region IDs, labels and normalized rectangles"}}},
		platform.Action{Schema: SchemaRender, Target: FileType, New: true, Capability: "files", Title: "Render official PDF", Roles: any,
			Description: "Render one readable record's print layout into an archived PDF attachment under the caller's field permissions.",
			Payload:     renderPayload},
	), FileType)}
}

func entities() []platform.RecordType {
	return []platform.RecordType{{Type: FileType, Title: "File", Model: File{}, Display: "name", Synonyms: "attachment,document",
		Description: "A file attached to a record, readable exactly when the record is.",
		Scope:       platform.Scope{Through: func(record any) string { return record.(File).Target }}}}
}

func (*Files) ManifestID() string { return ID }

func (f *Files) Manifest() platform.Manifest {
	return platform.Manifest{
		ID:       f.ManifestID(),
		Title:    platform.BuiltinManifestTitle(ID),
		Version:  "1",
		Actions:  f.authority.Catalog(),
		Entities: entities(),
		Provides: []platform.Provision{
			{
				Protocol: runtimeprotocol.DocumentRenderContract().Protocol(),
				Actions:  map[string]string{"render": SchemaRender},
			},
		},
		Settings: []platform.Setting{{Name: SettingMax, Title: "Largest file, MB", Type: "integer", Default: "25",
			Description: "Uploads larger than this are refused."}},
	}
}

func (f *Files) Declarations() []*pb.AuthorityDeclaration { return f.authority.Declarations() }
func (f *Files) Authority() platform.Authority            { return f.authority }

func (f *Files) SnapshotFormat() string { return "platform.ledger.v1" }

func (f *Files) Snapshot() (json.RawMessage, error) { return f.authority.Snapshot() }
func (f *Files) Restore(raw json.RawMessage) error  { return f.authority.Restore(raw) }
func (f *Files) Submit(c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		id := strings.TrimSpace(s.GetTarget().GetId())
		existing, known := platform.Get[File](c, id)
		switch s.GetSchema().GetName() {
		case SchemaAttach:
			var p struct {
				Hash, Name, ContentType, Target string
				Size                            int
			}
			if id == "" || json.Unmarshal(s.GetPayload(), &p) != nil || !sha256Hex.MatchString(p.Hash) || strings.TrimSpace(p.Name) == "" || p.Size < 0 || !strings.Contains(p.Target, "/") {
				return nil, invalid
			}
			if known {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
			}
			if !c.Replaying {
				if !f.host.Readable(c.Member, p.Target, now) {
					return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
				}
				if p.Size > platform.MaxFileSize(c) || !f.host.Stored(c.Tenant, p.Hash) {
					return nil, invalid
				}
			}
			file := File{Record: platform.Record{ID: id}, Name: strings.TrimSpace(p.Name), ContentType: p.ContentType, Size: p.Size, Hash: p.Hash, Target: p.Target, By: c.ID}
			return func(r *pb.ChangeRecord) { c.Put(r, file) }, nil
		case SchemaRender:
			var p struct {
				Target  string `json:"target"`
				Title   string `json:"title"`
				Channel string `json:"channel"`
				Body    string `json:"body"`
			}
			if id == "" || json.Unmarshal(s.GetPayload(), &p) != nil {
				return nil, invalid
			}
			target := strings.TrimSpace(p.Target)
			if !strings.Contains(target, "/") {
				return nil, invalid
			}
			if known {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
			}
			if !c.Replaying {
				if f.host == nil || !f.host.DocumentRenderBound() {
					return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_NOT_FOUND, "Capability {protocol} has no bound implementation here", runtimeprotocol.DocumentRenderProtocol)
				}
			}
			var snap runtimeprotocol.DocumentRenderSnapshot
			if f.host != nil {
				var refusal *platform.Error
				snap, refusal = f.host.PrepareDocumentRender(c, target, strings.TrimSpace(p.Title), now)
				if refusal != nil {
					if c.Replaying {
						snap = runtimeprotocol.DocumentRenderSnapshot{Target: target, RecordID: id, FileName: id + ".pdf", Heading: id, RenderedAt: now.UTC().Format("2006-01-02 15:04 UTC")}
					} else {
						return nil, refusal
					}
				}
			} else {
				snap = runtimeprotocol.DocumentRenderSnapshot{Target: target, RecordID: id, FileName: id + ".pdf", Heading: id, RenderedAt: now.UTC().Format("2006-01-02 15:04 UTC")}
			}
			pdfBytes, renderErr := RenderDocumentPDF(snap)
			if renderErr != nil || len(pdfBytes) == 0 {
				return nil, invalid
			}
			if !c.Replaying && len(pdfBytes) > platform.MaxFileSize(c) {
				return nil, invalid
			}
			sum := sha256.Sum256(pdfBytes)
			hash := hex.EncodeToString(sum[:])
			if !c.Replaying && !c.Probing() && f.host != nil {
				if err := f.host.StoreMedia(hash, "application/pdf", pdfBytes); err != nil {
					return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Rendered PDF could not be stored")
				}
			}
			file := File{
				Record:      platform.Record{ID: id},
				Name:        snap.FileName,
				ContentType: "application/pdf",
				Size:        len(pdfBytes),
				Hash:        hash,
				Target:      target,
				By:          c.ID,
			}
			chID := strings.TrimSpace(p.Channel)
			if chID != "" && !c.Replaying && f.host != nil {
				att := runtimeprotocol.MessageAttachment{
					ID:   id,
					Hash: hash,
					Name: snap.FileName,
					Mime: "application/pdf",
					Size: len(pdfBytes),
				}
				if refusal := f.host.DeliverRenderedDocument(c, chID, strings.TrimSpace(p.Body), target, att, now); refusal != nil {
					return nil, refusal
				}
			}
			return func(r *pb.ChangeRecord) { c.Put(r, file) }, nil
		case SchemaDetach:
			if !known || existing.Archived {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
			}
			if existing.By != c.ID && !c.Automation && !c.Replaying {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
			}
			existing.Archived = true
			return func(r *pb.ChangeRecord) { c.Put(r, existing) }, nil
		case SchemaAnnotate:
			if !known || existing.Archived {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
			}
			if !c.Replaying && (!f.host.Readable(c.Member, existing.Target, now) || existing.By != c.ID) {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
			}
			p, err := imageRegionsPayload(s.GetPayload())
			if err != nil || p.Hash != existing.Hash || !rasterAttachment(existing.ContentType) || s.GetExpectedRevision() == 0 {
				return nil, invalid
			}
			if s.GetExpectedRevision() != existing.Revision {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
			}
			existing.Regions = p.Regions
			return func(r *pb.ChangeRecord) { c.Put(r, existing) }, nil
		}
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_UNKNOWN_SCHEMA}
	})
}

func (f *Files) Fork(authority platform.Authority) (platform.Service, error) {
	return &Files{host: f.host, authority: authority}, nil
}

package packages

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	packagedesc "platformserver/services/devops/descriptor"
)

const SchemaListingSubmit = protocol.PackageListingType + ".submit"
const listingVersionHeld = "A package version cannot be replaced; publish a new version"

type ListingApplication struct {
	platform.Record
	Title       string   `json:"title" field:"readonly,search"`
	Package     string   `json:"package" field:"readonly,search" title:"Package ID"`
	Version     string   `json:"version" field:"readonly"`
	Sha256      string   `json:"sha256" field:"readonly" title:"SHA-256"`
	Description string   `json:"description,omitempty" field:"readonly"`
	State       string   `json:"state" field:"readonly"`
	Applicant   string   `json:"applicant" field:"readonly"`
	Reviewer    string   `json:"reviewer,omitempty" field:"readonly"`
	Note        string   `json:"note,omitempty" field:"readonly" title:"Review note"`
	DirectKind  string   `json:"directKind,omitempty" field:"readonly,internal"`
	Requires    []string `json:"requires,omitempty" field:"readonly,internal"`
}

var staticListingRecordType = listingRecordType()

func (d *Owner) ListingType() platform.RecordType { return staticListingRecordType }

func listingRecordType() platform.RecordType {
	review := func(name, title, state, description string) platform.ActionType {
		return platform.ActionType{
			Name: name, Title: title, Description: description, Roles: []string{"admin"}, Capability: "packages",
			Parameters: []platform.Field{{Name: "note", Label: "Review note", Type: "string"}},
			Criteria:   platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"pending"}}},
			Rules:      []platform.ActionRule{{Function: reviewListing}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{state}}}},
		}
	}
	return platform.RecordType{
		Type: protocol.PackageListingType, Title: "Package listing application", Plural: "Package listing applications", Model: ListingApplication{}, Display: "title",
		Scope: platform.Scope{Default: platform.ScopeNone, Levels: map[string]string{"admin": platform.ScopeTenant}, Participants: func(record any) []string {
			return []string{record.(ListingApplication).Applicant}
		}},
		Lifecycle: &platform.Lifecycle{Field: "state", Initial: "pending", States: []platform.State{
			{Name: "pending", Title: "Pending", Tone: "warning"},
			{Name: "approved", Title: "Approved", Tone: "success"},
			{Name: "rejected", Title: "Rejected", Tone: "danger"},
		}, Actions: []platform.ActionType{
			review("approve", "Approve listing", "approved", "List this exact version in the directory."),
			review("reject", "Reject listing", "rejected", "Close this listing application and keep its version out of the directory."),
		}},
	}
}

type ListingUpload struct {
	Package       string `json:"package"`
	Version       string `json:"version"`
	Sha256        string `json:"sha256"`
	ContentBase64 []byte `json:"contentBase64"`
}

func (u ListingUpload) ListingID() string { return u.Package + "@" + u.Version }

func listingArtifactKey(tenant, applicant, digest string) string {
	return fmt.Sprintf("packages/%s/listings/%x/%s.json", tenant, sha256.Sum256([]byte(applicant)), strings.TrimPrefix(digest, "sha256:"))
}

func (l ListingApplication) ReadArtifact(ctx context.Context, tenant string, files platform.FileStore) ([]byte, error) {
	reader, _, err := files.Get(ctx, listingArtifactKey(tenant, l.Applicant, l.Sha256))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	raw, err := io.ReadAll(io.LimitReader(reader, MaxPackageImportBytes+1))
	if err != nil || len(raw) > MaxPackageImportBytes || l.Sha256 != fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) {
		return nil, fmt.Errorf("The submitted package no longer matches its SHA-256")
	}
	return raw, nil
}

func validateListingContent(id string, raw []byte, withDeps func(platform.ReleaseAsset) (platform.ReleaseAsset, error)) (platform.PackageDescriptor, *platform.Error) {
	descriptor, err := DecodeContent(raw)
	if err == nil {
		err = packagedesc.Validate(descriptor, withDeps)
	}
	if err != nil {
		return platform.PackageDescriptor{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "{reason}", err.Error())
	}
	if id != descriptor.ID+"@"+descriptor.Version {
		return platform.PackageDescriptor{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "The package ID and version must match the submitted file")
	}
	return descriptor, nil
}

func (u ListingUpload) Stage(ctx context.Context, c platform.Member, files platform.FileStore, key string, prior ListingApplication, withDeps func(platform.ReleaseAsset) (platform.ReleaseAsset, error)) (*pb.Submission, *platform.Error) {
	if u.Package == "" || u.Version == "" || key == "" {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Provide the package ID, version and Idempotency-Key")
	}
	if len(u.ContentBase64) == 0 || len(u.ContentBase64) > MaxPackageImportBytes {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A platform package must be non-empty and at most 16 MiB")
	}
	digest, err := normalizeSha256(u.Sha256)
	if err != nil || digest != fmt.Sprintf("sha256:%x", sha256.Sum256(u.ContentBase64)) {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "The package SHA-256 checksum does not match the expected digest")
	}
	if prior.ID != "" {
		if prior.Sha256 != digest || prior.Applicant != c.ID {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, listingVersionHeld)
		}
	} else {
		if _, refusal := validateListingContent(u.ListingID(), u.ContentBase64, withDeps); refusal != nil {
			return nil, refusal
		}
		if err := files.Put(ctx, listingArtifactKey(c.Tenant, c.ID, digest), u.ContentBase64, "application/json"); err != nil {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The submitted package could not be stored")
		}
	}
	return &pb.Submission{TenantId: c.Tenant, PrincipalId: c.ID, Authority: "platform", IdempotencyKey: key,
		Target: &pb.EntityRef{Type: protocol.PackageListingType, Id: u.ListingID()},
		Schema: &pb.SchemaRef{Name: SchemaListingSubmit, Version: 1}, Payload: platform.Raw(map[string]string{"sha256": digest})}, nil
}

func RequireDirectory(c platform.Caller) *platform.Error {
	if c.Setting(protocol.SettingPackageDirectory) != "true" {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_NOT_FOUND, "This workspace does not host a package directory")
	}
	return nil
}

func (d *Owner) decideListingSubmission(c platform.Caller, s *pb.Submission) (func(*pb.ChangeRecord), *platform.Error) {
	if refusal := RequireDirectory(c); refusal != nil {
		return nil, refusal
	}
	id := s.GetTarget().GetId()
	if _, exists := platform.Get[ListingApplication](c, id); exists {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, listingVersionHeld)
	}
	var input struct{ Sha256 string }
	if err := json.Unmarshal(s.GetPayload(), &input); err != nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	digest, err := normalizeSha256(input.Sha256)
	if err != nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Upload the package with its SHA-256 before submitting it")
	}
	raw, err := d.host.GetPackageArtifact(listingArtifactKey(c.Tenant, c.ID, digest))
	if err != nil || digest != fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Upload the package with its SHA-256 before submitting it")
	}
	descriptor, refusal := validateListingContent(id, raw, d.resolver.WithDependencies)
	if refusal != nil {
		return nil, refusal
	}
	kind := packagedesc.KindInputOf(descriptor)
	listing := ListingApplication{Record: platform.Record{ID: id}, Title: cmp.Or(strings.TrimSpace(descriptor.Title), descriptor.ID),
		Package: descriptor.ID, Version: descriptor.Version, Sha256: digest, Description: descriptor.Description, Applicant: c.ID,
		State: "pending", DirectKind: kind.DirectKind, Requires: kind.Requires}
	return func(r *pb.ChangeRecord) {
		if refusal := c.Put(r, listing); refusal != nil {
			c.FailDecision(refusal)
		}
	}, nil
}

func reviewListing(c platform.Caller, record any, payload json.RawMessage, _ time.Time) *platform.Error {
	if refusal := RequireDirectory(c); refusal != nil {
		return refusal
	}
	listing := record.(*ListingApplication)
	if c.IsAI() || c.Automation || !c.Holds(c.App, "admin") || c.ID == listing.Applicant {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Listing decisions require a different human workspace administrator")
	}
	var input struct{ Note string }
	if err := json.Unmarshal(payload, &input); err != nil {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	listing.Reviewer, listing.Note = c.ID, strings.TrimSpace(input.Note)
	return nil
}

type ApprovedDirectory struct {
	Title    string
	Listings []ListingApplication
}

func ReadApprovedDirectory(c platform.Caller) (ApprovedDirectory, *platform.Error) {
	if refusal := RequireDirectory(c); refusal != nil {
		return ApprovedDirectory{}, refusal
	}
	listings, _, refusal := platform.Find[ListingApplication](c, platform.Query{Domain: json.RawMessage(`[["state","=","approved"]]`)})
	if refusal != nil {
		return ApprovedDirectory{}, refusal
	}
	return ApprovedDirectory{Title: cmp.Or(c.Setting("name"), c.Tenant), Listings: listings}, nil
}

func (d ApprovedDirectory) Catalog(ctx context.Context, tenant string, files platform.FileStore) CatalogDocument {
	inputs := make([]packagedesc.KindInput, 0, len(d.Listings))
	for _, listing := range d.Listings {
		input := packagedesc.KindInput{ID: listing.Package, DirectKind: listing.DirectKind, Requires: listing.Requires}
		if input.DirectKind == "" {
			// A legacy entry keeps its original unclassified listing while its file is unavailable.
			if raw, err := listing.ReadArtifact(ctx, tenant, files); err == nil {
				if descriptor, err := DecodeContent(raw); err == nil {
					input = packagedesc.KindInputOf(descriptor)
				}
			}
		}
		inputs = append(inputs, input)
	}
	kinds := packagedesc.KindIndex(inputs)
	entries := make([]protocol.PackageCatalogEntry, 0, len(d.Listings))
	for i, listing := range d.Listings {
		entries = append(entries, protocol.PackageCatalogEntry{ID: listing.Package, Version: listing.Version, Title: listing.Title,
			Kind: inputs[i].Resolve(kinds), Description: listing.Description, Sha256: listing.Sha256, URL: "./artifacts/" + url.PathEscape(listing.ID)})
	}
	return CatalogDocument{Version: 1, Title: d.Title, Packages: entries}
}

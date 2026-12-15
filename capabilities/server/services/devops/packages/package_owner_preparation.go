package packages

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"platformserver/kernel/protocol"

	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
	dataowner "platformserver/services/data"
	packagedesc "platformserver/services/devops/descriptor"
	build "platformserver/services/resources/authoring"
	"platformserver/services/resources/publication"
)

type PackagePreparation struct {
	Contracts         []protocol.PackageContractStatus `json:"contracts,omitempty"`
	Package           string                           `json:"package"`
	Version           string                           `json:"version"`
	Applications      []PackageApplication             `json:"applications"`
	Connections       []PackageConnection              `json:"connections"`
	AI                []PackageAIRequirement           `json:"ai"`
	Roles             []PackageRoleRequirement         `json:"roles"`
	Setup             *platform.PackageSetup           `json:"setup,omitempty"`
	Installed         bool                             `json:"installed"`
	InstalledVersion  string                           `json:"installedVersion,omitempty"`
	InstallationState string                           `json:"installationState,omitempty"`
}

type PackageApplication struct {
	Ref       platform.AssetRef `json:"ref"`
	Title     string            `json:"title"`
	DraftID   string            `json:"draftId,omitempty"`
	State     string            `json:"state,omitempty"`
	Published bool              `json:"published"`
	Pages     []string          `json:"pages"`
}

type PackageConnection struct {
	Ref        platform.AssetRef `json:"ref"`
	Title      string            `json:"title"`
	DraftID    string            `json:"draftId,omitempty"`
	Kind       string            `json:"kind"`
	Credential bool              `json:"credential"`
	Configured bool              `json:"configured"`
	Ready      bool              `json:"ready"`
}

type PackageAIRequirement struct {
	Problem string            `json:"problem,omitempty"`
	Ref     platform.AssetRef `json:"ref"`
	DraftID string            `json:"draftId,omitempty"`
	Model   string            `json:"model,omitempty"`
	Ready   bool              `json:"ready"`
}

type PackageRoleRequirement struct {
	App       string `json:"app"`
	Role      string `json:"role"`
	Held      bool   `json:"held"`
	Available bool   `json:"available"`
}

type DraftState struct {
	platform.Record
	Name, Title, State, Address, Secret, Published, Model string
	ModelOptions                                          platform.ModelOptions `json:"modelOptions,omitempty"`
	MaxTokens                                             int                   `json:"maxTokens,omitempty"`
	Pages                                                 []string
}

func Preparation(id, version string, blueprint platform.PackageBlueprint, installed *protocol.InstalledPackage, candidate protocol.ReleaseCandidate, m platform.Member, source PreparationSource) (PackagePreparation, error) {
	out := PackagePreparation{Package: id, Version: version, Applications: []PackageApplication{}, Connections: []PackageConnection{}, AI: []PackageAIRequirement{}, Roles: []PackageRoleRequirement{}, Setup: blueprint.Setup}
	if installed != nil {
		out.InstalledVersion, out.InstallationState = installed.Version, installed.State
		out.Installed = installed.Version == version && installed.State == "active"
	}
	role := func(app, name string) {
		if name == "" || slices.ContainsFunc(out.Roles, func(r PackageRoleRequirement) bool { return r.App == app && r.Role == name }) {
			return
		}
		owner := source.App(app)
		out.Roles = append(out.Roles, PackageRoleRequirement{App: app, Role: name, Held: m.Holds(app, name), Available: owner != nil && slices.Contains(owner.Manifest().AllRoles(), name)})
	}
	for _, root := range blueprint.Roots {
		if root.Kind != platform.AssetApp {
			continue
		}
		artifact, err := source.Resolver.ArtifactOfApplication(root, candidate.Assets)
		if err != nil {
			return PackagePreparation{}, err
		}
		state, err := source.Find(protocol.AppType, root.Name)
		if err != nil {
			return PackagePreparation{}, err
		}
		var pages []string
		for _, asset := range candidate.Assets {
			if asset.Ref == root {
				var app platform.Application
				if err := json.Unmarshal(asset.Body, &app); err != nil {
					return PackagePreparation{}, err
				}
				pages = app.Pages
			}
		}
		out.Applications = append(out.Applications, PackageApplication{Ref: root, Title: artifact.Title, DraftID: state.ID, State: state.State, Published: state.Published != "", Pages: pages})
		for _, r := range artifact.Roles {
			role(r.Resource.Ref.App, r.Role)
		}
	}
	for _, asset := range candidate.Assets {
		if asset.Ref.App != build.ID {
			continue
		}
		switch asset.Ref.Kind {
		case platform.AssetConnection:
			def, err := dataowner.DescribeConnection(asset.Body)
			if err != nil {
				return PackagePreparation{}, err
			}
			state, err := source.Find(dataowner.ConnectionType, asset.Ref.Name)
			if err != nil {
				return PackagePreparation{}, err
			}
			out.Connections = append(out.Connections, PackageConnection{Ref: asset.Ref, Title: def.Title, DraftID: state.ID, Kind: def.Kind, Credential: def.Credential, Configured: state.Address != "" && (!def.Credential || state.Secret != ""), Ready: state.State == "ready" && (!def.Credential || state.Secret != "")})
		case platform.AssetAgent, platform.AssetFunction, platform.AssetEvaluation:
			typ := protocol.FunctionType
			if asset.Ref.Kind == platform.AssetAgent {
				typ = "build.agent"
			} else if asset.Ref.Kind == platform.AssetEvaluation {
				typ = build.TestPlanType
			}
			state, err := source.Find(typ, asset.Ref.Name)
			if err != nil {
				return PackagePreparation{}, err
			}
			var def struct {
				Model        string                `json:"model"`
				ModelOptions platform.ModelOptions `json:"modelOptions,omitempty"`
				MaxTokens    int                   `json:"maxTokens,omitempty"`
			}
			if err := json.Unmarshal(asset.Body, &def); err != nil {
				return PackagePreparation{}, err
			}
			model, options, tokens := def.Model, def.ModelOptions, def.MaxTokens
			if state.ID != "" {
				model, options, tokens = state.Model, state.ModelOptions, state.MaxTokens
			}
			purpose := "generation"
			if asset.Ref.Kind == platform.AssetAgent {
				purpose = "agent"
			}
			if asset.Ref.Kind == platform.AssetFunction {
				options = options.Override(platform.ModelOptions{MaxTokens: tokens})
			}
			resolved, problem := source.Model(purpose, model, options)
			ready := problem == ""
			if ready {
				model = resolved
			}

			out.AI = append(out.AI, PackageAIRequirement{Ref: asset.Ref, DraftID: state.ID, Model: model, Ready: ready, Problem: problem})
		}
	}
	if out.Setup != nil {
		for _, r := range out.Setup.Roles {
			role(r.App, r.Role)
		}
	}
	slices.SortFunc(out.Roles, func(a, b PackageRoleRequirement) int { return strings.Compare(a.App+"/"+a.Role, b.App+"/"+b.Role) })
	return out, nil
}

type PreparationSource struct {
	Find     func(string, string) (DraftState, error)
	App      func(string) platform.Service
	Model    func(string, string, platform.ModelOptions) (string, string)
	Resolver publication.Resolver
}

func Inspect(ctx context.Context, resolver publication.Resolver, tenant string, request protocol.PackageInspectRequest, send func(*http.Request, bool) (*http.Response, error), files platform.FileStore, check func(context.Context, platform.PackageDescriptor) (protocol.Precheck, error)) (protocol.PackagePreview, error) {
	var preview protocol.PackagePreview
	content, origin := []byte(request.Content), "local-file"
	if len(request.ContentBase64) > 0 {
		if len(content) > 0 {
			return preview, fmt.Errorf("Choose one package source: a URL or a local package file")
		}
		content = request.ContentBase64
	}
	if (request.URL == "") == (len(content) == 0) {
		return preview, fmt.Errorf("Choose one package source: a URL or a local package file")
	}
	if request.URL != "" {
		address, allowPrivate, err := ValidatePackageURL(request.URL)
		if err != nil {
			return preview, err
		}
		var downloadErr error
		for attempt := 0; attempt < 2; attempt++ {
			attemptCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
			response, doErr := Download(attemptCtx, address, allowPrivate, send)
			if errors.Is(doErr, ErrUnreachable) {
				cancel()
				downloadErr = fmt.Errorf("The package could not be downloaded; check its address and try again")
				if ctx.Err() != nil {
					break
				}
				continue
			}
			if doErr != nil {
				cancel()
				return preview, doErr
			}
			if response.StatusCode != http.StatusOK {
				response.Body.Close()
				cancel()
				return preview, fmt.Errorf("The package source answered HTTP %d", response.StatusCode)
			}
			body, readErr := io.ReadAll(io.LimitReader(response.Body, MaxPackageImportBytes+1))
			response.Body.Close()
			cancel()
			if readErr == nil {
				content = body
				downloadErr = nil
				break
			}
			downloadErr = fmt.Errorf("The package download could not be read")
			if ctx.Err() != nil {
				break
			}
		}
		if downloadErr != nil {
			return preview, downloadErr
		}
		address.RawQuery, address.ForceQuery = "", false
		origin = address.String()
	}
	if len(content) == 0 || len(content) > MaxPackageImportBytes {
		return preview, fmt.Errorf("A platform package must be non-empty and at most 16 MiB")
	}
	rawSum := sha256.Sum256(content)
	artifactSha256 := "sha256:" + hex.EncodeToString(rawSum[:])
	if want := strings.ToLower(strings.TrimSpace(request.ExpectedSha256)); want != "" {
		if !strings.HasPrefix(want, "sha256:") {
			want = "sha256:" + want
		}
		if artifactSha256 != want {
			return preview, fmt.Errorf("The package SHA-256 checksum does not match the expected digest")
		}
	}
	descriptor, err := DecodeContent(content)
	if err != nil {
		return preview, err
	}
	if err := packagedesc.Validate(descriptor, resolver.WithDependencies); err != nil {
		return preview, err
	}
	if origin == "local-file" && files != nil {
		if cached, ok := loadCachedLibrary(ctx, tenant, OfficialLibraryID, files); ok {
			for _, entry := range cached.Entries {
				if entry.ID == descriptor.ID && entry.Version == descriptor.Version && strings.EqualFold(entry.Sha256, artifactSha256) && entry.URL != "" {
					origin = entry.URL
					break
				}
			}
		}
	}
	raw, err := json.Marshal(protocol.Offer{Descriptor: descriptor, Origin: origin})
	if err != nil {
		return protocol.PackagePreview{}, err
	}
	sum := sha256.Sum256(raw)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	if err = files.Put(ctx, OfferKey(tenant, digest), raw, "application/json"); err != nil {
		return protocol.PackagePreview{}, err
	}
	// Re-inspecting the exact same reviewed bytes can restore a missing or damaged offer before reading the catalogue.
	precheck, err := check(ctx, descriptor)
	if err != nil {
		return preview, err
	}
	return protocol.PackagePreview{Descriptor: descriptor, Digest: digest, ArtifactSha256: artifactSha256, Origin: origin, Precheck: precheck}, nil

}

type PreparationOwner interface {
	Precheck(platform.PackageDescriptor) (protocol.Precheck, error)
	PackageContractStatus(id, version string) ([]protocol.PackageContractStatus, error)
	PreparationBlueprint(id, version string) (platform.PackageBlueprint, *protocol.InstalledPackage, error)
	PreparationCandidate(b platform.PackageBlueprint, complete func([]platform.ReleaseAsset) ([]platform.ReleaseAsset, error), code []platform.ReleaseAsset) (protocol.ReleaseCandidate, error)
	PackagePrerequisites(id, version string) ([]platform.ReleaseAsset, error)
	PackageLibraries() []protocol.PackageLibrary
	InstalledPackages() map[string]*protocol.InstalledPackage
	SealedReboundDescriptor(id, version string) (platform.PackageDescriptor, bool)
	PackageSeed(id string) ([]json.RawMessage, bool)
	CanLoadDemo(id string) bool
}

type PreparationHooks struct {
	Authorize      func() *platform.Error
	Resolver       publication.Resolver
	Source         func() (PreparationOwner, bool)
	Drafts         func() (build.ConstructionDrafts, bool)
	Records        func(typ string, q platform.Query) (int, []any, *platform.Error)
	App            func(string) platform.Service
	Resolve        func(purpose, model string, options platform.ModelOptions) (string, *platform.Error)
	Callable       func(model string) *platform.Error
	BoundContracts func() map[string]bool
}

func (h PreparationHooks) modelProblem(purpose, model string, options platform.ModelOptions) (string, string) {
	resolved, refusal := h.Resolve(purpose, model, options)
	if refusal != nil {
		problem := refusal.Message
		if problem == "" {
			problem = "The selected model is disabled or missing"
		}
		return model, problem
	}
	if refusal = h.Callable(resolved); refusal != nil {
		return resolved, "Ask an AI administrator to grant access to this model"
	}
	return resolved, ""
}

func PreparationReader(m platform.Member) platform.Member {
	if !m.Holds("platform", "admin") || build.HoldsIndependentRole(m, build.Builder) {
		return m
	}
	reader := m
	reader.Roles = map[string]string{}
	for app, role := range m.Roles {
		reader.Roles[app] = role
	}
	reader.Roles[build.ID] = build.Builder
	reader.Grants = append(slices.Clone(m.Grants), platform.Grant{App: build.ID, Role: build.Builder})
	return reader
}

func Prepare(id, version string, m platform.Member, hooks PreparationHooks) (PackagePreparation, *platform.Error) {
	fail := func(err error) (PackagePreparation, *platform.Error) {
		return PackagePreparation{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "{why}", err.Error())
	}
	if refusal := hooks.Authorize(); refusal != nil {
		return PackagePreparation{}, refusal
	}
	source, ok := hooks.Source()
	if !ok {
		return fail(fmt.Errorf("package owner is unavailable"))
	}
	blueprint, installed, err := source.PreparationBlueprint(id, version)
	if err != nil {
		return fail(err)
	}
	owner, ok := hooks.Drafts()
	if !ok {
		return fail(fmt.Errorf("Build is unavailable"))
	}
	code, err := source.PackagePrerequisites(id, version)
	if err != nil {
		return fail(err)
	}
	candidate, err := source.PreparationCandidate(blueprint, owner.CompleteBlueprintAssets, code)
	if err != nil {
		return fail(err)
	}
	find := func(typ, name string) (DraftState, error) {
		total, found, refusal := hooks.Records(typ, platform.Query{Domain: platform.Raw([]any{[]any{"name", "=", name}}), Limit: 2})
		if refusal != nil {
			if refusal.Code == pb.ErrorCode_ERROR_CODE_POLICY_DENIED && m.Holds("platform", "admin") && !build.HoldsIndependentRole(m, build.Builder) {
				return DraftState{}, nil
			}
			return DraftState{}, refusal
		}
		if total > 1 {
			return DraftState{}, fmt.Errorf("draft %s/%s is ambiguous", typ, name)
		}
		var state DraftState
		if len(found) > 0 {
			if err := json.Unmarshal(platform.Raw(found[0]), &state); err != nil {
				return state, err
			}
		}
		return state, nil
	}
	answer, err := Preparation(id, version, blueprint, installed, candidate, m, PreparationSource{Find: find, App: hooks.App, Model: hooks.modelProblem, Resolver: hooks.Resolver})
	if err != nil {
		return fail(err)
	}
	answer.Contracts, err = source.PackageContractStatus(id, version)
	if err != nil {
		return fail(err)
	}
	if len(answer.Contracts) > 0 {
		bound := hooks.BoundContracts()
		for i := range answer.Contracts {
			answer.Contracts[i].Bound = bound[answer.Contracts[i].Contract]
		}
	}
	return answer, nil
}

func (p *PackagePreparation) TranslateProblems(say func(string) string) {
	for i := range p.AI {
		p.AI[i].Problem = say(p.AI[i].Problem)
	}
}

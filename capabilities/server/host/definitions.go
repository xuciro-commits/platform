package host

import (
	"platformserver/kernel/transport"
	"platformserver/platform"
	pageowner "platformserver/services/apps/pages"
	releaseowner "platformserver/services/devops/releases"
	build "platformserver/services/resources/authoring"
	"platformserver/services/security"
	"slices"
	"strings"
)

func (t *Tenant) registerDefinitions() error {
	entities := make([]platform.RecordTypeInfo, 0, len(t.Projection.SortedTypes()))
	for _, et := range t.Projection.SortedTypes() {
		entities = append(entities, et.Info())
	}
	err := build.CodeDefinitions{Apps: t.apps, Entities: entities, CheckPage: pageowner.CheckSafety,
		Narrowable:    func(info platform.RecordTypeInfo) []string { return t.narrowable(t.Projection.Type(info.Type)) },
		CheckSections: t.checkSections,
		BindInterface: func(q platform.NamedQuery) (platform.NamedQuery, error) { return t.bindInterfaceQuery(q) },
		InstallLink:   t.Projection.InstallLinkConstraint,
		NativeFlow:    t.nativeFlowAsset,
		Resolver:      PublicationResolver(),
		CheckObject:   t.checkObjectProperties,
		Describe:      t.describer().DescribeDefinition,
		Store:         func(def platform.Definition) { t.setDefinitions(append(t.definitions, def)) },
		Current:       func() []platform.Definition { return t.definitions },
		UniqueRefs:    releaseowner.UniqueRefs,
	}.Register()
	if err != nil {
		return err
	}
	slices.SortFunc(t.definitions, func(a, b platform.Definition) int { return strings.Compare(a.Ref.String(), b.Ref.String()) })
	return nil
}

func (t *Tenant) Definitions(m platform.Member) []platform.Definition {
	if definitions, err := t.DefinitionsFor(m); err == nil {
		return definitions
	}
	return []platform.Definition{}
}
func (t *Tenant) surfaceRights(m platform.Member, definition bool) string {
	_, std := t.services.Authorization.(security.Standard)
	memberPol := t.IdentityOwner != nil && t.IdentityOwner.HasMemberPolicies()
	return transport.SurfaceRights(m, !std || memberPol || build.ProjectDelegated(m) || (definition && build.DefinitionNeedsIdentity(m, false, t.definitions)))
}

func (t *Tenant) DefinitionsFor(m platform.Member) ([]platform.Definition, error) {
	m = t.authorizationMember(m)
	gen, key := t.viewEpoch(), t.surfaceRights(m, true)
	if out, ok := t.viewCache().Definitions(gen, key); ok {
		return out, nil
	}
	registered, err := t.ownedAssetDefinitions(t.definitions)
	if err != nil {
		return nil, err
	}
	out := t.definitionsFrom(m, registered)
	t.viewCache().StoreDefinitions(gen, key, out)
	return out, nil
}

func (r runtime) VisibleApplications(c platform.Caller) []platform.AssetRef {
	refs := []platform.AssetRef{}
	for _, definition := range r.t.Definitions(c.Member) {
		if definition.Application != nil {
			refs = append(refs, definition.Ref)
		}
	}
	return refs
}
func (d *stagedDecision) VisibleApplications(c platform.Caller) []platform.AssetRef {
	return (runtime{t: d.tenant}).VisibleApplications(c)
}

func (t *Tenant) definitionsFingerprint() uint64 {
	return t.DefinitionEpoch.Load() + t.bindings.Epoch()
}

func (t *Tenant) viewEpoch() uint64 {
	var access uint64
	if t.IdentityOwner != nil {
		access = t.IdentityOwner.AccessFingerprint()
	}
	base := transport.MixViewEpoch(t.definitionsFingerprint(), t.Projection.LiveVersion(build.ResourceType), t.words.Fingerprint(), access)
	return transport.MixViewEpoch(base, t.Projection.LiveVersion("work.inbox.policy"), t.Projection.LiveVersion("work.app.policy"), 0)
}

func (t *Tenant) setDefinitions(definitions []platform.Definition) {
	t.definitions = definitions
	t.DefinitionEpoch.Add(1)
	if !t.installingSet {
		t.i18n.InstallApplications(definitions)
	}
}

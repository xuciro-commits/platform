package authoring

import (
	"encoding/json"
	"errors"
	"fmt"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/services/resources/publication"
	"slices"
	"strconv"
	"strings"
	"time"

	"platformserver/platform"
	dataowner "platformserver/services/data"
)

type definitionKind interface {
	assetKind() platform.AssetKind
	schema() string
	entity(*Build) platform.RecordType
	resolve(*Build, string, string) (platform.ReleaseAsset, error)
	assets(*Build) ([]platform.ReleaseAsset, error)
	draftAssets(*Build, string) ([]platform.ReleaseAsset, []platform.ReleaseAsset, platform.AssetRef, platform.AssetRef, bool, error)
	prepare(*Build, []platform.ReleaseAsset) ([]platform.ReleasePublication, error)
	draft(platform.ReleaseAsset) (string, any, error)
	installAsset(*Build, platform.ReleaseAsset) error
	validateImage(*Build, []byte) error
	applyImage(*Build, []byte) error
	restore(*Build) error
}

type resourceKind[T interface{ Definition() D }, D interface{ Check() error }] struct {
	typ             string
	prefix          string
	noun            string
	title           string
	plural          string
	capability      string
	description     string
	transition      string
	immutable       string
	limitMessage    string
	joint           bool
	records         func(*Build) map[string]T
	validate        func(*Build, T) (T, error)
	assetName       func(T) string
	identity        func(a, b T) bool
	stable          func(old, next T) bool
	guarantees      func(old, next T) bool
	adopt           func(record *T, frozen T)
	fromDeclaration func(D) T
	contract        func(D) int
	admit           func(D) bool
	install         func(protocol.BuildHost, platform.Caller, D, int) error
	validateInstall func(protocol.BuildHost, D) error
	checkInstall    func(*Build, D) error
	beforeInstall   func(*Build)
}

var definitionKinds = []definitionKind{&propertyKind, &valueKind, &linkKind, &interfaceKind, &objectTypeGroupKind, &contractKind, &implementationKind}

func definitionKindOf(kind platform.AssetKind) definitionKind {
	for _, k := range definitionKinds {
		if k.assetKind() == kind {
			return k
		}
	}
	return nil
}

func definitionKindOfSchema(schema string) definitionKind {
	for _, k := range definitionKinds {
		if k.schema() == schema {
			return k
		}
	}
	return nil
}

func (b *Build) kindAssets(k definitionKind) func() ([]platform.ReleaseAsset, error) {
	return func() ([]platform.ReleaseAsset, error) { return k.assets(b) }
}

func (b *Build) InstallDefinitionAsset(asset platform.ReleaseAsset) error {
	if asset.Ref.Kind == platform.AssetFunction {
		return b.functions.InstallAsset(asset)
	}
	k := definitionKindOf(asset.Ref.Kind)
	if k == nil {
		return fmt.Errorf("asset %s has no definition kind", asset.Ref)
	}
	return k.installAsset(b, asset)
}

func (k *resourceKind[T, D]) descriptor() resourceDescriptor {
	descriptor, _ := resourceDescriptorOfType(k.typ)
	return descriptor
}

func (k *resourceKind[T, D]) assetKind() platform.AssetKind { return k.descriptor().kind }

func (k *resourceKind[T, D]) schema() string { return k.descriptor().publication() }

func (k *resourceKind[T, D]) label() string { return strings.ToLower(k.title) }

func (k *resourceKind[T, D]) entity(b *Build) platform.RecordType {
	return platform.RecordType{Type: k.typ, Title: k.title, Plural: k.plural, Model: *new(T), Display: "title",
		Description: k.description,
		Scope:       platform.Scope{Default: platform.ScopeNone, Levels: map[string]string{Builder: platform.ScopeTenant}},
		Standard:    platform.Standard{Create: true, Edit: true, Archive: true, Roles: []string{Builder}, Capability: k.capability},
		Lifecycle: &platform.Lifecycle{Field: "state", Initial: "draft", States: []platform.State{{Name: "draft", Title: "Draft", Tone: "warning"}, {Name: "published", Title: "Published", Tone: "success"}},
			Actions: []platform.ActionType{{
				Name:        "publish",
				Title:       "Publish",
				Description: k.transition,
				Roles:       []string{Builder},
				Capability:  k.capability,
				Parameters:  []platform.Field{},
				Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"draft", "published"}}},
				Rules: []platform.ActionRule{{Function: func(c platform.Caller, record any, _ json.RawMessage, _ time.Time) *platform.Error {
					return k.publish(b, c, record)
				}}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"published"}}}},
			}}}}
}

func (k *resourceKind[T, D]) publish(b *Build, c platform.Caller, record any) *platform.Error {
	raw, err := json.Marshal(record)
	if err != nil {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	var f T
	if json.Unmarshal(raw, &f) != nil {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	bound, err := k.check(b, f)
	if err != nil {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, Message: err.Error()}
	}
	f = bound
	message := k.limitMessage
	if message == "" {
		message = "A " + k.label() + " may retain at most 64 published versions"
	}
	refusal := publication.PublishRetained(c, &f, func(record *T) publication.Family { return k.family(*record) }, k.setFamily, message, func(record *T) string { return published(*record) }, func(c platform.Caller, record T) error {
		return k.installRecord(b, c, record)
	})
	if refusal != nil {
		return refusal
	}
	raw, err = json.Marshal(f)
	if err != nil || json.Unmarshal(raw, record) != nil {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	return nil
}

func (k *resourceKind[T, D]) check(b *Build, f T) (T, error) {
	f, err := k.validate(b, f)
	if err != nil {
		return f, err
	}
	family := k.family(f)
	list, err := k.inventory(b)
	if err != nil {
		return f, err
	}
	for _, other := range list {
		known := k.family(other)
		installed, retained := publication.Read[T](known.Published)
		if known.ID != family.ID && (known.Name == family.Name || retained && k.family(installed).Name == family.Name) {
			return f, fmt.Errorf("%s %s is already declared", k.title, family.Name)
		}
	}
	if old, ok := publication.Read[T](family.Published); ok && !k.compatible(old, f) {
		return f, errors.New(k.immutable)
	}
	return f, nil
}

func (k *resourceKind[T, D]) compatible(old, next T) bool {
	return k.identity(old, next) && (k.stable == nil || k.stable(old, next)) && (k.guarantees == nil || k.guarantees(old, next))
}

func (k *resourceKind[T, D]) family(record T) publication.Family {
	family := definitionFamilyOf(record)
	name := family.Name
	if k.assetName != nil {
		name = k.assetName(record)
	}
	return publication.Family{ID: family.ID, Name: name, State: family.State, Version: family.Version, Published: family.Published, Versions: slices.Clone(family.Versions), Archived: family.Archived}
}

func (k *resourceKind[T, D]) setFamily(record *T, next publication.Family) {
	family := definitionFamilyOf(*record)
	family.ID, family.Name, family.State = next.ID, next.Name, next.State
	family.Version, family.Published, family.Versions, family.Archived = next.Version, next.Published, slices.Clone(next.Versions), next.Archived
	setDefinitionFamily(record, family)
}

func (k *resourceKind[T, D]) image(raw []byte) (T, error) {
	return publication.Decode[T](raw, k.label(), k.family, func(record T) error { return record.Definition().Check() }, k.compatible)
}

func (k *resourceKind[T, D]) inventory(b *Build) ([]T, error) {
	return readDefinitionInventory[T](b.host.Automation(platform.Caller{}, ID))
}

func (k *resourceKind[T, D]) installRecord(b *Build, c platform.Caller, f T) error {
	family := k.family(f)
	if k.beforeInstall != nil {
		k.beforeInstall(b)
	}
	if k.checkInstall != nil {
		if err := k.checkInstall(b, f.Definition()); err != nil {
			return err
		}
	}
	if err := k.install(b.host, c, f.Definition(), family.Version); err != nil {
		return err
	}
	k.records(b)[family.Name] = f
	b.invalidateManifest()
	return nil
}

func (k *resourceKind[T, D]) contractOf(d D) int {
	if k.contract == nil {
		return 1
	}
	return k.contract(d)
}

func (k *resourceKind[T, D]) definition(b *Build, name string, version int) (D, int, bool) {
	if k.joint {
		if asset, selected := b.jointDeclarations[platform.AssetRef{App: ID, Kind: k.assetKind(), Name: name}]; selected {
			ordinal := b.definitionAssetVersion(asset, k.assetKind(), k.prefix)
			if ordinal == version && version > 0 {
				var d D
				valid := json.Unmarshal(asset.Body, &d) == nil && asset.ContractVersion == k.contractOf(d) && k.family(k.fromDeclaration(d)).Name == name && d.Check() == nil
				return d, ordinal, valid
			}
		}
	}
	return publication.Retained(k.records(b), func() ([]T, error) { return k.inventory(b) }, k.image, name, version, k.family, func(record T) D { return record.Definition() })
}

func (k *resourceKind[T, D]) releaseAsset(b *Build, f T) (platform.ReleaseAsset, error) {
	family := k.family(f)
	return b.resolver.ReleaseAsset(platform.AssetRef{App: ID, Kind: k.assetKind(), Name: family.Name}, b.Manifest().Version+"."+k.prefix+"-"+strconv.Itoa(family.Version), f.Definition())
}

func (k *resourceKind[T, D]) resolve(b *Build, name, sourceVersion string) (platform.ReleaseAsset, error) {
	return publication.RetainedAsset(b.resolver, ID, b.Manifest().Version, k.prefix, k.label(), k.assetKind(), name, sourceVersion, func(name string, version int) (D, int, bool) {
		return k.definition(b, name, version)
	})
}

func (k *resourceKind[T, D]) assets(b *Build) ([]platform.ReleaseAsset, error) {
	return publication.InstalledAssets(k.records(b), k.family, func(f T) (platform.ReleaseAsset, error) { return k.releaseAsset(b, f) })
}

func (k *resourceKind[T, D]) fromAsset(b *Build, asset platform.ReleaseAsset) (T, error) {
	var zero T
	version := b.definitionAssetVersion(asset, k.assetKind(), k.prefix)
	var d D
	if version == 0 || json.Unmarshal(asset.Body, &d) != nil || asset.ContractVersion != k.contractOf(d) || d.Check() != nil || k.family(k.fromDeclaration(d)).Name != asset.Ref.Name || k.admit != nil && !k.admit(d) {
		return zero, fmt.Errorf("invalid builder %s asset %s", k.label(), asset.Ref)
	}
	f := k.fromDeclaration(d)
	family := definitionFamilyOf(f)
	family.Version, family.State = version, "published"
	setDefinitionFamily(&f, family)
	return f, nil
}

func (k *resourceKind[T, D]) installAsset(b *Build, asset platform.ReleaseAsset) error {
	f, err := k.fromAsset(b, asset)
	if err != nil {
		return err
	}
	if _, exists := k.records(b)[k.family(f).Name]; exists {
		return fmt.Errorf("%s asset %s is already installed", k.noun, asset.Ref)
	}
	return k.installRecord(b, platform.Caller{Replaying: true}, f)
}

func (k *resourceKind[T, D]) draftAssets(b *Build, id string) (before, after []platform.ReleaseAsset, prior, next platform.AssetRef, hadPrior bool, err error) {
	return publication.DraftAssets(ID, id, k.label(), k.assetKind(), b.ReleaseAssets, func() ([]T, error) { return k.inventory(b) },
		func(record T) (T, error) { return k.check(b, record) }, k.family,
		func(record T) (platform.ReleaseAsset, error) {
			family := definitionFamilyOf(record)
			family.Version++
			setDefinitionFamily(&record, family)
			return k.releaseAsset(b, record)
		})
}

func (k *resourceKind[T, D]) prepare(b *Build, assets []platform.ReleaseAsset) ([]platform.ReleasePublication, error) {
	return publication.Prepare(ID, b.Manifest().Version, assets, k.assetKind(), k.prefix, k.schema(), func() ([]T, error) { return k.inventory(b) }, k.family, k.setFamily, func(name, version string) (platform.ReleaseAsset, error) { return k.resolve(b, name, version) }, func(record T, asset platform.ReleaseAsset, version int) (T, error) {
		family := definitionFamilyOf(record)
		prior, retained := publication.Read[T](family.Published)
		var d D
		if version != family.Version+1 || json.Unmarshal(asset.Body, &d) != nil || d.Check() != nil {
			return record, fmt.Errorf("invalid next %s version", k.label())
		}
		frozen := k.fromDeclaration(d)
		if !k.identity(record, frozen) || retained && k.guarantees != nil && !k.guarantees(prior, frozen) {
			return record, fmt.Errorf("invalid next %s version", k.label())
		}
		kept := definitionFamilyOf(frozen)
		kept.Record, kept.State, kept.Version = family.Record, "published", version
		setDefinitionFamily(&frozen, kept)
		if k.adopt != nil {
			k.adopt(&record, frozen)
		}
		family.State, family.Version, family.Published = "published", version, published(frozen)
		family.Versions = append(slices.Clone(family.Versions), family.Published)
		setDefinitionFamily(&record, family)
		return record, nil
	})
}

func (k *resourceKind[T, D]) draft(asset platform.ReleaseAsset) (string, any, error) {
	var d D
	if err := dataowner.DecodeDescriptor(asset.Body, &d); err != nil {
		return "", nil, err
	}
	return k.typ, k.fromDeclaration(d), nil
}

func (k *resourceKind[T, D]) validateImage(b *Build, raw []byte) error {
	selected, err := k.image(raw)
	if err != nil {
		return err
	}
	return k.validateInstall(b.host, selected.Definition())
}

func (k *resourceKind[T, D]) applyImage(b *Build, raw []byte) error {
	return publication.ApplyHistory(raw, k.image, k.family, func(c platform.Caller, f T) error { return k.installRecord(b, c, f) })
}

func (k *resourceKind[T, D]) restore(b *Build) error {
	return restoreDefinitionPublications(b, func() ([]T, error) { return k.inventory(b) }, k.schema())
}

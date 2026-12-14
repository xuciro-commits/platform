package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"

	"platformserver/kernel/protocol"
	"platformserver/platform"
	packagedesc "platformserver/services/devops/descriptor"
	"platformserver/services/ontology"
)

type externalObjectMeta struct {
	pkgID    string
	pkgKind  string
	exported bool
}

var canonicalIdentityOwners = map[string]string{
	"company":           "corporate.entity",
	"legal_entity":      "corporate.entity",
	"corporate_entity":  "corporate.entity",
	"business_license":  "corporate.credential",
	"tax_registration":  "corporate.credential",
	"organization":      "enterprise.element or party.organization",
	"department":        "enterprise.element (via extends)",
	"branch":            "enterprise.element (via extends)",
	"employee":          "enterprise.element (via extends)",
	"person":            "enterprise.element (via extends)",
	"staff":             "enterprise.element (via extends)",
	"holiday_list":      "enterprise.element / organization calendar",
	"customer":          "party.organization / party.contact (via extends or ref)",
	"supplier":          "party.organization (via extends or ref)",
	"vendor":            "party.organization (via extends or ref)",
	"partner":           "party.organization (via extends or ref)",
	"contact":           "party.contact (via extends or ref)",
	"party":             "party.organization / party.contact",
	"country":           "geo.country",
	"region":            "geo.region",
	"province":          "geo.region",
	"city":              "geo.city",
	"currency":          "master-data currency",
	"currency_exchange": "master-data currency exchange",
	"uom":               "uom.uom",
	"item":              "item.item",
	"product":           "item.item",
}

func canonicalIdentityOwner(name string) (string, bool) {
	suggestion, ok := canonicalIdentityOwners[name]
	return suggestion, ok
}

func siblingPackageDescriptor(dir string) (platform.PackageDescriptor, string, []resource, error) {
	manifestValue, err := readYAML(filepath.Join(dir, manifestFile))
	if err != nil {
		return platform.PackageDescriptor{}, "", nil, err
	}
	manifest := asObject(manifestValue)
	if manifest == nil || text(manifest, "id") == "" {
		return platform.PackageDescriptor{}, "", nil, fmt.Errorf("%s: id is required", manifestFile)
	}
	id := text(manifest, "id")
	ns := text(manifest, "namespace")
	var requires []string
	if rawReq, ok := manifest.get("requires"); ok {
		if err := json.Unmarshal([]byte(stringify(rawReq)), &requires); err != nil {
			return platform.PackageDescriptor{}, "", nil, fmt.Errorf("%s: requires: %w", manifestFile, err)
		}
	}
	var roots []platform.AssetRef
	if rawRoots, ok := manifest.get("roots"); ok {
		if err := json.Unmarshal([]byte(stringify(rawRoots)), &roots); err != nil {
			return platform.PackageDescriptor{}, "", nil, fmt.Errorf("%s: roots: %w", manifestFile, err)
		}
	}
	resources, err := readResources(dir)
	if err != nil {
		return platform.PackageDescriptor{}, "", nil, err
	}
	assets := make([]platform.ReleaseAsset, 0, len(resources))
	for _, r := range resources {
		assets = append(assets, platform.ReleaseAsset{
			Ref:  r.ref,
			Body: json.RawMessage(stringify(r.body)),
		})
	}
	return platform.PackageDescriptor{
		ID:       id,
		Requires: requires,
		Blueprint: &platform.PackageBlueprint{
			Roots:  roots,
			Assets: assets,
		},
	}, ns, resources, nil
}

func siblingGovernanceContext(dir string, self platform.PackageDescriptor) ([]platform.PackageDescriptor, map[string]string, map[string]externalObjectMeta, error) {
	descriptors := []platform.PackageDescriptor{self}
	seen := map[string]bool{self.ID: true}
	siblingObjects := map[string]struct {
		pkgID    string
		exported bool
	}{}

	queue := slices.Clone(self.Requires)
	baseDir := filepath.Dir(dir)
	for len(queue) > 0 {
		need := queue[0]
		queue = queue[1:]
		id := requiredID(need)
		if seen[id] {
			continue
		}
		siblingDir := filepath.Join(baseDir, id)
		if !exists(filepath.Join(siblingDir, manifestFile)) {
			continue
		}
		desc, ns, resources, err := siblingPackageDescriptor(siblingDir)
		if err != nil {
			return nil, nil, nil, err
		}
		seen[id] = true
		descriptors = append(descriptors, desc)
		queue = append(queue, desc.Requires...)
		for _, r := range resources {
			if r.ref.Kind != platform.AssetObject {
				continue
			}
			body := asObject(r.body)
			exported, _ := body.values["export"].(bool)
			entry := struct {
				pkgID    string
				exported bool
			}{pkgID: desc.ID, exported: exported}
			siblingObjects[r.ref.Name] = entry
			if text(body, "namespace") == "" && ns != "" && text(body, "name") != "" {
				siblingObjects[ns+"."+text(body, "name")] = entry
			}
		}
	}

	kinds := packagedesc.PackageKinds(descriptors)
	extMeta := make(map[string]externalObjectMeta, len(siblingObjects))
	for objName, info := range siblingObjects {
		extMeta[objName] = externalObjectMeta{
			pkgID:    info.pkgID,
			pkgKind:  kinds[info.pkgID],
			exported: info.exported,
		}
	}
	return descriptors, kinds, extMeta, nil
}

func previousObjectHasTarget(prev *ontology.Object, target string) bool {
	if prev == nil {
		return false
	}
	if prev.Extends == target {
		return true
	}
	for _, f := range prev.Fields {
		if f.Ref == target {
			return true
		}
	}
	for _, a := range prev.Actions {
		for _, in := range a.Inputs {
			if in.Ref == target {
				return true
			}
		}
	}
	return false
}

func checkPackageGovernance(dir string, b built, previous *platform.PackageDescriptor) error {
	descriptors, kinds, extMeta, err := siblingGovernanceContext(dir, b.descriptor)
	if err != nil {
		return err
	}
	if err := packagedesc.CheckKinds(descriptors, kinds); err != nil {
		return err
	}
	if b.descriptor.Blueprint == nil {
		return nil
	}
	selfKind := kinds[b.id]
	for _, asset := range b.descriptor.Blueprint.Assets {
		if asset.Ref.Kind != platform.AssetObject {
			continue
		}
		var declared ontology.Object
		if err := json.Unmarshal(asset.Body, &declared); err != nil {
			return err
		}
		prev := previousObject(previous, asset.Ref)
		if selfKind != packagedesc.KindMasterData && declared.Extends == "" && prev == nil {
			if suggestion, dup := canonicalIdentityOwner(declared.Name); dup {
				return fmt.Errorf("%s: standalone object %q duplicates canonical identity or master-data (%s); use extends or reference the canonical object instead", declared.Type(), declared.Name, suggestion)
			}
		}

		var targets []string
		if declared.Extends != "" && declared.Extends != protocol.EnterpriseBase {
			targets = append(targets, declared.Extends)
		}
		for _, f := range declared.Fields {
			if f.Ref != "" && f.Ref != protocol.EnterpriseBase {
				targets = append(targets, f.Ref)
			}
		}
		for _, a := range declared.Actions {
			for _, in := range a.Inputs {
				if in.Ref != "" && in.Ref != protocol.EnterpriseBase {
					targets = append(targets, in.Ref)
				}
			}
		}
		for _, target := range targets {
			info, isExt := extMeta[target]
			if !isExt {
				continue
			}
			if selfKind == packagedesc.KindApplication && (info.pkgKind == packagedesc.KindApplication || info.pkgKind == packagedesc.KindExtension) {
				return fmt.Errorf("%s: application package %s cannot reference %s in %s (%s); collaborate via master data or a capability contract", declared.Type(), b.id, target, info.pkgID, info.pkgKind)
			}
			if !info.exported && (prev == nil || !previousObjectHasTarget(prev, target)) {
				return fmt.Errorf("%s: cannot reference unexported object %s in package %s; mark %s with export: true if it is a public anchor", declared.Type(), target, info.pkgID, target)
			}
		}
	}
	return nil
}

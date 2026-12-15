package descriptor

import (
	"encoding/json"
	"fmt"
	"slices"

	"platformserver/kernel/protocol"
	"platformserver/platform"
)

type governanceObject struct {
	Name    string `json:"name"`
	Export  bool   `json:"export"`
	Extends string `json:"extends"`
	Ledger  bool   `json:"ledger"`
	Sets    []struct {
		Direction string `json:"direction"`
		Object    string `json:"object"`
	} `json:"sets"`
	Constraints []struct {
		Kind   string   `json:"kind"`
		Fields []string `json:"fields"`
	} `json:"constraints"`
	Fields []struct {
		Name string `json:"name"`
		Type string `json:"type"`
		Ref  string `json:"ref"`
	} `json:"fields"`
	Actions []struct {
		Name   string `json:"name"`
		Inputs []struct {
			Name string `json:"name"`
			Ref  string `json:"ref"`
		} `json:"inputs"`
	} `json:"actions"`
}

type objectMeta struct {
	pkgID    string
	pkgKind  string
	bareName string
	exported bool
	extends  string
	isDetail bool
}

// CheckGovernance enforces multi-package engineering boundaries on a closed or partial set of package descriptors:
//  1. Layer dependency direction and zero direct same-layer application-to-application coupling (requires & asset closure).
//  2. Explicit object export visibility (export: true required for cross-package references; capability objects,
//     non-master-data extends facets, and inverse-set child detail tables remain package-private).
//  3. Single identity sovereignty (upper-layer packages cannot shadow required master-data object nouns or build
//     unmanaged 1:1 unique-reference shadow profile tables over enterprise.element or master-data anchors without extends).
func CheckGovernance(packages []platform.PackageDescriptor, kinds map[string]string, baselines map[string]*platform.PackageDescriptor) error {
	if err := CheckKinds(packages, kinds); err != nil {
		return err
	}
	if err := CheckAuthorityDomainGovernance(packages, kinds); err != nil {
		return err
	}

	byID := make(map[string]platform.PackageDescriptor, len(packages))
	objects := map[string]objectMeta{}
	parsedObjects := map[string]map[string]governanceObject{}

	for _, p := range packages {
		byID[p.ID] = p
		if p.Blueprint == nil {
			continue
		}
		pkgKind := kinds[p.ID]
		detailTargets := map[string]bool{}
		appPages := map[string]bool{}
		hasDeclaredPages := false
		pkgParsed := map[string]governanceObject{}
		for _, asset := range p.Blueprint.Assets {
			if asset.Ref.Kind == platform.AssetApp {
				var app struct {
					Pages []string `json:"pages"`
				}
				if json.Unmarshal(asset.Body, &app) == nil && len(app.Pages) > 0 {
					hasDeclaredPages = true
					for _, pg := range app.Pages {
						appPages[pg] = true
					}
				}
				continue
			}
			if asset.Ref.Kind != platform.AssetObject {
				continue
			}
			var obj governanceObject
			if err := json.Unmarshal(asset.Body, &obj); err != nil {
				return fmt.Errorf("package %s object %s: %w", p.ID, asset.Ref.Name, err)
			}
			pkgParsed[asset.Ref.Name] = obj
			for _, set := range obj.Sets {
				if set.Direction == "inverse" && set.Object != "" && set.Object != asset.Ref.Name {
					detailTargets[set.Object] = true
				}
			}
		}
		parsedObjects[p.ID] = pkgParsed
		for fullName, obj := range pkgParsed {
			hasIdx := false
			for _, f := range obj.Fields {
				if f.Name == "idx" && f.Type == "integer" {
					hasIdx = true
					break
				}
			}
			isDetail := detailTargets[fullName] && (hasIdx || !hasDeclaredPages || !appPages[fullName])
			objects[fullName] = objectMeta{
				pkgID:    p.ID,
				pkgKind:  pkgKind,
				bareName: obj.Name,
				exported: obj.Export,
				extends:  obj.Extends,
				isDetail: isDetail,
			}
		}
	}

	for _, p := range packages {
		if p.Blueprint == nil {
			continue
		}
		selfKind := kinds[p.ID]
		var prev *platform.PackageDescriptor
		if baselines != nil {
			prev = baselines[p.ID]
		}
		directReq := map[string]bool{p.ID: true}
		for _, need := range p.Requires {
			id, _ := PackageDependency(need)
			directReq[id] = true
		}
		requiredMasterNouns := transitiveMasterDataNouns(p.ID, byID, kinds, parsedObjects)

		for _, asset := range p.Blueprint.Assets {
			if asset.Ref.Kind == platform.AssetObject {
				obj := parsedObjects[p.ID][asset.Ref.Name]
				meta := objects[asset.Ref.Name]
				if err := checkObjectExportRules(p.ID, selfKind, asset.Ref.Name, obj, meta); err != nil {
					return err
				}
				if err := checkIdentitySovereignty(p.ID, selfKind, asset.Ref, obj, meta, objects, requiredMasterNouns, prev); err != nil {
					return err
				}
			}

			for _, target := range assetObjectDependencies(asset, parsedObjects[p.ID]) {
				if target == protocol.EnterpriseBase {
					continue
				}
				owner, known := objects[target]
				if !known || owner.pkgID == p.ID {
					continue
				}
				grandfathered := baselineAssetReferencedObject(prev, asset.Ref, target)
				if !directReq[owner.pkgID] && !grandfathered {
					return fmt.Errorf("package %s (%s) references %s owned by %s without declaring %s in requires", p.ID, asset.Ref, target, owner.pkgID, owner.pkgID)
				}
				if selfKind == KindApplication && (owner.pkgKind == KindApplication || owner.pkgKind == KindExtension) {
					return fmt.Errorf("package %s (%s) is an application and cannot reference %s in %s (%s); collaborate through master data or a capability contract", p.ID, asset.Ref, target, owner.pkgID, owner.pkgKind)
				}
				if owner.pkgKind == KindCapability && !grandfathered {
					return fmt.Errorf("package %s (%s) cannot reference internal object %s in capability package %s; consume its contract actions or readSchemas instead", p.ID, asset.Ref, target, owner.pkgID)
				}
				if !owner.exported && !grandfathered {
					return fmt.Errorf("package %s (%s) cannot reference unexported object %s in package %s; mark %s with export: true if it is a public anchor", p.ID, asset.Ref, target, owner.pkgID, target)
				}
			}
		}
		if err := CheckMigrationsAgainstBaseline(prev, p); err != nil {
			return err
		}
	}
	return nil
}

func checkObjectExportRules(pkgID, selfKind, fullName string, obj governanceObject, meta objectMeta) error {
	if !obj.Export {
		return nil
	}
	if selfKind == KindCapability {
		return fmt.Errorf("%s: capability package %s cannot export object %s; share across packages through contract actions and readSchemas", fullName, pkgID, fullName)
	}
	if selfKind != KindMasterData && obj.Extends != "" {
		return fmt.Errorf("%s: side-attachment object extending %s is private to package %s and cannot declare export: true", fullName, obj.Extends, pkgID)
	}
	if meta.isDetail {
		return fmt.Errorf("%s: child detail object in package %s cannot declare export: true; export only aggregate anchor objects", fullName, pkgID)
	}
	return nil
}

func checkIdentitySovereignty(
	pkgID, selfKind string,
	ref platform.AssetRef,
	obj governanceObject,
	meta objectMeta,
	objects map[string]objectMeta,
	requiredMasterNouns map[string]string,
	prev *platform.PackageDescriptor,
) error {
	if selfKind == KindMasterData || obj.Extends != "" {
		return nil
	}
	prevObj, existed := baselineObject(prev, ref)
	if !existed {
		if canonical, collision := requiredMasterNouns[obj.Name]; collision {
			return fmt.Errorf("%s: standalone object %q in %s package %s shadows required master-data object %s; reference %s or attach domain fields via extends: %s", ref.Name, obj.Name, selfKind, pkgID, canonical, canonical, canonical)
		}
	}
	if obj.Ledger || meta.isDetail {
		return nil
	}
	fieldRefs := make(map[string]string, len(obj.Fields))
	for _, f := range obj.Fields {
		if f.Type == "reference" && f.Ref != "" {
			fieldRefs[f.Name] = f.Ref
		}
	}
	for _, c := range obj.Constraints {
		if c.Kind != "unique" || len(c.Fields) != 1 {
			continue
		}
		field := c.Fields[0]
		target := fieldRefs[field]
		if target == "" {
			continue
		}
		isCanonicalIdentity := target == protocol.EnterpriseBase
		if !isCanonicalIdentity {
			if owner, ok := objects[target]; ok && owner.pkgID != pkgID && owner.pkgKind == KindMasterData {
				isCanonicalIdentity = true
			}
		}
		if !isCanonicalIdentity {
			continue
		}
		if existed && baselineHasSingleUniqueField(prevObj, field) {
			continue
		}
		return fmt.Errorf("%s: standalone object %s defines a 1:1 unique reference (%s -> %s) without extends; declare extends: %s with a required base field instead of a parallel identity table", ref.Name, ref.Name, field, target, target)
	}
	return nil
}

func transitiveMasterDataNouns(rootID string, byID map[string]platform.PackageDescriptor, kinds map[string]string, parsed map[string]map[string]governanceObject) map[string]string {
	nouns := map[string]string{}
	seen := map[string]bool{rootID: true}
	queue := slices.Clone(byID[rootID].Requires)
	for len(queue) > 0 {
		need := queue[0]
		queue = queue[1:]
		id, _ := PackageDependency(need)
		if seen[id] {
			continue
		}
		seen[id] = true
		dep, ok := byID[id]
		if !ok {
			continue
		}
		queue = append(queue, dep.Requires...)
		if kinds[id] != KindMasterData {
			continue
		}
		for fullName, obj := range parsed[id] {
			if obj.Name != "" {
				if _, exists := nouns[obj.Name]; !exists {
					nouns[obj.Name] = fullName
				}
			}
		}
	}
	return nouns
}

func assetObjectDependencies(asset platform.ReleaseAsset, pkgObjects map[string]governanceObject) []string {
	var out []string
	add := func(name string) {
		if name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, req := range asset.Requires {
		if req.Kind == platform.AssetObject {
			add(req.Name)
		}
	}
	if asset.Ref.Kind == platform.AssetObject {
		if obj, ok := pkgObjects[asset.Ref.Name]; ok {
			add(obj.Extends)
			for _, f := range obj.Fields {
				add(f.Ref)
			}
			for _, a := range obj.Actions {
				for _, in := range a.Inputs {
					add(in.Ref)
				}
			}
		}
	}
	return out
}

func baselineObject(prev *platform.PackageDescriptor, ref platform.AssetRef) (governanceObject, bool) {
	if prev == nil || prev.Blueprint == nil {
		return governanceObject{}, false
	}
	for _, asset := range prev.Blueprint.Assets {
		if asset.Ref == ref {
			var obj governanceObject
			if json.Unmarshal(asset.Body, &obj) == nil {
				return obj, true
			}
			return governanceObject{}, false
		}
	}
	return governanceObject{}, false
}

func baselineHasSingleUniqueField(prev governanceObject, field string) bool {
	for _, c := range prev.Constraints {
		if c.Kind == "unique" && len(c.Fields) == 1 && c.Fields[0] == field {
			return true
		}
	}
	return false
}

func baselineAssetReferencedObject(prev *platform.PackageDescriptor, ref platform.AssetRef, target string) bool {
	if prev == nil || prev.Blueprint == nil {
		return false
	}
	for _, asset := range prev.Blueprint.Assets {
		if asset.Ref != ref {
			continue
		}
		for _, req := range asset.Requires {
			if req.Kind == platform.AssetObject && req.Name == target {
				return true
			}
		}
		if asset.Ref.Kind == platform.AssetObject {
			var obj governanceObject
			if json.Unmarshal(asset.Body, &obj) == nil {
				if obj.Extends == target {
					return true
				}
				for _, f := range obj.Fields {
					if f.Ref == target {
						return true
					}
				}
				for _, a := range obj.Actions {
					for _, in := range a.Inputs {
						if in.Ref == target {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

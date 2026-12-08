package packages

import (
	"bytes"
	"fmt"
	"maps"
	"platformserver/kernel/protocol"
	packagedesc "platformserver/services/devops/descriptor"

	"slices"
	"strings"

	"platformserver/platform"
	build "platformserver/services/resources/authoring"
)

func (d *Owner) installedDescriptors(index *protocol.PackageIndex) (map[string]platform.PackageDescriptor, error) {
	out := map[string]platform.PackageDescriptor{}
	for id, held := range d.packagesOf() {
		if held.State == "retired" {
			continue
		}
		var descriptor platform.PackageDescriptor
		var err error
		if held.Artifact != "" {
			descriptor, err = d.sealedPackageDescriptor(id, held.Version, held.Artifact)
		} else {
			var found bool
			descriptor, found = packagedesc.Find(index, id, held.Version)
			if !found {
				err = fmt.Errorf("installed product %s has no retained declaration", id)
			}
		}
		if err != nil {
			return nil, err
		}
		out[id] = descriptor
	}
	return out, nil
}

func ResolveDependencies(root platform.PackageDescriptor, index *protocol.PackageIndex, installed map[string]platform.PackageDescriptor) ([]platform.PackageDescriptor, error) {
	var failure error
	var solve func(map[string]platform.PackageDescriptor) ([]platform.PackageDescriptor, bool)
	solve = func(chosen map[string]platform.PackageDescriptor) ([]platform.PackageDescriptor, bool) {
		requirements := map[string][]string{}
		for _, descriptor := range chosen {
			for _, requirement := range descriptor.Requires {
				id, constraint := packagedesc.PackageDependency(requirement)
				requirements[id] = append(requirements[id], constraint)
			}
		}
		matches := func(version string, constraints []string) bool {
			for _, constraint := range constraints {
				if !packagedesc.PackageVersionMatches(version, constraint) {
					return false
				}
			}
			return true
		}
		for id, constraints := range requirements {
			if descriptor, found := chosen[id]; found && !matches(descriptor.Version, constraints) {
				failure = fmt.Errorf("product %s@%s does not satisfy %s", id, descriptor.Version, strings.Join(constraints, ", "))
				return nil, false
			}
		}
		for _, id := range slices.Sorted(maps.Keys(requirements)) {
			if _, found := chosen[id]; found {
				continue
			}
			options := []platform.PackageDescriptor{}
			for _, descriptor := range index.Packages {
				if descriptor.ID == id && matches(descriptor.Version, requirements[id]) {
					options = append(options, descriptor)
				}
			}
			slices.SortFunc(options, func(a, b platform.PackageDescriptor) int {
				return -packagedesc.ComparePackageVersions(a.Version, b.Version)
			})
			if held, found := installed[id]; found && matches(held.Version, requirements[id]) {
				options = append([]platform.PackageDescriptor{held}, slices.DeleteFunc(options, func(p platform.PackageDescriptor) bool { return p.Version == held.Version })...)
			}
			for _, descriptor := range options {
				next := maps.Clone(chosen)
				next[id] = descriptor
				if result, ok := solve(next); ok {
					return result, true
				}
			}
			if len(options) == 0 {
				failure = fmt.Errorf("no available version of product %s satisfies %s", id, strings.Join(requirements[id], ", "))
			}
			return nil, false
		}
		for id, held := range installed {
			if _, replaced := chosen[id]; replaced {
				continue
			}
			for _, requirement := range held.Requires {
				need, constraint := packagedesc.PackageDependency(requirement)
				version := installed[need].Version
				if replacement, exists := chosen[need]; exists {
					version = replacement.Version
				}
				if version == "" || !packagedesc.PackageVersionMatches(version, constraint) {
					failure = fmt.Errorf("installed product %s requires %s; update it before switching %s to %s", id, requirement, need, version)
					return nil, false
				}
			}
		}
		var ordered []platform.PackageDescriptor
		state := map[string]int{}
		var visit func(string) bool
		visit = func(id string) bool {
			if state[id] == 1 {
				failure = fmt.Errorf("product dependency cycle contains %s", id)
				return false
			}
			if state[id] == 2 {
				return true
			}
			state[id] = 1
			for _, requirement := range chosen[id].Requires {
				need, _ := packagedesc.PackageDependency(requirement)
				if !visit(need) {
					return false
				}
			}
			state[id] = 2
			ordered = append(ordered, chosen[id])
			return true
		}
		ok := visit(root.ID)
		return ordered, ok
	}
	if result, ok := solve(map[string]platform.PackageDescriptor{root.ID: root}); ok {
		return result, nil
	}
	return nil, failure
}

func (d *Owner) installedDescriptorOf(id string, heldMap map[string]*protocol.InstalledPackage, index *protocol.PackageIndex) (platform.PackageDescriptor, bool, error) {
	held := heldMap[id]
	if held == nil || held.State == "retired" {
		return platform.PackageDescriptor{}, false, nil
	}
	if held.Artifact != "" {
		desc, err := d.sealedPackageDescriptor(id, held.Version, held.Artifact)
		return desc, err == nil, err
	}
	desc, found := packagedesc.Find(index, id, held.Version)
	if !found {
		return platform.PackageDescriptor{}, false, fmt.Errorf("installed product %s has no retained declaration", id)
	}
	return desc, true, nil
}

func (d *Owner) prerequisiteAssets(root platform.PackageDescriptor, index *protocol.PackageIndex, proposed []platform.PackageDescriptor) ([]platform.ReleaseAsset, error) {
	available, err := d.host.CodeReleaseAssets()
	if err != nil {
		return nil, err
	}
	if len(root.Requires) > 0 {
		heldMap := d.packagesOf()
		proposedByID := map[string]platform.PackageDescriptor{}
		for _, descriptor := range proposed {
			proposedByID[descriptor.ID] = descriptor
		}
		var owner build.ConstructionDrafts
		for _, app := range d.host.Apps() {
			if app.Manifest().ID == build.ID {
				owner, _ = app.(build.ConstructionDrafts)
				break
			}
		}
		seen := map[string]bool{root.ID: true}
		pending := slices.Clone(root.Requires)
		for len(pending) > 0 {
			requirement := pending[0]
			pending = pending[1:]
			id, _ := packagedesc.PackageDependency(requirement)
			if seen[id] {
				continue
			}
			seen[id] = true
			descriptor, exists := proposedByID[id]
			if !exists {
				var dErr error
				descriptor, exists, dErr = d.installedDescriptorOf(id, heldMap, index)
				if dErr != nil {
					return nil, dErr
				}
			}
			if !exists {
				continue
			}
			if descriptor.Blueprint != nil {
				if owner == nil {
					return nil, fmt.Errorf("application blueprints need the Build owner")
				}
				completed, cErr := completeBlueprintCached(d.cache, d.resolver, owner.CompleteBlueprintAssets, descriptor.Blueprint.Assets)
				if cErr != nil {
					return nil, cErr
				}
				available = append(available, completed...)
			}
			pending = append(pending, descriptor.Requires...)
		}
	}
	unique := map[platform.AssetRef]platform.ReleaseAsset{}
	for _, asset := range available {
		if prior, exists := unique[asset.Ref]; exists && (prior.SourceVersion != asset.SourceVersion || !bytes.Equal(prior.Body, asset.Body)) {
			return nil, fmt.Errorf("required products provide different definitions of %s", asset.Ref)
		}
		unique[asset.Ref] = asset
	}
	return slices.SortedFunc(maps.Values(unique), func(a, b platform.ReleaseAsset) int { return strings.Compare(a.Ref.String(), b.Ref.String()) }), nil
}

func (d *Owner) PackagePrerequisites(id, version string) ([]platform.ReleaseAsset, error) {
	index, err := d.packageIndexFor(id, version, nil)
	if err != nil {
		return nil, err
	}
	descriptor, found := packagedesc.Find(index, id, version)
	if !found {
		descriptor, found, err = d.installedDescriptorOf(id, d.packagesOf(), index)
		if err != nil {
			return nil, err
		}
		if !found || descriptor.Version != version {
			return nil, fmt.Errorf("product %s@%s is unavailable", id, version)
		}
	}
	return d.prerequisiteAssets(descriptor, index, nil)
}

func (d *Owner) installationPlan(root platform.PackageDescriptor, index *protocol.PackageIndex) protocol.PackageInstallPlan {
	plan := protocol.PackageInstallPlan{Steps: []protocol.PackageInstallStep{}}
	installed, err := d.installedDescriptors(index)
	if err != nil {
		plan.Problems = []string{err.Error()}
		return plan
	}
	ordered, err := ResolveDependencies(root, index, installed)
	if err != nil {
		plan.Problems = []string{err.Error()}
		return plan
	}
	for _, descriptor := range ordered {
		held, exists := installed[descriptor.ID]
		step := protocol.PackageInstallStep{ID: descriptor.ID, Version: descriptor.Version, Title: descriptor.Title}
		if exists && held.Version == descriptor.Version {
			step.Action, step.Status = SchemaPackageInstall, "installed"
			plan.Steps = append(plan.Steps, step)
			continue
		}
		action := SchemaPackageInstall
		if exists {
			if packagedesc.ComparePackageVersions(descriptor.Version, held.Version) < 0 {
				action = SchemaPackageDowngrade
			} else {
				action = SchemaPackageUpgrade
			}
			step.InstalledVersion = held.Version
		}
		step.Action, step.Status = action, "pending"
		check := d.precheck(descriptor, index, ordered)
		if len(check.Problems) > 0 {
			step.Status, step.Problem = "failed", strings.Join(check.Problems, "; ")
			plan.Problems = append(plan.Problems, check.Problems...)
		}
		plan.Steps = append(plan.Steps, step)
	}
	return plan
}

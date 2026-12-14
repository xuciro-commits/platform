package main

import (
	"path/filepath"
	"slices"

	"platformserver/platform"
	packagedesc "platformserver/services/devops/descriptor"
)

func checkPackageGovernance(dir string, b built, previous *platform.PackageDescriptor) error {
	descriptors := []platform.PackageDescriptor{b.descriptor}
	baselines := map[string]*platform.PackageDescriptor{b.id: previous}
	seen := map[string]bool{b.id: true}
	queue := slices.Clone(b.descriptor.Requires)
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
		sibPrev, _, err := snapshot(siblingDir)
		if err != nil {
			return err
		}
		sibBuilt, err := build(siblingDir, sibPrev)
		if err != nil {
			return err
		}
		seen[id] = true
		descriptors = append(descriptors, sibBuilt.descriptor)
		baselines[sibBuilt.id] = sibPrev
		queue = append(queue, sibBuilt.descriptor.Requires...)
	}

	kinds := packagedesc.PackageKinds(descriptors)
	return packagedesc.CheckGovernance(descriptors, kinds, baselines)
}

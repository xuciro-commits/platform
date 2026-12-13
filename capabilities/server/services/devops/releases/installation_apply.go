package releases

import (
	"platformserver/platform"
	build "platformserver/services/resources/authoring"
	"platformserver/services/resources/publication"
)

func ApplyInstallations(registry *publication.AssetRegistry, installations []platform.ReleaseInstallation) error {
	for _, installation := range installations {
		app := build.ID
		if installation.Ref != nil {
			app = installation.Ref.App
		}
		if err := registry.ApplyReleaseInstallation(app, installation); err != nil {
			return err
		}
	}
	return nil
}

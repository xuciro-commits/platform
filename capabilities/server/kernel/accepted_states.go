package kernel

import (
	"encoding/json"
	"fmt"
	"maps"
	"platformserver/kernel/protocol"
	"slices"

	"platformserver/kernel/acceptedformat"
	"platformserver/platform"
)

func currentOwnerDigest(owner platform.AcceptedStateApp) (string, error) {
	switch fast := owner.(type) {
	case protocol.AcceptedStateDeltaOwner:
		return fast.CurrentAcceptedStateDigest()
	}
	prior, err := owner.AcceptedState()
	if err != nil {
		return "", err
	}
	return protocol.CanonicalDigest(prior)
}

func SavedStates(owners map[string]platform.AcceptedStateApp, bases map[string]json.RawMessage) ([]acceptedformat.State, error) {
	return SavedStatesWithDigests(owners, bases, nil)
}

func SavedStatesWithDigests(owners map[string]platform.AcceptedStateApp, bases map[string]json.RawMessage, baseDigests map[string]string) ([]acceptedformat.State, error) {
	var out []acceptedformat.State
	for _, id := range slices.Sorted(maps.Keys(owners)) {
		owner := owners[id]
		before := baseDigests[id]
		if before == "" {
			var err error
			before, err = protocol.CanonicalDigest(bases[id])
			if err != nil {
				return nil, err
			}
		}
		switch deltaOwner := owner.(type) {
		case protocol.AcceptedStateDeltaOwner:
			image, changed, err := deltaOwner.AcceptedStateChange(before)
			if err != nil {
				return nil, err
			}
			if !changed {
				continue
			}
			if err := owner.ValidateAcceptedState(image); err != nil {
				return nil, err
			}
			out = append(out, acceptedformat.State{App: id, Before: before, Image: image})
			continue
		}
		image, err := owner.AcceptedState()
		if err != nil {
			return nil, err
		}
		if err := owner.ValidateAcceptedState(image); err != nil {
			return nil, err
		}
		after, err := protocol.CanonicalDigest(image)
		if err != nil {
			return nil, err
		}
		if before != after {
			out = append(out, acceptedformat.State{App: id, Before: before, Image: image})
		}
	}
	return out, nil
}

func CheckStates(owners map[string]platform.AcceptedStateApp, states []acceptedformat.State) error {
	seen := map[string]bool{}
	for _, state := range states {
		owner := owners[state.App]
		if owner == nil || seen[state.App] || state.Before == "" || len(state.Image) == 0 {
			return fmt.Errorf("accepted result has a duplicate or unknown state owner %s", state.App)
		}
		seen[state.App] = true
		if err := owner.ValidateAcceptedState(state.Image); err != nil {
			return err
		}
		if hash, err := currentOwnerDigest(owner); err != nil || hash != state.Before {
			return fmt.Errorf("accepted state predecessor differs for %s", state.App)
		}
	}
	return nil
}

func ApplyStates(owners map[string]platform.AcceptedStateApp, states []acceptedformat.State) error {
	for _, state := range states {
		if err := owners[state.App].ApplyAcceptedState(state.Image); err != nil {
			return err
		}
	}
	return nil
}

func CheckDirectAndChild(direct []acceptedformat.InputRow, child acceptedformat.Batch) error {
	refs := make(map[string]bool, len(direct))
	for _, row := range direct {
		refs[row.Type+"/"+row.ID] = true
	}
	for _, row := range child.Rows {
		if refs[row.Type+"/"+row.ID] {
			return fmt.Errorf("accepted result writes the same direct and child record")
		}
	}
	for _, row := range child.DirectRows {
		if refs[row.Row.Type+"/"+row.Row.ID] {
			return fmt.Errorf("accepted result writes the same direct and child record")
		}
	}
	return nil
}

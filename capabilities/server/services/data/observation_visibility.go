package data

import "platformserver/platform"

func ProjectObservation(declaration *platform.ObservationDefinition, entities map[string]platform.RecordTypeInfo, actions map[string]platform.Action) (*platform.ObservationDefinition, bool) {
	info, found := entities[declaration.Object.Name]
	if !found {
		return nil, false
	}
	if declaration.DeviceField == "" && declaration.SubjectBinding == nil {
		return nil, false
	}
	if declaration.DeviceField != "" {
		if _, found := info.Field(declaration.DeviceField); !found {
			return nil, false
		}
	}
	if b := declaration.SubjectBinding; b != nil {
		bindingInfo, found := entities[b.Object.Name]
		if !found {
			return nil, false
		}
		for _, f := range []string{b.SubjectField, b.DeviceField, b.ValidFromField, b.ValidUntilField} {
			if f == "" {
				continue
			}
			if _, found := bindingInfo.Field(f); !found {
				return nil, false
			}
		}
	}
	visible := *declaration
	if visible.Decision != nil {
		readable := true
		for _, name := range ObservationDecisionFields(*visible.Decision) {
			if _, found := info.Field(name); !found {
				readable = false
			}
		}
		if _, found := actions[visible.Decision.Action.Name]; !found || !readable {
			visible.Decision = nil
		}
	}
	return &visible, true
}

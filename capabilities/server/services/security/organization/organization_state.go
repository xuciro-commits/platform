package organization

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"platformserver/platform"
	"slices"
)

func LegacyViewpoint(grid string) string {
	switch grid {
	case "Pr-Sr", "Pr-Cn", "Rs-Sr":
		return "organization"
	case "St-Tx", "St-Sr":
		return "function"
	case "Sv-Tx":
		return "output"
	case "Op-Pr", "Pj-Rm":
		return "control"
	}
	return ""
}

func (v *View) UnmarshalJSON(raw []byte) error {
	type current View
	var saved struct {
		current
		Grid string `json:"grid"`
	}
	if err := json.Unmarshal(raw, &saved); err != nil {
		return err
	}
	*v = View(saved.current)
	if v.Viewpoint == "" {
		v.Viewpoint = LegacyViewpoint(saved.Grid)
	}
	return nil
}

func (e *Enterprise) Authority() platform.Authority { return e.authority }

func (e *Enterprise) Fork(authority platform.Authority) (platform.Service, error) {
	e.mu.Lock()
	model := cloneModel(e.model)
	actions := e.actions
	e.mu.Unlock()
	if actions != nil {
		actions = actions.CloneActions()
	}
	return &Enterprise{tenant: e.tenant, model: model, actions: actions, authority: authority, authorities: e.authorities}, nil
}

func cloneAny(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return cloneMap(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = cloneAny(item)
		}
		return out
	default:
		return v
	}
}

func cloneMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = cloneAny(v)
	}
	return out
}

func cloneModel(m Model) Model {
	out := Model{
		UAF:         m.UAF,
		Scale:       m.Scale,
		Kinds:       slices.Clone(m.Kinds),
		TenantLinks: slices.Clone(m.TenantLinks),
	}
	if m.Elements != nil {
		out.Elements = make([]Element, len(m.Elements))
		for i, el := range m.Elements {
			el.Periods = slices.Clone(el.Periods)
			el.Properties = cloneMap(el.Properties)
			out.Elements[i] = el
		}
	}
	if m.Relationships != nil {
		out.Relationships = make([]Relationship, len(m.Relationships))
		for i, rel := range m.Relationships {
			rel.Periods = slices.Clone(rel.Periods)
			out.Relationships[i] = rel
		}
	}
	if m.Views != nil {
		out.Views = make([]View, len(m.Views))
		for i, view := range m.Views {
			view.Elements = slices.Clone(view.Elements)
			view.Layout = maps.Clone(view.Layout)
			view.Context = slices.Clone(view.Context)
			view.Pins = slices.Clone(view.Pins)
			out.Views[i] = view
		}
	}
	if m.Calendars != nil {
		out.Calendars = make([]platform.Calendar, len(m.Calendars))
		for i, cal := range m.Calendars {
			cal.Workdays = slices.Clone(cal.Workdays)
			cal.Holidays = slices.Clone(cal.Holidays)
			out.Calendars[i] = cal
		}
	}
	return out
}

func (e *Enterprise) AcceptedState() (json.RawMessage, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return json.Marshal(e.model)
}

func (*Enterprise) ValidateAcceptedState(raw json.RawMessage) error {
	_, err := decodeAcceptedModel(raw)
	return err
}

func decodeAcceptedModel(raw json.RawMessage) (Model, error) {
	var model Model
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&model); err != nil {
		return Model{}, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Model{}, fmt.Errorf("accepted enterprise state has trailing data")
	}
	ids := map[string]bool{}
	for _, element := range model.Elements {
		if element.ID == "" || ids[element.ID] {
			return Model{}, fmt.Errorf("accepted enterprise state has an invalid element")
		}
		ids[element.ID] = true
	}
	ids = map[string]bool{}
	for _, relationship := range model.Relationships {
		if relationship.ID == "" || ids[relationship.ID] {
			return Model{}, fmt.Errorf("accepted enterprise state has an invalid relationship")
		}
		ids[relationship.ID] = true
	}
	ids = map[string]bool{}
	for _, view := range model.Views {
		if view.ID == "" || ids[view.ID] {
			return Model{}, fmt.Errorf("accepted enterprise state has an invalid view")
		}
		ids[view.ID] = true
	}
	return model, nil
}

func (e *Enterprise) ApplyAcceptedState(raw json.RawMessage) error {
	model, err := decodeAcceptedModel(raw)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.model = model
	return nil
}

var _ platform.AcceptedStateApp = (*Enterprise)(nil)

package organization

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"platformserver/platform"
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
	raw, err := e.AcceptedState()
	if err != nil {
		return nil, err
	}
	fork := &Enterprise{tenant: e.tenant, authority: authority, authorities: e.authorities}
	if err := fork.ApplyAcceptedState(raw); err != nil {
		return nil, err
	}
	return fork, nil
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

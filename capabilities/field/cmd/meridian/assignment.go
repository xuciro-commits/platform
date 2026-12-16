package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"platformfield"
	"platformfield/device"
)

// Station is the local installation profile. Job identity, operator, binding
// generation and revision are resolved from authorized host records.
type Station struct {
	Type         string            `json:"type"`
	State        string            `json:"state"`
	Action       string            `json:"action"`
	ScanField    string            `json:"scanField"`
	StationField string            `json:"stationField"`
	BindingType  string            `json:"bindingType"`
	Binding      field.Binding     `json:"binding"`
	Need         field.Requirement `json:"need"`
	Reader       device.Reader     `json:"reader"`
	DurationMS   int               `json:"durationMs"`
}

type catalog struct {
	PrincipalID string
	Actions     []struct {
		Schema, Target string
		SchemaVersion  struct {
			Family  int
			Version string
		}
	}
	Declarations []struct{ DataClass, AuthorityID string }
}

func (h Host) catalog() (catalog, error) {
	var c catalog
	var identity struct{ TenantID, PrincipalID string }
	if err := h.request("/v1/me", nil, "", &identity); err != nil {
		return c, err
	}
	if identity.TenantID != h.Tenant || identity.PrincipalID == "" {
		return c, errors.New("unexpected host identity")
	}
	c.PrincipalID = identity.PrincipalID
	if err := h.request("/v1/actions", nil, "", &c.Actions); err != nil {
		return c, err
	}
	err := h.request("/v1/declarations", nil, "", &c.Declarations)
	return c, err
}

func (c catalog) resolve(t Target) (string, string, int, error) {
	schema := t.Type + "." + t.Action
	for _, a := range c.Actions {
		if a.Schema != schema || a.Target != t.Type || a.SchemaVersion.Family <= 0 || a.SchemaVersion.Version == "" {
			continue
		}
		for _, d := range c.Declarations {
			if d.DataClass == t.Type && d.AuthorityID != "" {
				return d.AuthorityID, a.SchemaVersion.Version, a.SchemaVersion.Family, nil
			}
		}
	}
	return "", "", 0, fmt.Errorf("missing authorized action %s", schema)
}

func (h Host) one(typ string, domain [][]string) (map[string]json.RawMessage, error) {
	filter, err := json.Marshal(domain)
	if err != nil {
		return nil, err
	}
	var page struct {
		Total   int
		Partial bool
		Records []map[string]json.RawMessage
	}
	if err = h.request("/v1/records/"+url.PathEscape(typ)+"?limit=2&domain="+url.QueryEscape(string(filter)), nil, "", &page); err != nil {
		return nil, err
	}
	if page.Partial || page.Total != 1 || len(page.Records) != 1 {
		return nil, fmt.Errorf("expected exactly one authorized %s record, got %d (partial=%t)", typ, page.Total, page.Partial)
	}
	return page.Records[0], nil
}

func (h Host) prepare(s Station) (Job, error) {
	var j Job
	if err := h.validate(); err != nil {
		return j, err
	}
	b := s.Binding
	if s.Type == "" || s.Action == "" || s.State == "" || s.ScanField == "" || s.StationField == "" || s.BindingType == "" || s.DurationMS <= 0 || s.DurationMS > 3600000 || b.Source == "" || b.Slot.Station == "" {
		return j, errors.New("incomplete station profile")
	}
	c, err := h.catalog()
	if err != nil {
		return j, err
	}
	t := Target{Tenant: h.Tenant, Principal: c.PrincipalID, Origin: h.URL, Type: s.Type, Action: s.Action, ScanField: s.ScanField}
	t.Authority, t.Version, t.Family, err = c.resolve(t)
	if err != nil {
		return j, err
	}
	mapping, err := h.one(s.BindingType, [][]string{{"state", "=", "active"}, {"station", "=", b.Slot.Station}, {"operatorid", "=", c.PrincipalID}, {"source", "=", b.Source}})
	if err != nil {
		return j, err
	}
	var code string
	var from time.Time
	if json.Unmarshal(mapping["binding"], &code) != nil || json.Unmarshal(mapping["validfrom"], &from) != nil || from.IsZero() {
		return j, errors.New("missing binding or effective time")
	}
	id, generation, _ := strings.Cut(code, ":")
	b.ID, err = strconv.ParseUint(id, 10, 64)
	if err != nil || b.ID == 0 || id != strconv.FormatUint(b.ID, 10) || generation == "" {
		return j, errors.New("invalid device binding identity")
	}
	b.Generation, b.FromUS, b.UntilUS = generation, from.UnixMicro(), 0
	row, err := h.one(s.Type, [][]string{{"state", "=", s.State}, {s.StationField, "=", b.Slot.Station}, {"binding", "=", code}, {"source", "=", b.Source}})
	if err != nil {
		return j, err
	}
	var assigned string
	if json.Unmarshal(row["binding"], &assigned) != nil || assigned != code || json.Unmarshal(row["id"], &j.Operation.ID) != nil || j.Operation.ID == "" || json.Unmarshal(row["revision"], &t.Revision) != nil || t.Revision <= 0 || json.Unmarshal(row[s.ScanField], &t.Scan) != nil || t.Scan == "" {
		return j, errors.New("missing or inconsistent assigned identity, revision or scan")
	}
	j.Operation.Slot, j.Operation.Need = b.Slot, s.Need
	j.Binding, j.Reader, j.DurationMS, j.Target = b, s.Reader, s.DurationMS, t
	return j, nil
}

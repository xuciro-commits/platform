package actions

import (
	"slices"
	"strings"

	"platformserver/platform"
)

type CatalogHooks struct {
	Apps          func() []platform.Service
	Entities      func() []platform.RecordTypeInfo
	Provider      func(used string) (platform.Service, string, bool)
	ContractTitle func(protocol string) string
	SchemaVersion func(platform.Service, platform.Action) (platform.SchemaVersion, error)
}

func (h CatalogHooks) Of(m platform.Member) []platform.Action {
	out := []platform.Action{}
	entities := map[string]platform.RecordTypeInfo{}
	for _, info := range h.Entities() {
		entities[info.Type] = info
	}
	for _, a := range h.Apps() {
		appID := a.Manifest().ID
		cat := a.Manifest().Actions
		caller := platform.Caller{Member: m, App: appID}
		for _, action := range cat.All() {
			req, rules, ok := cat.AuthorizationRequest(caller, action.Schema, action.Target)
			if !ok || !m.AuthorizationEngine().Decide(req, rules...).Allow {
				continue
			}
			var unconnected []string
			if !slices.ContainsFunc(action.Uses, func(used string) bool {
				owner, schema, _ := h.Provider(used)
				if owner == nil {
					if slices.Contains(action.OptionalUses, used) {
						protocol, _, _ := strings.Cut(used, "#")
						title := protocol
						if h.ContractTitle != nil {
							title = h.ContractTitle(protocol)
						}
						if !slices.Contains(unconnected, title) {
							unconnected = append(unconnected, title)
						}
						return false
					}
					return true
				}
				return !owner.Manifest().Actions.PermitsAny(m.RolesFor(owner.Manifest().ID, schema), schema)
			}) {
				action.Unconnected = unconnected
				if version, err := h.SchemaVersion(a, action); err == nil {
					action.SchemaVersion = &version
				}
				if info, ok := entities[action.Target]; ok && info.App == a.Manifest().ID &&
					slices.Contains(info.Standard, action.Schema) && (action.Schema == info.Type+".create" || action.Schema == info.Type+".edit") {
					action.Payload = slices.DeleteFunc(slices.Clone(action.Payload), func(input platform.Field) bool {
						field, visible := info.Field(input.Name)
						return !visible || field.ReadOnly || !slices.ContainsFunc(m.RolesIn(info.Type), field.Writes)
					})
					action.Payload = describeInputReferences(action.Payload, info.Fields)
				}
				out = append(out, action)
			}
		}
	}
	visible := make(map[string]bool, len(out))
	for _, action := range out {
		visible[action.Schema] = true
	}
	for i := range out {
		if !visible[out[i].Reverse] {
			out[i].Reverse = ""
		}
	}
	return out
}

// Discovery enriches the authorized payload, not the accepted action schema or its version.
func describeInputReferences(payload []platform.Field, fields []platform.FieldInfo) []platform.Field {
	out := slices.Clone(payload)
	for i := range out {
		fieldIndex := slices.IndexFunc(fields, func(f platform.FieldInfo) bool { return f.Name == out[i].Name })
		if fieldIndex < 0 {
			continue
		}
		field := fields[fieldIndex]
		if field.Type == "reference" {
			out[i].Ref = field.Ref
			out[i].RefWhere = field.RefWhere
		}
		if field.RefType != "" && slices.ContainsFunc(payload, func(p platform.Field) bool { return p.Name == field.RefType }) {
			out[i].RefType = field.RefType
		}
		if out[i].Type == "lines" {
			out[i].Fields = describeInputReferences(out[i].Fields, field.Fields)
		}
	}
	return out
}

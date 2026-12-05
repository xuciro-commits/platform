package authoring

import (
	"encoding/json"
	"maps"
	"platformserver/kernel/protocol"
	"platformserver/services/ontology"
	"slices"
	"strings"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/records"
	"platformserver/platform"
)

func StoreResourceRows(store *records.Store, role func(project string) string) ResourceRows {
	return ResourceRows{
		Get: func(typ, id string) (any, bool) {
			if row := store.Type(typ).Rows().Get(id); row != nil {
				return row.Value.Interface(), true
			}
			return nil, false
		},
		ForDraft: func(typ, id string) (protocol.Resource, bool) {
			return records.FindRow(store, ResourceType, []records.StateMatch{
				{Path: []string{"value", "type"}, Values: []string{typ}},
				{Path: []string{"value", "draft"}, Values: []string{id}},
			}, func(resource protocol.Resource) bool { return resource.Type == typ && resource.Draft == id })
		},
		ForObject: func(typ string) (protocol.Resource, bool) {
			return records.FindRow(store, ResourceType, []records.StateMatch{
				{Path: []string{"value", "ref", "kind"}, Values: []string{string(platform.AssetObject)}},
				{Path: []string{"value", "ref", "name"}, Values: []string{typ}},
			}, func(resource protocol.Resource) bool {
				return resource.Ref.Kind == platform.AssetObject && resource.Ref.Name == typ
			})
		},
		Role: role,
	}
}

const archivedResourceState = "archived"

func managedResourceRetired(resource protocol.Resource) bool {
	return resource.ManagedBy != "" && resource.State == archivedResourceState
}

func ResourceActionRetired(store *records.Store, name, target string) bool {
	names := []string{name}
	if target != "" && target != name {
		names = append(names, target)
	}
	_, retired := records.FindRow(store, ResourceType, []records.StateMatch{
		{Path: []string{"value", "state"}, Values: []string{archivedResourceState}},
		{Path: []string{"value", "ref", "name"}, Values: names},
	}, func(resource protocol.Resource) bool {
		return managedResourceRetired(resource) &&
			(resource.Ref.Name == name || resource.Ref.Kind == platform.AssetObject && resource.Ref.Name == target)
	})
	return retired
}

func StoreResources(store *records.Store) []protocol.Resource {
	var out []protocol.Resource
	if rows := store.Type(ResourceType); rows != nil {
		for _, row := range rows.Rows().All() {
			out = append(out, row.Value.Interface().(protocol.Resource))
		}
	}
	return out
}

func StoreDirectory(store *records.Store, role func(project string) string) ResourceDirectory {
	var folders []Folder
	if rows := store.Type(FolderType); rows != nil {
		for _, row := range rows.Rows().All() {
			folders = append(folders, row.Value.Interface().(Folder))
		}
	}
	return NewDirectory(StoreResources(store), folders, role)
}

func StoreBootstrap(tenant string, definitions []platform.Definition, store *records.Store, submit func(*pb.Submission) error) ResourceBootstrap {
	return ResourceBootstrap{Tenant: tenant, Definitions: definitions, Submit: submit,
		Drafts: func(match func(string) bool) []DraftRecord {
			store.Lock()
			defer store.Unlock()
			var out []DraftRecord
			for _, recordType := range store.Types() {
				if typ := recordType.Info().Type; match(typ) {
					for id, row := range recordType.Rows().All() {
						out = append(out, DraftRecord{Type: typ, ID: id, Value: row.Value.Interface()})
					}
				}
			}
			return out
		},
		Exists: func(rid string) bool {
			store.Lock()
			defer store.Unlock()
			existing := store.Type(ResourceType)
			return existing != nil && existing.Rows().Get(rid) != nil
		},
		Snapshot: func() (apps []protocol.Application, resources []protocol.Resource) {
			store.Lock()
			defer store.Unlock()
			if rows := store.Type(protocol.AppType); rows != nil {
				for _, row := range rows.Rows().All() {
					apps = append(apps, row.Value.Interface().(protocol.Application))
				}
			}
			return apps, StoreResources(store)
		}}
}

func MarkedResources(marked map[platform.AssetRef]bool, resources []protocol.Resource, role func(project string) string) []ResourceEntry {
	out := []ResourceEntry{}
	for _, resource := range resources {
		if marked[resource.Ref] && !resource.Archived {
			held := role(resource.Project)
			out = append(out, ResourceEntry{Resource: resource, Path: []string{}, CanOpen: held != "" && held != protocol.ProjectDiscovererRole, CanEdit: false})
		}
	}
	slices.SortFunc(out, func(a, b ResourceEntry) int { return strings.Compare(a.ID, b.ID) })
	return out
}

type BranchReviewers struct {
	People   []protocol.ProjectPerson `json:"people"`
	Required int                      `json:"required"`
}

type ReviewerHooks struct {
	Holding []string
	Member  func(id string) (platform.Member, bool)
	Role    func(member platform.Member, project string) string
	Name    func(id string) string
}

func (h ReviewerHooks) Eligible(branch Branch, caller string, projects []string, required int) BranchReviewers {
	out := BranchReviewers{People: []protocol.ProjectPerson{}, Required: required}
	for _, id := range h.Holding {
		member, found := h.Member(id)
		if !found || !member.Active() || member.Agent || id == branch.Created.By || id == caller || slices.ContainsFunc(branch.Changes, func(change BranchChange) bool { return change.By == id }) {
			continue
		}
		if !slices.ContainsFunc(projects, func(project string) bool {
			role := h.Role(member, project)
			return role != protocol.ProjectOwnerRole && role != protocol.ProjectEditorRole
		}) {
			out.People = append(out.People, protocol.ProjectPerson{ID: id, Name: h.Name(id)})
		}
	}
	return out
}

type WorkingStateView struct {
	Record *WorkingState `json:"record,omitempty"`
	ID     string        `json:"id"`
}

type WorkingStateList struct {
	Resources []WorkingState `json:"resources"`
}

func ReadWorkingStates(branch string, read func(platform.Query) ([]any, *platform.Error)) (WorkingStateList, *platform.Error, error) {
	states := []WorkingState{}
	query := platform.Query{Domain: platform.Raw([][]any{{"branch", "=", branch}}), Limit: 500, Sort: []string{"id"}}
	for {
		page, refusal := read(query)
		if refusal != nil {
			return WorkingStateList{}, refusal, nil
		}
		var selected []WorkingState
		if err := json.Unmarshal(platform.Raw(page), &selected); err != nil {
			return WorkingStateList{}, nil, err
		}
		for _, state := range selected {
			if !state.Archived {
				states = append(states, state)
			}
		}
		if len(page) < query.Limit {
			return WorkingStateList{Resources: states}, nil, nil
		}
		query.Offset += len(page)
	}
}

func ReadWorkingState(id string, raw json.RawMessage, refusal *platform.Error) (WorkingStateView, *platform.Error, error) {
	view := WorkingStateView{ID: id}
	if refusal != nil {
		if refusal.Code != pb.ErrorCode_ERROR_CODE_NOT_FOUND {
			return WorkingStateView{}, refusal, nil
		}
		return view, nil, nil
	}
	var state WorkingState
	if err := json.Unmarshal(raw, &state); err != nil {
		return WorkingStateView{}, nil, err
	}
	if !state.Archived {
		view.Record = &state
	}
	return view, nil, nil
}

func ProjectHidden(store *records.Store, tenant string, m platform.Member, et *records.Type, role func(m platform.Member, project string) string) bool {
	info := et.Info()
	if !ProjectDelegated(m) || info.App != ID || BranchDraftType(info.Type) || info.Type == ResourceType || info.Type == FolderType || info.Type == WorkingStateType || info.Type == BranchType {
		return false
	}
	resources := store.Type(ResourceType)
	if resources == nil {
		return false
	}
	row := resources.Rows().Get(protocol.ResourceID(tenant, platform.AssetRef{App: ID, Kind: platform.AssetObject, Name: info.Type}))
	if row == nil {
		return false
	}
	held := role(m, row.Value.Interface().(protocol.Resource).Project)
	return held == "" || held == protocol.ProjectDiscovererRole
}

func MaskDraftObject(record any, m platform.Member, reader ConstructionDraftReader, mask func(canonical any) any) (any, *platform.Error) {
	var object ontology.Object
	switch value := record.(type) {
	case ontology.Object:
		object = value
	default:
		return record, nil
	}
	if !m.Holds(ID, Builder) || reader == nil {
		return record, nil
	}
	canonical, err := reader.CanonicalObject(object)
	if err != nil {
		return record, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
	}
	return mask(canonical), nil
}

func ManagedDefinition(store *records.Store, tenant string, ref platform.AssetRef) bool {
	directory := store.Type(ResourceType)
	if directory == nil {
		return false
	}
	row := directory.Rows().Get(protocol.ResourceID(tenant, ref))
	return row != nil && row.Value.Interface().(protocol.Resource).ManagedBy != ""
}

func ProjectRoleOf(m platform.Member, access protocol.ProjectAccess, project string) string {
	if m.Holds("platform", "admin") || HoldsIndependentRole(m, Builder) {
		return protocol.ProjectOwnerRole
	}
	if access == nil {
		return ""
	}
	return access.ProjectRole(m.ID, project)
}

func ProtocolSurfaceIndex(store *records.Store) (present map[platform.AssetRef]bool, inactive map[platform.AssetRef]bool, retiredNames map[string]bool, retiredObjects map[string]bool) {
	present = map[platform.AssetRef]bool{}
	inactive = map[platform.AssetRef]bool{}
	retiredNames = map[string]bool{}
	retiredObjects = map[string]bool{}
	for _, res := range StoreResources(store) {
		present[res.Ref] = true
		if res.ManagedBy != "" && res.Archived {
			inactive[res.Ref] = true
		}
		if managedResourceRetired(res) {
			retiredNames[res.Ref.Name] = true
			if res.Ref.Kind == platform.AssetObject {
				retiredObjects[res.Ref.Name] = true
			}
		}
	}
	return present, inactive, retiredNames, retiredObjects
}

func ProtocolAssetActiveFromIndex(present, inactive map[platform.AssetRef]bool, ref platform.AssetRef) bool {
	if ref.Name == "" {
		return true
	}
	if present[ref] {
		return !inactive[ref]
	}
	if ref.Kind == platform.AssetObject {
		if i := strings.LastIndexByte(ref.Name, '.'); i > strings.IndexByte(ref.Name, '.') {
			parent := ref
			parent.Name = ref.Name[:i]
			if present[parent] {
				return !inactive[parent]
			}
		}
	}
	return true
}

func BuildActiveProtocolSurface(store *records.Store) *protocol.ActiveProtocolSurface {
	present, inactive, rNames, rObjects := ProtocolSurfaceIndex(store)
	return &protocol.ActiveProtocolSurface{
		PresentAssets:  present,
		InactiveAssets: inactive,
		RetiredNames:   rNames,
		RetiredObjects: rObjects,
		HiddenAIFields: records.HiddenAIFields(store),
	}
}

func ComposeModelToolCatalog(gen uint64, key string, member platform.Member, idx *protocol.ActiveProtocolSurface, defs []platform.Definition, catalog []platform.Action, apps []protocol.ApplicationView) protocol.ModelToolCatalog {
	var entities []platform.RecordTypeInfo
	for _, def := range defs {
		if def.Entity != nil && (def.Source == "code" || ProtocolAssetActiveFromIndex(idx.PresentAssets, idx.InactiveAssets, def.Ref)) {
			entities = append(entities, *def.Entity)
		}
	}
	actions := slices.DeleteFunc(slices.Clone(catalog), func(a platform.Action) bool {
		return idx.RetiredNames[a.Schema] || (a.Target != "" && idx.RetiredObjects[a.Target])
	})
	return protocol.ModelToolCatalog{Epoch: gen, Key: key, Roles: maps.Clone(member.Roles), Grants: slices.Clone(member.Grants), Entities: entities, Actions: actions, Applications: apps, HiddenAIFields: idx.HiddenAIFields}
}

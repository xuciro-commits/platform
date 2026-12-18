package work

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
)

const (
	maxPreferenceScopeLen  = 160
	maxPreferencePatchSize = 16384
	maxInspectorPatchSize  = 8192
)

func savedViewEntity() platform.RecordType {
	owner := func(record any) []string { return []string{record.(SavedView).Owner} }
	return platform.RecordType{Type: ViewType, Title: "Saved view", Model: SavedView{}, Scope: platform.Scope{
		Default: platform.ScopeOwn, Owner: "owner", Participants: owner,
		Share: func(record any, member string) (bool, string) {
			view := record.(SavedView)
			if view.Owner == member || view.Share == "tenant" {
				return true, ""
			}
			if view.Share == "project" {
				return false, view.Project
			}
			return false, ""
		},
	}}
}

func viewActions() []platform.Action {
	roles := []string{platform.AnyMember}
	return []platform.Action{
		{Schema: SchemaViewShare, Target: ViewType, Capability: "views", Title: "Share view", Description: "Change who can read the saved view definition.",
			Roles: roles, Payload: []platform.Field{
				{Name: "scope", Type: "string", Required: true, Choices: []string{"self", "project", "tenant"}, Description: "Who can read the view"},
				{Name: "project", Type: "string", Description: "Project ID for a project view"},
			}},
		{Schema: SchemaViewPreference, Target: ViewPreferenceType, New: true, Capability: "views", Title: "Set personal view preference",
			Description: "Pin a view, set a default view, or save personal surface and inspector preferences without changing anyone else's preferences.", Roles: roles, Payload: []platform.Field{
				{Name: "view", Type: "string", Description: "Saved view ID"},
				{Name: "entity", Type: "string", Description: "Entity type when saving entity-scoped preferences"},
				{Name: "surface", Type: "string", Description: "Normalized route surface key when saving page-scoped preferences"},
				{Name: "pinned", Type: "boolean", Description: "Pin or unpin this view"},
				{Name: "default", Type: "boolean", Description: "Set or clear this view as your default"},
				{Name: "patch", Type: "string", Description: "Sparse delta SurfacePatch JSON for implicit personal view state"},
				{Name: "inspector", Type: "string", Description: "Personal Property Inspector preferences JSON"},
			}},
		{Schema: SchemaNavPreference, Target: NavPreferenceType, New: true, Capability: "views", Title: "Set personal navigation preference",
			Description: "Save personal sidebar collapse states, custom navigation item ordering, and personal starred items for an application.", Roles: roles, Payload: []platform.Field{
				{Name: "app", Type: "string", Required: true, Description: "Application ID"},
				{Name: "collapsed", Type: "string", Description: "Collapsed section and group states JSON"},
				{Name: "order", Type: "string", Description: "Custom navigation ordering JSON"},
				{Name: "favorites", Type: "string", Description: "Personal starred records JSON array"},
			}},
	}
}

func validPreferenceKey(raw string) bool {
	if raw == "" || len(raw) > maxPreferenceScopeLen {
		return false
	}
	return !strings.ContainsAny(raw, "/@ \t\r\n")
}

func shareView(c platform.Caller, s *pb.Submission, view SavedView, exists bool, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	if !exists || view.Archived {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	var input struct{ Scope, Project string }
	if json.Unmarshal(s.GetPayload(), &input) != nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	if input.Scope == "project" {
		decision := c.Authorize(platform.AuthzRequest{Principal: c.ID, Tenant: c.Tenant, Kind: "read", Type: protocol.AppType, Record: input.Project}, now)
		if input.Project == "" || !decision.Allow {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Choose a project you may read")
		}
	} else {
		input.Project = ""
	}
	view.Share, view.Project = input.Scope, input.Project
	return func(record *pb.ChangeRecord) { c.Put(record, view) }, nil
}

func (w *Work) viewPreference(c platform.Caller, s *pb.Submission, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	var fields map[string]json.RawMessage
	if json.Unmarshal(s.GetPayload(), &fields) != nil {
		return nil, invalid
	}
	var input struct {
		View            string
		Entity          string
		Surface         string
		Pinned, Default *bool
		Patch           string
		Inspector       string
	}
	if json.Unmarshal(s.GetPayload(), &input) != nil {
		return nil, invalid
	}
	_, hasPatch := fields["patch"]
	_, hasInspector := fields["inspector"]
	if hasPatch {
		if err := protocol.CheckWorkPreferenceJSON(input.Patch, maxPreferencePatchSize); err != nil {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
		}
	}
	if hasInspector {
		if err := protocol.CheckWorkPreferenceJSON(input.Inspector, maxInspectorPatchSize); err != nil {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
		}
	}

	if input.View != "" {
		if input.Pinned == nil && input.Default == nil && !hasPatch && !hasInspector {
			return nil, invalid
		}
		view, exists := platform.Get[SavedView](c, input.View)
		decision := c.Authorize(platform.AuthzRequest{Principal: c.ID, Tenant: c.Tenant, Kind: "read", Type: ViewType, Record: input.View}, now)
		if !exists || view.Archived || !decision.Allow {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		scopeKey := view.Entity
		if input.Surface != "" {
			if !validPreferenceKey(input.Surface) {
				return nil, invalid
			}
			scopeKey = input.Surface
		}
		id := c.ID + "@" + scopeKey
		if id != s.GetTarget().GetId() {
			return nil, invalid
		}
		pref, _ := platform.Get[protocol.SavedViewPreference](c, id)
		pref.ID, pref.Member, pref.Entity = id, c.ID, view.Entity
		if input.Surface != "" {
			pref.Surface = input.Surface
		}
		if input.Pinned != nil {
			pref.Pinned = slices.Clone(pref.Pinned)
			if *input.Pinned && !slices.Contains(pref.Pinned, view.ID) {
				pref.Pinned = append(pref.Pinned, view.ID)
			} else if !*input.Pinned {
				pref.Pinned = slices.DeleteFunc(pref.Pinned, func(known string) bool { return known == view.ID })
			}
		}
		if input.Default != nil {
			if *input.Default {
				pref.Default = view.ID
			} else if pref.Default == view.ID {
				pref.Default = ""
			}
		}
		if hasPatch {
			pref.Patch = input.Patch
		}
		if hasInspector {
			pref.Inspector = input.Inspector
		}
		return func(record *pb.ChangeRecord) { c.Put(record, pref) }, nil
	}

	if !hasPatch && !hasInspector && (input.Default == nil || *input.Default) {
		return nil, invalid
	}
	scopeKey := input.Surface
	if scopeKey != "" {
		if !validPreferenceKey(scopeKey) || (input.Entity != "" && !validPreferenceKey(input.Entity)) {
			return nil, invalid
		}
	} else {
		if !validPreferenceKey(input.Entity) {
			return nil, invalid
		}
		scopeKey = input.Entity
	}
	id := c.ID + "@" + scopeKey
	if id != s.GetTarget().GetId() {
		return nil, invalid
	}
	pref, _ := platform.Get[protocol.SavedViewPreference](c, id)
	pref.ID, pref.Member = id, c.ID
	if input.Surface != "" {
		pref.Surface = input.Surface
	}
	if input.Entity != "" {
		pref.Entity = input.Entity
	}
	if input.Default != nil && !*input.Default {
		pref.Default = ""
	}
	if hasPatch {
		pref.Patch = input.Patch
	}
	if hasInspector {
		pref.Inspector = input.Inspector
	}
	return func(record *pb.ChangeRecord) { c.Put(record, pref) }, nil
}

func (w *Work) navPreference(c platform.Caller, s *pb.Submission) (func(*pb.ChangeRecord), *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	var fields map[string]json.RawMessage
	if json.Unmarshal(s.GetPayload(), &fields) != nil {
		return nil, invalid
	}
	var input struct {
		App       string
		Collapsed string
		Order     string
		Favorites string
	}
	if json.Unmarshal(s.GetPayload(), &input) != nil || !validPreferenceKey(input.App) {
		return nil, invalid
	}
	_, hasCollapsed := fields["collapsed"]
	_, hasOrder := fields["order"]
	_, hasFavorites := fields["favorites"]
	if !hasCollapsed && !hasOrder && !hasFavorites {
		return nil, invalid
	}
	if hasCollapsed {
		if err := protocol.CheckWorkPreferenceJSON(input.Collapsed, maxPreferencePatchSize); err != nil {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
		}
	}
	if hasOrder {
		if err := protocol.CheckWorkPreferenceJSON(input.Order, maxPreferencePatchSize); err != nil {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
		}
	}
	if hasFavorites {
		if err := protocol.CheckWorkPreferenceListJSON(input.Favorites, maxPreferencePatchSize); err != nil {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
		}
	}
	id := c.ID + "@" + input.App
	if id != s.GetTarget().GetId() {
		return nil, invalid
	}
	pref, _ := platform.Get[protocol.NavPreference](c, id)
	pref.ID, pref.Member, pref.App = id, c.ID, input.App
	if hasCollapsed {
		pref.Collapsed = input.Collapsed
	}
	if hasOrder {
		pref.Order = input.Order
	}
	if hasFavorites {
		pref.Favorites = input.Favorites
	}
	return func(record *pb.ChangeRecord) { c.Put(record, pref) }, nil
}

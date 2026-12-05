package host

import (
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
	"platformserver/services/objects"
)

func (t *Tenant) objectOwner(store *records.Store) *objects.Owner {
	return &objects.Owner{
		Store:                  store,
		BaseStore:              t.Projection,
		TenantID:               t.ID,
		Admit:                  t.Admits,
		AuthorizationMember:    t.authorizationMember,
		Caller:                 t.objectCaller,
		Authorize:              t.authorizeFrom,
		AuthorizeRecordSet:     t.authorizer().RecordSet,
		Visible:                t.visibleIn,
		VisibleForCaller:       t.visibleForCallerIn,
		VisibilityForCaller:    t.visibilityForCallerIn,
		MayRead:                t.mayReadIn,
		MayCallRead:            t.mayCallRead,
		Definitions:            t.Definitions,
		Entity:                 t.Entity,
		App:                    t.App,
		BindInterface:          t.bindInterfaceQuery,
		ValidateInterfaceQuery: t.checkInterfaceQueryFields,
		VisibleLink:            t.visibleLink,
		HasProcesses:           func() bool { return t.Processes != nil },
		Follows:                t.objectFollows,
		MemberDisplayName:      func(id string) string { return t.IdentityProfile.MemberDisplayName(id) },
		Deliveries:             t.outbound.RecordDeliveries,
		AuditPersonal:          t.AuditLog.ReadPersonal,
		RecordSetBinding:       t.recordSetBinding,
		Claims:                 t.Claims.Facts,
	}
}

func (t *Tenant) objectCaller(m platform.Member, app string) platform.Caller {
	return platform.NewCaller(runtime{t: t, scoped: true}, m, app, false, false)
}

func (t *Tenant) objectFollows(m platform.Member, target string) bool {
	follow, ok := platform.Get[protocol.RecordFollow](t.automation(protocol.RelationsApp, false), protocol.FollowID(m.ID, target))
	return ok && !follow.Archived
}

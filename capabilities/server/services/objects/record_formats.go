package objects

import (
	"platformserver/kernel/records"
	"platformserver/platform"
	"time"
)

func (t *Owner) recordFormats(store *records.Store, c platform.Caller, et *records.Type, id string, record any, now time.Time, held bool, pageCache ...*map[string]bool) map[string]platform.FieldFormat {
	isStatic := staticFieldReadAuth(et.Info())
	var local map[string]bool
	cachePtr := &local
	if isStatic && len(pageCache) > 0 && pageCache[0] != nil {
		cachePtr = pageCache[0]
	}
	return et.Formats().Evaluate(record, func(field string) bool {
		if allowed, ok := (*cachePtr)[field]; ok {
			return allowed
		}
		recID := id
		if isStatic {
			recID = ""
		}
		decision := t.authorizeFrom(store, c, platform.AuthzRequest{Principal: c.ID, Tenant: c.Tenant, Kind: "read", Type: et.Info().Type, Record: recID, Fields: []string{field}}, now, held)
		if *cachePtr == nil {
			*cachePtr = map[string]bool{}
		}
		(*cachePtr)[field] = decision.Allow && len(decision.Withheld) == 0
		return (*cachePtr)[field]
	})
}

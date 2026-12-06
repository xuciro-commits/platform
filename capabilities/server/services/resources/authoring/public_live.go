package authoring

import (
	"encoding/json"
	"net/url"
	"platformserver/platform"
	"slices"
	"strings"
	"time"
)

func PublicLiveKeyer(m platform.Member, query, language string) func(version string, entity func(string) (platform.RecordTypeInfo, bool)) (string, bool) {
	target, body, post := strings.Cut(query, "\n")
	if post || body != "" || ProjectDelegated(m) {
		return func(string, func(string) (platform.RecordTypeInfo, bool)) (string, bool) { return "", false }
	}
	u, err := url.Parse(target)
	if err != nil || !strings.HasPrefix(u.Path, "/v1/records/") {
		return func(string, func(string) (platform.RecordTypeInfo, bool)) (string, bool) { return "", false }
	}
	typ, tail, _ := strings.Cut(strings.TrimPrefix(u.Path, "/v1/records/"), "/")
	if typ == "" || tail != "" {
		return func(string, func(string) (platform.RecordTypeInfo, bool)) (string, bool) { return "", false }
	}
	for name := range u.Query() {
		if !slices.Contains([]string{"limit", "offset", "sort", "archived"}, name) {
			return func(string, func(string) (platform.RecordTypeInfo, bool)) (string, bool) { return "", false }
		}
	}
	markings := slices.Sorted(slices.Values(m.Markings))
	declass := slices.Sorted(slices.Values(m.Declassifications))
	scopes := slices.Sorted(slices.Values(m.Scopes))
	var cachedType string
	var cachedRoles []string
	var cachedProfile string
	return func(version string, entity func(string) (platform.RecordTypeInfo, bool)) (string, bool) {
		info, found := entity(typ)
		if !found || info.Scope.Participants != nil || info.Scope.Through != nil {
			return "", false
		}
		roles := m.RolesIn(info.Type)
		for _, role := range roles {
			if info.Scope.Level(role) != platform.ScopeTenant {
				return "", false
			}
		}
		if cachedProfile == "" || cachedType != info.Type || !slices.Equal(cachedRoles, roles) {
			sorted := slices.Clone(roles)
			slices.Sort(sorted)
			raw, _ := json.Marshal([]any{sorted, markings, declass, scopes, m.AIContext})
			cachedType, cachedRoles, cachedProfile = info.Type, slices.Clone(roles), string(raw)
		}
		day := time.Now().UTC().Format(time.DateOnly)
		var b strings.Builder
		b.Grow(len(query) + len(version) + len(day) + len(language) + len(cachedProfile) + 4)
		b.WriteString(query)
		b.WriteByte('\n')
		b.WriteString(version)
		b.WriteByte('\n')
		b.WriteString(day)
		b.WriteByte('\n')
		b.WriteString(language)
		b.WriteByte('\n')
		b.WriteString(cachedProfile)
		return b.String(), true
	}
}

func PublicLiveKey(m platform.Member, query, version, language string, entity func(string) (platform.RecordTypeInfo, bool)) (string, bool) {
	return PublicLiveKeyer(m, query, language)(version, entity)
}

func PublicLiveKeys(m platform.Member) func(query, version, language string, entity func(string) (platform.RecordTypeInfo, bool)) (string, bool) {
	var keyers map[string]func(string, func(string) (platform.RecordTypeInfo, bool)) (string, bool)
	return func(query, version, language string, entity func(string) (platform.RecordTypeInfo, bool)) (string, bool) {
		k := language + "\x00" + query
		fn := keyers[k]
		if fn == nil {
			if keyers == nil {
				keyers = make(map[string]func(string, func(string) (platform.RecordTypeInfo, bool)) (string, bool), 2)
			}
			fn = PublicLiveKeyer(m, query, language)
			keyers[k] = fn
		}
		return fn(version, entity)
	}
}

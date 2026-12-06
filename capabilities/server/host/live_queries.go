package host

import (
	"net/http"
	"platformserver/kernel/transport"
	"platformserver/platform"
	build "platformserver/services/resources/authoring"
)

func (t *Tenant) liveFollow(m platform.Member, mux *http.ServeMux) transport.LiveFollow {
	shared := build.PublicLiveKeys(m)
	return transport.LiveFollow{Mux: mux, State: t.Changes, Version: t.liveVersion, Cache: t.viewCache(),
		SharedKey: func(query, version, language string) (string, bool) {
			if img := t.readImage.Load(); img != nil {
				return shared(query, version, language, img.state.Projection.EntityInfoUnlocked)
			}
			return shared(query, version, language, t.Entity)
		}}
}
func (t *Tenant) liveVersion(query string) string {
	global, meta, seq, owners, ops := t.change.Versions()
	if image := t.readImage.Load(); image != nil {
		return image.state.liveReadVersion(query, global, meta, seq, image.operations, owners, ops, nil)
	}
	t.Lane.Lock()
	defer t.Lane.Unlock()
	return t.liveReadVersion(query, global, meta, seq, seq, owners, ops, func() func() { t.Projection.Lock(); return t.Projection.Unlock })
}
func (t *Tenant) liveReadVersion(query string, global, meta, seq, published int64, owners, ops map[string]int64, lock func() func()) string {
	return transport.LiveVersions{BranchType: build.BranchType, Lock: lock, Generation: t.Projection.Generation, LiveVersion: t.Projection.LiveVersion, Scoped: t.Projection.ReadScoped,
		ComputeOwners: func(ref platform.AssetRef) ([]string, error) { return t.applicationContext().ComputeOwners(ref) },
		ReadOwner: func(name string) string {
			if id := t.owner["read:"+name]; id != "" && t.App(id) != nil {
				return id
			}
			return ""
		}}.Of(query, global, meta, seq, published, owners, ops)
}

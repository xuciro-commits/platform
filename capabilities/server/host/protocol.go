package host

import (
	"context"
	releaseowner "platformserver/services/devops/releases"
	build "platformserver/services/resources/authoring"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
	"platformserver/services/actions"
)

func (t *Tenant) router() actions.Router {
	return actions.Router{Host: t, Bindings: t.bindings, Outbox: &t.outbound, Tenant: t.ID, AssetActive: func(ref platform.AssetRef) bool { return build.StoreProtocolAssetActive(t.Projection, t.ID, ref) }}
}

func (t *Tenant) StageSubmission(c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	return (hostView{t: t}).Submit(c, s, now)
}
func (t *Tenant) ProtocolProvider(protocol string) (string, bool) {
	return t.router().ProtocolProvider(protocol)
}
func (h hostView) IsBoundConnector(protocol, implementation string) bool {
	return h.t.router().IsBoundConnector(protocol, implementation)
}

func (t *Tenant) Invoke(m platform.Member, protocol, action, id string, payload []byte, key string, now time.Time) (*pb.EntityRef, *pb.ChangeRecord, *platform.Error) {
	target, record, err, _ := t.invokeDiagnosed(context.Background(), m, protocol, action, id, payload, key, now)
	return target, record, err
}

func (t *Tenant) invokeDiagnosed(ctx context.Context, m platform.Member, protocol, action, id string, payload []byte, key string, now time.Time) (*pb.EntityRef, *pb.ChangeRecord, *platform.Error, []platform.FieldIssue) {
	sub, refusal := recordRead(t, ctx, func(t *Tenant) (*pb.Submission, *platform.Error) {
		router := t.router()
		sub, ok := router.Submission(m.ID, protocol, action, id, payload, key)
		if !ok {
			return nil, router.Unavailable(protocol)
		}
		return sub, nil
	})
	if refusal != nil {
		return nil, nil, refusal, nil
	}
	record, err, issues := t.submit(ctx, m, sub, now, submitOptions{})
	return sub.GetTarget(), record, err, issues
}

func (t *Tenant) Query(m platform.Member, protocol, read string) (any, *platform.Error) {
	return recordRead(t, context.Background(), func(t *Tenant) (any, *platform.Error) {
		name, err := t.router().ReadName(protocol, read)
		if err != nil {
			return nil, err
		}
		return t.read(m, name)
	})
}

func (t *Tenant) AuthorityOf(dataClass string) string {
	for _, d := range t.Declarations() {
		if d.GetDataClass() == dataClass {
			return d.GetAuthorityId()
		}
	}
	return ""
}

func (t *Tenant) describer() releaseowner.Describer {
	return releaseowner.NewDescriber(t, PublicationResolver())
}

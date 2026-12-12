package host

import (
	"cmp"
	"context"
	"io"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
	"strings"
	"time"
)

func (h hostView) MediaBytes(hash string) ([]byte, error) {
	reader, _, err := h.t.files().Get(context.Background(), h.t.ID+"/"+hash)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(reader)
}
func (h hostView) StoreMedia(hash, contentType string, raw []byte) error {
	return h.t.files().Put(context.Background(), h.t.ID+"/"+hash, raw, contentType)
}
func (h hostView) DocumentRenderBound() bool {
	view := h.t
	if h.decision != nil {
		view = h.decision.routingTenant()
	}
	app, ok := view.router().ProtocolProvider(runtimeprotocol.DocumentRenderProtocol)
	return ok && app == platform.FileApp
}
func (h hostView) PrepareDocumentRender(c platform.Caller, target, title string, now time.Time) (runtimeprotocol.DocumentRenderSnapshot, *platform.Error) {
	store := h.t.Projection
	if h.decision != nil {
		store = h.decision.Records
	}
	lang, renderedBy := cmp.Or(c.Member.Language, h.t.Language(c.Member, nil)), c.ID
	if h.t.IdentityProfile != nil {
		renderedBy = cmp.Or(strings.TrimSpace(h.t.IdentityProfile.MemberDisplayName(c.ID)), c.ID)
	}
	return h.t.objectOwner(store).BuildDocumentRenderSnapshot(c.Member, target, title, renderedBy, func(s string) string { return h.t.i18n.Say(lang, s) }, now)
}
func (h hostView) DeliverRenderedDocument(c platform.Caller, channel, body, target string, att runtimeprotocol.MessageAttachment, now time.Time) *platform.Error {
	_, refusal := h.Submit(h.Caller(c, c.Member, runtimeprotocol.WorkApp), runtimeprotocol.BuildRenderedDocumentPost(h.t.ID, c.ID, channel, body, target, att), now)
	return refusal
}

package objects

import (
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"strings"
	"time"
)

func (t *Owner) InspectObjectCard(m platform.Member, ref string, now time.Time, actionsFn func(typ, id string) []RecordAction) protocol.ObjectCardItem {
	typ, id, ok := strings.Cut(strings.TrimSpace(ref), "/")
	if !ok || typ == "" || id == "" {
		return protocol.ObjectCardItem{Ref: ref, Type: typ, ID: id, Readable: false, Reason: "invalid_reference"}
	}
	base, err := t.readRecordBase(m, typ, id, now)
	if err != nil {
		reason := "unavailable"
		if err.Code == pb.ErrorCode_ERROR_CODE_POLICY_DENIED || err.Code == pb.ErrorCode_ERROR_CODE_NOT_FOUND {
			reason = "forbidden_or_missing"
		}
		return protocol.ObjectCardItem{Ref: ref, Type: typ, ID: id, Readable: false, Reason: reason}
	}
	refs, _ := t.referenceNames(m, typ, []any{base.view.Record}, now)
	hdr := base.row.Value.Field(0).Interface().(platform.Record)
	card := protocol.ObjectCardItem{
		Ref: ref, Type: typ, ID: id, Readable: true, Archived: hdr.Archived, Revision: int(hdr.Revision),
		Values: base.view.Values, Refs: refs, Restricted: base.view.Restricted,
	}
	if actionsFn != nil {
		raw := actionsFn(typ, id)
		card.Actions = make([]protocol.ObjectCardAction, 0, len(raw))
		for _, a := range raw {
			card.Actions = append(card.Actions, protocol.ObjectCardAction{Schema: a.Schema, Allowed: a.Allowed, Reason: a.Reason, Inputs: a.Inputs})
		}
	}
	return card
}

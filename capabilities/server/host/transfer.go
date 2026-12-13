package host

import (
	"context"
	"platformserver/kernel"
	"platformserver/kernel/protocol"
	"platformserver/services/objects"
	controlowner "platformserver/services/security/control"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

func (t *Tenant) Import(m platform.Member, typ string, data []byte, preview bool, now time.Time) ([]protocol.ImportRow, *platform.Error) {
	if err := t.Admits(m); err != nil {
		return nil, err
	}
	t.Projection.Lock()
	et := t.Projection.Type(typ)
	t.Projection.Unlock()
	if et == nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	view, _ := objects.ViewOf(m, et)
	currency := t.setting(t.automation(controlowner.PlatformApp, false), controlowner.SettingCurrency)
	parsed, err := recordRead(t, context.Background(), func(t *Tenant) (objects.ImportFile, *platform.Error) {
		return objects.ParseImport(view.Info(), data, currency, t.objectOwner(t.Projection).Referrer(m, now, t.i18n.Translations), t.i18n.Translations)
	})
	if err != nil {
		return nil, err
	}
	info := view.Info()
	if !preview {
		rows, err := t.importBatches(m, info, parsed.Groups(128), now)
		if len(rows) > 0 {
			t.notifySoftQuota(now)
		}
		return rows, err
	}
	return parsed.Preview(func(group objects.ImportGroup) ([]protocol.ImportRow, *platform.Error) {
		return recordRead(t, context.Background(), func(t *Tenant) ([]protocol.ImportRow, *platform.Error) {
			if err := t.Projection.Current().PrefetchSubmissions(info.App, typ, group.IDs, group.Keys); err != nil {
				return nil, kernel.CommitRefusal(err)
			}
			return t.importRows(m, info, group.ImportFile, now, func(s *pb.Submission) (*pb.ChangeRecord, *platform.Error, []platform.FieldIssue) {
				app := t.App(t.owner["action:"+s.GetSchema().GetName()])
				if app == nil {
					return nil, unknown(), nil
				}
				draft := t.newStagedDecision()
				draft.ProbeOnly = true
				_, refusal := decideAcceptedAs(app, draft, m, s, now, false)
				return nil, refusal, t.readableFieldIssues(m, draft.InputIssues[refusal], now)
			}), nil
		})
	})
}

func (t *Tenant) importRows(m platform.Member, info platform.RecordTypeInfo, parsed objects.ImportFile, now time.Time, submit func(*pb.Submission) (*pb.ChangeRecord, *platform.Error, []platform.FieldIssue)) []protocol.ImportRow {
	return objects.Importer{Tenant: t.ID, Member: m.ID, Submit: submit, Owner: t.App(info.App), Readable: func(id string) bool { return t.readable(m, info.Type+"/"+id, now) }}.Rows(info, parsed)
}

func (t *Tenant) exportRead(m platform.Member, typ string, q platform.Query, now time.Time) ([]byte, *platform.Error) {
	return t.objectOwner(t.Projection).ExportRead(m, typ, q, now)
}

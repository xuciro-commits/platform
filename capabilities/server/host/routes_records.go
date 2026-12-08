package host

import (
	"encoding/json"
	"io"
	"net/http"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	transport "platformserver/kernel/transport"
	"platformserver/platform"
	"platformserver/services/actions"
	pageowner "platformserver/services/apps/pages"
	automation "platformserver/services/automate/runtime"
	"platformserver/services/data/blobs"
	"platformserver/services/objects"
	build "platformserver/services/resources/authoring"
	enterprisemodel "platformserver/services/security/organization"
	"reflect"
)

func (h *Host) routesRecords(rt *routes) {
	rt.recordRead(transport.Route{Pattern: "POST /v1/page-model/read", Summary: "Read a published model binding or builder preview through the original record and rule owners", Body: pageowner.PageModelRead{}, Answer: pageowner.PageModelResult{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		request, ok := transport.DecodeOne[pageowner.PageModelRead](w, r, 1<<20)
		if !ok {
			Reply(w, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A model read needs one bounded request"))
			return
		}
		value, err := t.pageModels().Read(m, *request, h.Now())
		if err != nil {
			Reply(w, nil, err)
			return
		}
		owner := platform.OwnerOfType(value.Object)
		WriteJSON(w, http.StatusOK, struct {
			pageowner.PageModelResult
			Fields any `json:"fields"`
		}{value, t.i18n.TranslateInApp(value.Fields, owner, t.Language(m, r))})
	})
	rt.recordRead(transport.Route{Pattern: "GET /v1/page-model/rules", Summary: "List original action criteria available to the builder model inspector", Answer: []pageowner.PageModelRule{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) ([]pageowner.PageModelRule, *platform.Error) {
		c := platform.NewCaller(runtime{t: t}, m, "build", false, false)
		if err := authorizationRefusal(t.authorizeNative(c, "GET /v1/page-model/rules", "read", []string{"builder"}, true)); err != nil {
			return nil, err
		}
		return pageowner.ModelRules(t.definitions, t.modelCriteria), nil
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/record-sets/{type}/{id}/{name}", Summary: "Read a bounded declared collection; inverse collections include visible totals", Answer: objects.RecordSetResult{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (objects.RecordSetResult, *platform.Error) {
		info, ok := t.Entity(r.PathValue("type"))
		if !ok {
			return objects.RecordSetResult{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_NOT_FOUND, "Collection object is unavailable")
		}
		return t.objectOwner(t.Projection).RecordSetPage(m, info, r.PathValue("id"), r.PathValue("name"), h.Now())
	}))
	rt.recordRead(transport.Route{Pattern: "POST /v1/relation-migrations/preview", Summary: "Preview an explicit migration of historical links into their endpoint owner's records", Body: platform.AssetBinding{}, Answer: protocol.RelationMigrationPlan{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		var binding platform.AssetBinding
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&binding) != nil {
			Reply(w, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Invalid relationship binding"))
			return
		}
		plan, err := t.relationMigrationPlan(t.Projection, platform.NewCaller(runtime{t: t}, m, binding.Ref.App, false, false), binding, h.Now())
		transport.Answer(w, plan, err)
	})
	rt.handle(transport.Route{Pattern: "POST /v1/files", Summary: "Upload a file's bytes (the body; query name; Content-Type); answers its SHA-256 to attach with files.file.attach", Query: []transport.Param{{Name: "name", Description: "The file's name"}}, Body: []byte{}, Answer: Upload{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		up, status, err := t.Upload(m, r.URL.Query().Get("name"), r.Header.Get("Content-Type"), r.Body, h.Now())
		if err != nil {
			http.Error(w, err.Error(), status)
			return
		}
		WriteJSON(w, http.StatusOK, up)
	})
	rt.recordRead(transport.Route{Pattern: "GET /v1/files/{id}", Summary: "Download a file attached to a record the caller may read"}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		if view, refusal := t.recordOf(m, platform.FileType, r.PathValue("id"), h.Now()); refusal == nil {
			f := view.Record.(platform.File)
			t.downloadBytes(w, f.Hash, f.Name, f.ContentType)
		} else if att, err := t.authedMessages(m, h.Now()).AttachmentRead(r.PathValue("id")); err == nil && att.Hash != "" {
			t.downloadBytes(w, att.Hash, att.Name, att.Mime)
		} else {
			Reply(w, nil, refusal)
		}
	})
	rt.handle(transport.Route{Pattern: "POST /v1/avatars", Summary: "Upload an avatar image (AVIF, WebP, PNG or JPEG, max 2 MiB); transcodes to 256x256 AVIF when supported and stores in tenant object storage", Body: []byte{}, Answer: blobs.AvatarUpload{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (blobs.AvatarUpload, *platform.Error) {
		return blobs.UploadAvatar(t.Admits(m), t.files(), t.ID, r.Body)
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/avatars/{hash}", Summary: "Download a stored avatar image from tenant object storage"}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		if err := blobs.DownloadAvatar(w, t.Admits(m), t.files(), t.ID, r.PathValue("hash"), transport.OutsideLane); err != nil {
			Reply(w, nil, err)
		}
	})
	rt.recordRead(transport.Route{Pattern: "GET /v1/media-sets/{id}/items/{hash}", Summary: "Download an item from a readable media set or retained version", Query: []transport.Param{{Name: "version", Description: "A retained version; latest when omitted"}}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		t.downloadMediaItem(w, r, m, h.Now())
	})
	rt.recordRead(transport.Route{Pattern: "GET /v1/chain/{type}/{id}", Summary: "The chain an agent run or a flow instance belongs to: its record, flows, runs and the effects they caused", Answer: automation.Chain{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (automation.Chain, *platform.Error) {
		return t.chainRead(m, r.PathValue("type")+"/"+r.PathValue("id"), h.Now())
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/import/{type}/sheet", Summary: "Read an uploaded CSV file or Excel workbook's first sheet as column names and rows of text, to map onto the type's fields before importing", Body: []byte{}, Answer: protocol.ImportSheet{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (protocol.ImportSheet, *platform.Error) {
		return objects.ReadSheet(r.Body)
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/import/{type}", Summary: "Import records from CSV: a header of field names, with an optional id column; a row without an id is created, numbered when the type declares naming; each row is the type's generated create or edit as the caller", Query: []transport.Param{{Name: "preview", Description: "true: check each row and apply none"}}, Body: []byte{}, Answer: []protocol.ImportRow{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) ([]protocol.ImportRow, *platform.Error) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, (16<<20)+1))
		rows, err := t.Import(m, r.PathValue("type"), body, r.URL.Query().Get("preview") == "true", h.Now())
		objects.LocalizeImportRows(rows, func(issues []platform.FieldIssue) []platform.FieldIssue {
			return t.localizedFieldIssues(m, issues, t.Language(m, r))
		})
		return rows, err
	}))
	exportCSV := func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant, q platform.Query) {
		out, err := t.exportRead(m, r.PathValue("type"), q, h.Now())
		if err != nil {
			Reply(w, nil, err)
			return
		}
		transport.WriteCSV(w, r.PathValue("type"), out)
	}
	rt.recordRead(transport.Route{Pattern: "GET /v1/export/{type}", Summary: "The records a list shows the caller, as CSV", Query: []transport.Param{{Name: "domain", Description: "Filters in the prefix form"}, {Name: "search", Description: "Words to find"}, {Name: "sort", Description: "Fields, comma-separated"}, {Name: "archived", Description: "true: archived records too"}}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		exportCSV(w, r, m, t, objects.QueryFromValues(r.URL.Query()))
	})
	rt.recordRead(transport.Route{Pattern: "POST /v1/export/{type}", Summary: "Export the caller's complete authorized record query as CSV, including sets, relations and business time", Body: platform.Query{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		q, ok := transport.DecodeOne[platform.Query](w, r, platform.QuerySetMaxBytes)
		if !ok || q.Limit < 0 || q.Offset < 0 {
			Reply(w, nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT})
			return
		}
		exportCSV(w, r, m, t, *q)
	})
	rt.recordRead(transport.Route{Pattern: "GET /v1/records/{type}", Summary: "A page of an entity type's records within the caller's scope", Answer: RecordPage{}, Query: []transport.Param{{Name: "domain", Description: "Filters in the prefix form, JSON: [[\"stage\",\"=\",\"open\"]]"}, {Name: "search", Description: "Words to find"}, {Name: "sort", Description: "Fields, comma-separated; -field for descending"}, {Name: "offset", Description: "Records to skip"}, {Name: "limit", Description: "Records in the page"}, {Name: "archived", Description: "true: archived records too"}, {Name: "actions", Description: "1: include the caller’s record actions by ID"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (RecordPage, *platform.Error) {
		page, err := t.objectOwner(t.Projection).Records(m, r.PathValue("type"), objects.PagedQueryFromValues(r.URL.Query()), h.Now())
		if err == nil && r.PathValue("type") == build.ObjectType {
			page, err = objects.DraftPage(page, func(record any) (any, *platform.Error) { return t.objectDraftRecord(m, record) })
		}
		if info, ok := t.Entity(r.PathValue("type")); err == nil && ok && r.URL.Query().Get("actions") == "1" {
			page.Actions = actions.RecordPageActions(t.App(info.App), t.objectCaller(m, info.App), info.Type, page.Records, h.Now(), t.Entity, func(reason string) string { return t.i18n.Say(t.Language(m, r), reason) })
		}
		return page, err
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/enterprise-usage", Summary: "Uses preventing removal or closure of an enterprise element", Answer: enterprisemodel.EnterpriseUsage{}, Query: []transport.Param{{Name: "element", Description: "The enterprise element"}, {Name: "until", Description: "Proposed closure day"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (enterprisemodel.EnterpriseUsage, *platform.Error) {
		return t.enterpriseUsageRead(m, r.URL.Query().Get("element"), r.URL.Query().Get("until"), h.Now())
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/enterprise-references", Summary: "Records that name an enterprise element, at any nesting depth, by entity type and page", Answer: []records.EnterpriseReferenceGroup{}, Query: []transport.Param{{Name: "element", Description: "The element's id"}, {Name: "offset", Description: "Records to skip, by column"}, {Name: "limit", Description: "Records per column (default 50, at most 200)"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) ([]records.EnterpriseReferenceGroup, *platform.Error) {
		offset, limit := transport.PageBounds(r, 0, 50)
		if offset < 0 || limit < 0 {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "offset and limit are numbers")
		}
		return t.enterpriseReferencesRead(m, r.URL.Query().Get("element"), offset, limit, h.Now())
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/enterprise-query", Summary: "Elements of the enterprise model by stereotype, kind, words and day: the typed read", Answer: platform.EnterpriseQueryResult{}, Query: []transport.Param{{Name: "stereotype", Description: "UAF stereotypes, comma-separated; empty: all"}, {Name: "kind", Description: "Exact kind within the stereotype, e.g. line, workshop"}, {Name: "q", Description: "Words to find in id, name, short name or kind"}, {Name: "alive", Description: "\"all\" takes closed and future elements too; a YYYY-MM-DD day reads that day; empty: today"}, {Name: "limit", Description: "Elements to return (default 200, at most 1000)"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (platform.EnterpriseQueryResult, *platform.Error) {
		if err := t.Admits(m); err != nil {
			return platform.EnterpriseQueryResult{}, err
		}
		model, _ := t.App(enterprisemodel.ID).(platform.EnterpriseQueries)
		return enterprisemodel.QueryRead(model, r.URL.Query(), h.Now())
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/enterprise-resolve", Summary: "Named elements by id: stored references read back, closed elements included and marked", Answer: platform.EnterpriseQueryResult{}, Query: []transport.Param{{Name: "ids", Description: "Element ids, comma-separated (at most 100)"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (platform.EnterpriseQueryResult, *platform.Error) {
		if err := t.Admits(m); err != nil {
			return platform.EnterpriseQueryResult{}, err
		}
		model, _ := t.App(enterprisemodel.ID).(platform.EnterpriseQueries)
		return enterprisemodel.ResolveRead(model, r.URL.Query(), h.Now())
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/context/{type}/{id}", Summary: "A record with its history, references, links, flows and tasks: the context graph", Answer: objects.ContextView{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (objects.ContextView, *platform.Error) {
		return t.contextRead(&m, r.PathValue("type"), r.PathValue("id"), h.Now())
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/search", Summary: "Records of every type the caller may read, by words and by the types' names", Answer: []build.Hit{}, Query: []transport.Param{{Name: "q", Description: "What to find"}}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		WriteJSON(w, http.StatusOK, t.searchRead(&m, r.URL.Query().Get("q"), h.Now()))
	})
	rt.handle(transport.Route{Pattern: "GET /v1/knowledge", Summary: "Passages of the knowledge the caller may read, best first", Answer: []protocol.Passage{}, Query: []transport.Param{{Name: "q", Description: "What to find"}}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		WriteJSON(w, http.StatusOK, t.Knowledge(&m, "", r.URL.Query().Get("q"), 8, h.Now()))
	})
	rt.recordRead(transport.Route{Pattern: "GET /v1/transcripts", Summary: "Model calls in full, for administrators of the agent or AI app who may also read what the run read (#130)", Answer: []Transcript{}, Query: []transport.Param{{Name: "run", Description: "An agent run"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) ([]Transcript, *platform.Error) {
		return t.TranscriptsFor(m, r.URL.Query().Get("run"), 50, h.Now())
	}))
	h.objectSetRoutes(rt)
	rt.recordRead(transport.Route{Pattern: "GET /v1/records/{type}/{id}/provenance", Summary: "Visible field sources for an accepted record", Answer: objects.RecordProvenance{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (objects.RecordProvenance, *platform.Error) {
		return t.objectOwner(t.Projection).RecordProvenance(m, r.PathValue("type"), r.PathValue("id"), h.Now())
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/records/{type}/{id}/sections/{section}", Summary: "One independently authorized object view section: links, activity, files, work, history or comments", Answer: objects.RecordSectionView{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (objects.RecordSectionView, *platform.Error) {
		view, err := t.objectOwner(t.Projection).RecordSection(m, r.PathValue("type"), r.PathValue("id"), r.PathValue("section"), h.Now())
		objects.LocalizeSection(&view, t.Language(m, r), t.i18n.Say, t.i18n.TranslateMessages)
		return view, err
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/records/{type}/{id}", Summary: "One authorized record; its object view sections are read independently", Answer: objects.RecordView{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (objects.RecordView, *platform.Error) {
		now, lang := h.Now(), t.Language(m, r)
		view, err := t.recordOf(m, r.PathValue("type"), r.PathValue("id"), now)
		if err == nil && r.PathValue("type") == build.ObjectType {
			err = objects.DraftView(&view, func(record any) (any, *platform.Error) { return t.objectDraftRecord(m, record) })
		}
		if info, ok := t.Entity(r.PathValue("type")); err == nil && ok {
			say := func(reason string) string { return t.i18n.Say(lang, reason) }
			view.Actions, view.Deliveries = actions.RecordActions(t.App(info.App), t.objectCaller(m, info.App), info.Type, r.PathValue("id"), now, t.Entity, say, t.DataOwner().Matched), objects.LocalizeDeliveries(view.Deliveries, say)
		}
		return view, err
	}))
}
func (t *Tenant) objectDraftRecord(m platform.Member, record any) (any, *platform.Error) {
	m = t.authorizationMember(m)
	reader, _ := t.App(build.ID).(build.ConstructionDraftReader)
	return build.MaskDraftObject(record, m, reader, func(canonical any) any {
		t.Projection.Lock()
		et := t.Projection.Type(build.ObjectType)
		t.Projection.Unlock()
		_, hidden := objects.ViewOf(m, et)
		return records.Mask(et.Info(), reflect.ValueOf(canonical), hidden)
	})
}

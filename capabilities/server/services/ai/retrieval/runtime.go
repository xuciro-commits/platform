package retrieval

import (
	"context"
	"io"
	"platformserver/kernel/protocol"
	knowledgesources "platformserver/services/ai/sources"
	"reflect"
	"time"

	"platformserver/kernel/records"
	"platformserver/platform"
)

const (
	EmbeddingActiveSpace = "knowledge/embedding-active-space"
)

type Runtime struct {
	Tenant      string
	Available   bool
	AI          bool
	Index       *Index
	Documents   platform.Caller
	Files       func() (platform.Caller, bool)
	Projection  *records.Store
	SyncStore   *records.Store
	Page        func(string, int) ([]any, int, *platform.Error)
	FilesStore  platform.FileStore
	Store       VectorStore
	Read        func(func(Runtime) *platform.Error) *platform.Error
	Current     func() bool
	Host        func() platform.Member
	Readable    func(platform.Member, string, time.Time) bool
	Setting     func(string) string
	ActiveSpace func() string
	Model       func(string) (platform.AIModel, platform.AIProvider, *platform.Error)
	Resolve     func(string) (platform.AIProvider, *platform.Error)
	Stage       func(platform.AIModelBinding, platform.AIProvider) *platform.Error
	EmbedModel  func(string, platform.AIModel, platform.AIProvider, []string) ([][]float32, error)
	Stopped     func() bool
	Changed     func()
}

func (r Runtime) Corpus() Corpus {
	c := Corpus{Documents: r.Documents, Index: r.Index, Types: r.types, Page: r.Page, Row: r.row, Blob: r.blob}
	if files, ok := r.Files(); ok {
		c.Files = &files
	}
	return c
}

func (r Runtime) types() []platform.RecordTypeInfo {
	r.Projection.Lock()
	defer r.Projection.Unlock()
	var out []platform.RecordTypeInfo
	for _, et := range r.Projection.Types() {
		out = append(out, et.Info())
	}
	return out
}

func (r Runtime) row(typ, id string) (platform.RecordTypeInfo, reflect.Value, bool) {
	r.Projection.Lock()
	defer r.Projection.Unlock()
	et := r.Projection.Type(typ)
	if et == nil || et.Rows().Get(id) == nil {
		return platform.RecordTypeInfo{}, reflect.Value{}, false
	}
	return et.Info(), et.Rows().Get(id).Value, true
}

func (r Runtime) blob(hash string) (string, bool) {
	body, _, err := r.FilesStore.Get(context.Background(), r.Tenant+"/"+hash)
	if err != nil {
		return "", false
	}
	raw, _ := io.ReadAll(io.LimitReader(body, 1<<20))
	body.Close()
	return string(raw), true
}

func (r Runtime) SourceReadable(store *records.Store, m platform.Member, id, field string) bool {
	if m.Tenant != r.Tenant || field != "" && field != "title" && field != "text" {
		return false
	}
	et := store.Type(protocol.KnowledgeDocumentType)
	if et == nil || et.Rows().Get(id) == nil {
		return false
	}
	switch d := et.Rows().Get(id).Value.Interface().(type) {
	case knowledgesources.Document:
		return !d.Archived && AppsReadable(d.Apps, &m, "")
	default:
		return false
	}
}

func (r Runtime) Embed(name string, input []string, now time.Time) ([][]float32, error) {
	return Embedder{
		Model: func() (platform.AIModel, platform.AIProvider, *platform.Error) {
			return r.Model(name)
		},
		Stage: r.Stage,
		Embed: func(model platform.AIModel, pv platform.AIProvider, input []string) ([][]float32, error) {
			return r.EmbedModel(name, model, pv, input)
		},
	}.Vectors(name, input)
}

func (r Runtime) NeedsRebuild(name string) bool {
	space := r.ActiveSpace()
	return name != "" && space != "" && space != r.VectorSpace(name)
}

func (r Runtime) VectorSpace(name string) string {
	if !r.AI {
		return name
	}
	return VectorSpace(name, r.Model)
}

func isPublicWebChatCaller(reader *platform.Member) bool {
	if reader == nil {
		return false
	}
	ai := protocol.ReadAICaller(*reader)
	return ai != nil && len(ai.Channel) >= 4 && ai.Channel[:4] == "WEB-"
}

func (r Runtime) portalArticlePublic(id string) bool {
	_, v, ok := r.row(protocol.PortalArticleType, id)
	if !ok || !v.IsValid() {
		return false
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return false
		}
		v = v.Elem()
	}
	rec := v.FieldByName("Record")
	if !rec.IsValid() {
		return false
	}
	if arch := rec.FieldByName("Archived"); !arch.IsValid() || arch.Bool() {
		return false
	}
	st := v.FieldByName("State")
	vis := v.FieldByName("Visibility")
	return st.IsValid() && st.String() == "active" && vis.IsValid() && vis.String() == "public"
}

func (r Runtime) ScopeReadable(reader *platform.Member, scope string, at time.Time) bool {
	const prefix = protocol.PortalArticleType + "/"
	if len(scope) > len(prefix) && scope[:len(prefix)] == prefix && isPublicWebChatCaller(reader) {
		return r.portalArticlePublic(scope[len(prefix):])
	}
	if reader == nil {
		return r.Readable(r.Host(), scope, at)
	}
	return r.Readable(*reader, scope, at)
}

func (r Runtime) PassageReadable(document, scope string, apps []string, reader *platform.Member, app string, now time.Time) bool {
	if scope == "" {
		return DocumentReadable(r.row, document, reader, app)
	}
	return r.ScopeReadable(reader, scope, now)
}

func (r Runtime) Context() Context {
	return Context{Tenant: r.Tenant, Store: r.Store, Sync: r.Sync,
		Read: func(read func(Context)) {
			r.Read(func(current Runtime) *platform.Error {
				read(current.Context())
				return nil
			})
		},
		Visible:       r.PassageReadable,
		ScopeReadable: r.ScopeReadable,
		Active:        func() string { return r.Setting(protocol.SettingKnowledgeEmbeddingModel) },
		Preparing:     func() string { return r.Setting(protocol.SettingKnowledgeEmbeddingNext) },
		NeedsRebuild:  r.NeedsRebuild,
		Space:         r.VectorSpace,
		Embed:         r.Embed,
		Stopped:       r.Stopped,
		Changed:       r.Changed,
	}
}

func (r Runtime) Sync() {
	r.Index.Sync(Changes{
		Take: func() (map[string]bool, bool) {
			r.SyncStore.Lock()
			defer r.SyncStore.Unlock()
			if !r.Current() {
				return nil, false
			}
			changed := map[string]bool{}
			for ref, marked := range r.SyncStore.TakeDirty().All() {
				changed[ref] = marked
			}
			return changed, true
		},
		Restore: func(changed map[string]bool) {
			r.SyncStore.Lock()
			defer r.SyncStore.Unlock()
			for ref := range changed {
				r.SyncStore.MarkDirty(ref)
			}
		},
		Corpus: func(changed map[string]bool, walked bool) ([]Source, *platform.Error) {
			var out []Source
			refusal := r.Read(func(current Runtime) *platform.Error {
				if walked {
					out = current.Corpus().Changed(changed)
				} else {
					out = current.Corpus().All()
				}
				return nil
			})
			return out, refusal
		},
	}.Load)
}

func (r Runtime) Knowledge(reader *platform.Member, app, q string, limit int, at time.Time) []protocol.Passage {
	if !r.Available {
		return []protocol.Passage{}
	}
	return r.Index.Search(r.Context(), reader, app, q, limit, at)
}

func (r Runtime) PublicKnowledge(q string, limit int, at time.Time, allowed func(scope string) bool) []protocol.Passage {
	if !r.Available || allowed == nil {
		return []protocol.Passage{}
	}
	pubVisible := func(_, scope string, _ []string, _ *platform.Member, _ string, _ time.Time) bool {
		return scope != "" && allowed(scope)
	}
	pubScope := func(_ *platform.Member, scope string, _ time.Time) bool {
		return scope != "" && allowed(scope)
	}
	apply := func(c Context) Context {
		c.PublicScope = true
		c.PublicAllowed = allowed
		c.Visible = pubVisible
		c.ScopeReadable = pubScope
		return c
	}
	ctx := apply(r.Context())
	ctx.Read = func(read func(Context)) {
		r.Read(func(current Runtime) *platform.Error {
			read(apply(current.Context()))
			return nil
		})
	}
	return r.Index.Search(ctx, nil, "", q, limit, at)
}

func (r Runtime) EmbedAll(at time.Time) {
	if !r.Available || !r.AI {
		return
	}
	r.Index.Embed(r.Context(), at)
}

func (r Runtime) Status() protocol.KnowledgeIndexStatus {
	r.Sync()
	return r.Index.Status(r.Context())
}

func (r Runtime) CheckSetting(id, value string) *platform.Error {
	return EmbeddingSetting{
		Resolve: func(value string) (platform.AIProvider, *platform.Error) {
			return r.Resolve(value)
		},
		Status: r.Status,
	}.Check(id, value)
}

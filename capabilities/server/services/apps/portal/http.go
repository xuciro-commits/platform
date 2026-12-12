package portal

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"net/url"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
	"strings"
	"time"
)

const inquiryMaxBytes = 32 << 10

type TenantAccess struct {
	TenantID      string
	RecordsGen    uint64
	DefsGen       uint64
	Store         *records.Store
	Files         platform.FileStore
	Search        func(q string, limit int, allowed func(scope string) bool) []protocol.Passage
	SubmitInquiry func(ctx context.Context, idempotencyKey string, input protocol.PublicPortalInquiryInput) (protocol.PublicPortalInquiryAnswer, *platform.Error)
}

type Deps struct {
	Cache     *Cache
	Resolve   func(w http.ResponseWriter, r *http.Request) (TenantAccess, string, bool)
	ReplyErr  func(http.ResponseWriter, *platform.Error)
	WriteJSON func(http.ResponseWriter, int, any)
}

func RegisterRoutes(
	public func(pattern, summary string, body, answer any, fn http.HandlerFunc),
	deps Deps,
) {
	if deps.Cache == nil {
		deps.Cache = NewCache()
	}
	compiledFor := func(w http.ResponseWriter, r *http.Request) (TenantAccess, *Compiled, bool) {
		ta, lang, ok := deps.Resolve(w, r)
		if !ok {
			return TenantAccess{}, nil, false
		}
		return ta, deps.Cache.GetOrBuild(ta.TenantID, ta.RecordsGen, ta.DefsGen, lang, ta.Store), true
	}

	public("GET /v1/public/portal/site", "Read the active public portal site navigation and settings", nil, protocol.PublicPortalSiteView{}, func(w http.ResponseWriter, r *http.Request) {
		_, c, ok := compiledFor(w, r)
		if !ok {
			return
		}
		if !c.Active {
			deps.ReplyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Public portal is not active"})
			return
		}
		deps.WriteJSON(w, http.StatusOK, c.Site)
	})

	public("GET /v1/public/portal/pages/{slug}", "Read one active public portal page and its ordered sections", nil, protocol.PublicPortalPageView{}, func(w http.ResponseWriter, r *http.Request) {
		_, c, ok := compiledFor(w, r)
		if !ok {
			return
		}
		slug := strings.TrimSpace(r.PathValue("slug"))
		if slug == "" || slug == "default" {
			slug = c.Site.DefaultPage
		}
		pg, found := c.Pages[slug]
		if !c.Active || !found {
			deps.ReplyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Public page not found"})
			return
		}
		deps.WriteJSON(w, http.StatusOK, pg)
	})

	public("GET /v1/public/portal/docs", "Read active public documentation spaces and article trees", nil, protocol.PublicPortalDocsIndexView{}, func(w http.ResponseWriter, r *http.Request) {
		_, c, ok := compiledFor(w, r)
		if !ok {
			return
		}
		if !c.Active {
			deps.ReplyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Public documentation is not active"})
			return
		}
		deps.WriteJSON(w, http.StatusOK, c.DocsIndex)
	})

	public("GET /v1/public/portal/docs/{space}/{slug}", "Read one active public documentation article", nil, protocol.PublicPortalArticleView{}, func(w http.ResponseWriter, r *http.Request) {
		_, c, ok := compiledFor(w, r)
		if !ok {
			return
		}
		art, found := c.Articles[strings.TrimSpace(r.PathValue("space"))+"/"+strings.TrimSpace(r.PathValue("slug"))]
		if !c.Active || !found {
			deps.ReplyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Public article not found"})
			return
		}
		deps.WriteJSON(w, http.StatusOK, art)
	})

	public("GET /v1/public/portal/search", "Search active public portal pages and public knowledge articles", nil, protocol.PublicPortalSearchAnswer{}, func(w http.ResponseWriter, r *http.Request) {
		ta, c, ok := compiledFor(w, r)
		if !ok {
			return
		}
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		ans := protocol.PublicPortalSearchAnswer{Query: q, Hits: []protocol.PublicPortalSearchHit{}}
		if !c.Active || q == "" {
			deps.WriteJSON(w, http.StatusOK, ans)
			return
		}
		seen := map[string]bool{}
		if ta.Search != nil {
			for _, p := range ta.Search(q, 12, c.PublicArticleAllowed) {
				scope, _, _ := strings.Cut(p.Document, "#")
				art, found := c.PublicScopes[scope]
				if !found || seen[art.ID] {
					continue
				}
				seen[art.ID] = true
				ans.Hits = append(ans.Hits, protocol.PublicPortalSearchHit{
					Kind:      "article",
					Document:  scope,
					Title:     art.Title,
					Summary:   art.Summary,
					Snippet:   p.Text,
					Href:      "/docs/" + art.SpaceSlug + "/" + art.Slug,
					SpaceSlug: art.SpaceSlug,
					Score:     p.Score,
				})
			}
		}
		lower := strings.ToLower(q)
		for _, slug := range c.PageOrder {
			pg := c.Pages[slug]
			if strings.Contains(strings.ToLower(pg.Title+" "+pg.Summary), lower) {
				ans.Hits = append(ans.Hits, protocol.PublicPortalSearchHit{
					Kind:     "page",
					Document: protocol.PortalPageType + "/" + pg.PageID,
					Title:    pg.Title,
					Summary:  pg.Summary,
					Href:     pg.CanonicalPath,
					Score:    0.5,
				})
			}
		}
		deps.WriteJSON(w, http.StatusOK, ans)
	})

	public("GET /v1/public/portal/media/{hash}", "Serve a media asset referenced by an active public portal record", nil, nil, func(w http.ResponseWriter, r *http.Request) {
		ta, c, ok := compiledFor(w, r)
		if !ok {
			return
		}
		hash := strings.TrimSpace(r.PathValue("hash"))
		entry, allowed := c.Media[hash]
		if !c.Active || !allowed || ta.Files == nil {
			deps.ReplyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Media asset not found"})
			return
		}
		body, size, err := ta.Files.Get(r.Context(), ta.TenantID+"/"+hash)
		if err != nil || body == nil {
			deps.ReplyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Media asset not found"})
			return
		}
		defer body.Close()
		kind := entry.Mime
		if _, _, perr := mime.ParseMediaType(kind); perr != nil || kind == "" {
			kind = "application/octet-stream"
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Content-Length", fmt.Sprint(size))
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		if entry.Name != "" && strings.HasPrefix(kind, "application/pdf") {
			w.Header().Set("Content-Disposition", "inline; filename*=UTF-8''"+url.PathEscape(strings.ReplaceAll(entry.Name, "\"", "")))
		}
		_, _ = io.Copy(w, body)
	})

	public("POST /v1/public/portal/inquiries", "Submit a public portal inquiry through the unique acceptance path", protocol.PublicPortalInquiryInput{}, protocol.PublicPortalInquiryAnswer{}, func(w http.ResponseWriter, r *http.Request) {
		ta, c, ok := compiledFor(w, r)
		if !ok {
			return
		}
		if !c.Active || ta.SubmitInquiry == nil {
			deps.ReplyErr(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Public inquiry intake is unavailable"})
			return
		}
		var in protocol.PublicPortalInquiryInput
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, inquiryMaxBytes))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			deps.ReplyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Invalid inquiry payload"))
			return
		}
		if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Email) == "" || !strings.Contains(in.Email, "@") {
			deps.ReplyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Name and valid email are required"))
			return
		}
		idem := cmp.Or(strings.TrimSpace(r.Header.Get("Idempotency-Key")), fmt.Sprintf("portal-inq:%s:%d", strings.ToLower(strings.TrimSpace(in.Email)), time.Now().UTC().UnixNano()))
		ans, refusal := ta.SubmitInquiry(r.Context(), idem, in)
		if refusal != nil {
			deps.ReplyErr(w, refusal)
			return
		}
		deps.WriteJSON(w, http.StatusOK, ans)
	})

	public("GET /sitemap.xml", "XML sitemap generated from active public portal pages and documentation", nil, nil, func(w http.ResponseWriter, r *http.Request) {
		_, c, ok := compiledFor(w, r)
		if !ok {
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=60")
		_, _ = w.Write(c.BuildSitemapXML(requestOrigin(r)))
	})

	public("GET /llms.txt", "Machine-readable public portal and documentation index for LLM crawlers", nil, nil, func(w http.ResponseWriter, r *http.Request) {
		_, c, ok := compiledFor(w, r)
		if !ok {
			return
		}
		if !c.Active {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=60")
		_, _ = io.WriteString(w, c.BuildLLMsTxt(requestOrigin(r)))
	})

	serveMarkdown := func(w http.ResponseWriter, r *http.Request, space, rawSlug string) {
		_, c, ok := compiledFor(w, r)
		if !ok {
			return
		}
		md, found := c.BuildArticleMarkdown(strings.TrimSpace(space), strings.TrimSuffix(strings.TrimSpace(rawSlug), ".md"))
		if !found {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=60")
		_, _ = io.WriteString(w, md)
	}

	public("GET /v1/public/portal/markdown/{space}/{slug}", "Raw Markdown view of one active public documentation article", nil, nil, func(w http.ResponseWriter, r *http.Request) {
		serveMarkdown(w, r, r.PathValue("space"), r.PathValue("slug"))
	})
}

func ServeDocsMarkdown(cache *Cache, resolve func(http.ResponseWriter, *http.Request) (TenantAccess, string, bool), w http.ResponseWriter, r *http.Request) bool {
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || !strings.HasPrefix(r.URL.Path, "/docs/") || !strings.HasSuffix(r.URL.Path, ".md") {
		return false
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/docs/"), "/"), "/")
	if len(parts) != 2 {
		return false
	}
	ta, lang, ok := resolve(w, r)
	if !ok {
		return true
	}
	c := cache.GetOrBuild(ta.TenantID, ta.RecordsGen, ta.DefsGen, lang, ta.Store)
	md, found := c.BuildArticleMarkdown(parts[0], strings.TrimSuffix(parts[1], ".md"))
	if !found {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60")
	if r.Method == http.MethodGet {
		_, _ = io.WriteString(w, md)
	}
	return true
}

func Wire(
	public func(pattern, summary string, body, answer any, fn http.HandlerFunc),
	tenantHeader string,
	candidates func() []TenantAccess,
	replyErr func(http.ResponseWriter, *platform.Error),
	writeJSON func(http.ResponseWriter, int, any),
) (func(*http.Request) *protocol.PublicHTMLInjection, func(http.ResponseWriter, *http.Request) bool) {
	cache := NewCache()
	resolve := func(w http.ResponseWriter, r *http.Request) (TenantAccess, string, bool) {
		ta, lang, ok := SelectTenant(cache, r, tenantHeader, candidates())
		if !ok && w != nil {
			http.NotFound(w, r)
		}
		return ta, lang, ok
	}
	RegisterRoutes(public, Deps{Cache: cache, Resolve: resolve, ReplyErr: replyErr, WriteJSON: writeJSON})
	inject := func(r *http.Request) *protocol.PublicHTMLInjection {
		if ta, lang, ok := resolve(nil, r); ok {
			return SnapshotForRequest(r, cache.GetOrBuild(ta.TenantID, ta.RecordsGen, ta.DefsGen, lang, ta.Store))
		}
		return nil
	}
	md := func(w http.ResponseWriter, r *http.Request) bool {
		return ServeDocsMarkdown(cache, resolve, w, r)
	}
	return inject, md
}

func SnapshotForRequest(r *http.Request, c *Compiled) *protocol.PublicHTMLInjection {
	if c == nil || !c.Active {
		return nil
	}
	p := r.URL.Path
	snap := protocol.PublicPortalSnapshot{
		TenantID: c.TenantID,
		Lang:     c.Lang,
		Site:     &c.Site,
	}
	var noscript string
	switch {
	case p == "/" || p == "/welcome" || p == "/site":
		pg, ok := c.Pages[c.Site.DefaultPage]
		if !ok {
			return nil
		}
		snap.Kind = "page"
		snap.Title = cmp.Or(pg.SEOTitle, pg.Title)
		snap.Description = cmp.Or(pg.SEODescription, pg.Summary)
		snap.CanonicalPath = pg.CanonicalPath
		snap.OGImageURL = pg.OGImageURL
		snap.Page = &pg
		noscript = fmt.Sprintf("<main><h1>%s</h1><p>%s</p></main>", html.EscapeString(pg.Title), html.EscapeString(pg.Summary))
	case strings.HasPrefix(p, "/site/"):
		slug := strings.Trim(strings.TrimPrefix(p, "/site/"), "/")
		pg, ok := c.Pages[slug]
		if !ok {
			return nil
		}
		snap.Kind = "page"
		snap.Title = cmp.Or(pg.SEOTitle, pg.Title)
		snap.Description = cmp.Or(pg.SEODescription, pg.Summary)
		snap.CanonicalPath = pg.CanonicalPath
		snap.OGImageURL = pg.OGImageURL
		snap.Page = &pg
		noscript = fmt.Sprintf("<main><h1>%s</h1><p>%s</p></main>", html.EscapeString(pg.Title), html.EscapeString(pg.Summary))
	case p == "/docs":
		snap.Kind = "docs"
		snap.Title = c.Site.Title + " — Documentation"
		snap.Description = c.Site.Tagline
		snap.CanonicalPath = "/docs"
		snap.DocsIndex = &c.DocsIndex
		noscript = fmt.Sprintf("<main><h1>%s</h1></main>", html.EscapeString(snap.Title))
	case strings.HasPrefix(p, "/docs/"):
		parts := strings.Split(strings.Trim(strings.TrimPrefix(p, "/docs/"), "/"), "/")
		if len(parts) == 2 {
			art, ok := c.Articles[parts[0]+"/"+parts[1]]
			if !ok {
				return nil
			}
			snap.Kind = "article"
			snap.Title = art.Title + " — " + c.Site.Title
			snap.Description = art.Summary
			snap.CanonicalPath = "/docs/" + art.SpaceSlug + "/" + art.Slug
			snap.DocsIndex = &c.DocsIndex
			snap.Article = &art
			noscript = fmt.Sprintf("<article><h1>%s</h1><p>%s</p></article>", html.EscapeString(art.Title), html.EscapeString(art.Summary))
		} else {
			snap.Kind = "docs"
			snap.Title = c.Site.Title + " — Documentation"
			snap.Description = c.Site.Tagline
			snap.CanonicalPath = p
			snap.DocsIndex = &c.DocsIndex
			noscript = fmt.Sprintf("<main><h1>%s</h1></main>", html.EscapeString(snap.Title))
		}
	default:
		return nil
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return nil
	}
	return &protocol.PublicHTMLInjection{
		Title:         snap.Title,
		Description:   snap.Description,
		CanonicalPath: snap.CanonicalPath,
		OGImageURL:    snap.OGImageURL,
		SnapshotJSON:  raw,
		NoScriptHTML:  noscript,
	}
}

func requestOrigin(r *http.Request) string {
	scheme := "https"
	if r.TLS == nil && !strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "http"
	}
	host := cmp.Or(r.Host, "localhost")
	return scheme + "://" + host
}

package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"strings"
	"testing"
	"time"
)

const testOrigin = "https:" + "//portal.local"

type memFileStore struct {
	blobs map[string][]byte
}

func (m memFileStore) Put(_ context.Context, key string, data []byte, _ string) error {
	m.blobs[key] = data
	return nil
}

func (m memFileStore) Get(_ context.Context, key string) (io.ReadCloser, int64, error) {
	b, ok := m.blobs[key]
	if !ok {
		return nil, 0, io.EOF
	}
	return io.NopCloser(bytes.NewReader(b)), int64(len(b)), nil
}

func (m memFileStore) Delete(_ context.Context, key string) error {
	delete(m.blobs, key)
	return nil
}

func (m memFileStore) Exists(_ context.Context, key string) bool {
	_, ok := m.blobs[key]
	return ok
}

func (m memFileStore) Inventory(_ context.Context, _, _ string, _ int) (platform.FileInventoryPage, error) {
	return platform.FileInventoryPage{}, nil
}

func TestBuildDocTreeBilingualAndStaticMediaGuard(t *testing.T) {
	items := []protocol.PublicPortalDocTreeItem{
		{ID: "child-2", SpaceSlug: "guide", Slug: "b", Title: "B", ParentID: "root-1", SortOrder: 2},
		{ID: "root-1", SpaceSlug: "guide", Slug: "intro", Title: "Intro", SortOrder: 1},
		{ID: "child-1", SpaceSlug: "guide", Slug: "a", Title: "A", ParentID: "root-1", SortOrder: 1},
	}
	tree := buildDocTree(items)
	if len(tree) != 1 || tree[0].ID != "root-1" {
		t.Fatalf("expected 1 root node, got %+v", tree)
	}
	if len(tree[0].Children) != 2 || tree[0].Children[0].ID != "child-1" || tree[0].Children[1].ID != "child-2" {
		t.Fatalf("expected sorted children, got %+v", tree[0].Children)
	}

	row := map[string]any{
		"title":   "Fallback Title",
		"titlezh": "一套模型，毫秒车道",
		"titleen": "One model, millisecond lane",
	}
	if got := strLang(row, "zh-CN", "title"); got != "一套模型，毫秒车道" {
		t.Fatalf("expected zh-CN title, got %q", got)
	}
	if got := strLang(row, "en", "title"); got != "One model, millisecond lane" {
		t.Fatalf("expected en title, got %q", got)
	}
	if safeStaticMediaPath("/media/anatomy/portal-kernel.light.svg") == "" {
		t.Fatalf("expected /media/anatomy path to be accepted")
	}
	if safeStaticMediaPath("/media/../secret") != "" || safeStaticMediaPath("https:"+"//evil.local/x.svg") != "" {
		t.Fatalf("expected path traversal and external URLs to be rejected")
	}

	compiled := &Compiled{
		Active: true,
		PublicScopes: map[string]protocol.PublicPortalArticleView{
			protocol.PortalArticleType + "/art-pub": {ID: "art-pub", Title: "Public"},
		},
	}
	if !compiled.PublicArticleAllowed(protocol.PortalArticleType + "/art-pub") {
		t.Fatalf("expected active public article to be allowed")
	}
	if compiled.PublicArticleAllowed(protocol.PortalArticleType + "/art-internal") {
		t.Fatalf("expected internal or draft article to be denied (K82)")
	}
}

func TestSitemapLLMsAndArticleMarkdown(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	compiled := &Compiled{
		Active: true,
		Site: protocol.PublicPortalSiteView{
			Title:       "Platform",
			Tagline:     "Declarative Business OS",
			DefaultPage: "home",
			UpdatedAt:   now,
		},
		PageOrder: []string{"home", "pricing"},
		Pages: map[string]protocol.PublicPortalPageView{
			"home":    {Slug: "home", Title: "Home", Summary: "Start here", CanonicalPath: "/", UpdatedAt: now},
			"pricing": {Slug: "pricing", Title: "Pricing", Summary: "Plans", CanonicalPath: "/site/pricing", UpdatedAt: now},
		},
		DocsIndex: protocol.PublicPortalDocsIndexView{
			Spaces: []protocol.PublicPortalDocSpaceView{
				{
					ID:    "sp-1",
					Slug:  "guide",
					Title: "Guide",
					Articles: []protocol.PublicPortalDocTreeItem{
						{ID: "art-1", SpaceSlug: "guide", Slug: "getting-started", Title: "Getting Started", Summary: "Quick start"},
					},
				},
			},
		},
		Articles: map[string]protocol.PublicPortalArticleView{
			"guide/getting-started": {
				ID:             "art-1",
				SpaceSlug:      "guide",
				SpaceTitle:     "Guide",
				Slug:           "getting-started",
				Title:          "Getting Started",
				Summary:        "Quick start",
				Body:           "## Step 1\nInstall the package.",
				RefDeclaration: "portal.site",
				UpdatedAt:      now,
			},
		},
	}

	xmlOut := string(compiled.BuildSitemapXML(testOrigin))
	if !strings.Contains(xmlOut, "<loc>"+testOrigin+"/</loc>") ||
		!strings.Contains(xmlOut, "<loc>"+testOrigin+"/site/pricing</loc>") ||
		!strings.Contains(xmlOut, "<loc>"+testOrigin+"/docs/guide/getting-started</loc>") {
		t.Fatalf("unexpected sitemap xml: %s", xmlOut)
	}

	llms := compiled.BuildLLMsTxt(testOrigin)
	if !strings.Contains(llms, "# Platform") ||
		!strings.Contains(llms, testOrigin+"/docs/guide/getting-started.md") {
		t.Fatalf("unexpected llms.txt: %s", llms)
	}

	md, ok := compiled.BuildArticleMarkdown("guide", "getting-started")
	if !ok || !strings.Contains(md, "# Getting Started") || !strings.Contains(md, "## Step 1") {
		t.Fatalf("unexpected article markdown: ok=%v md=%s", ok, md)
	}
}

func TestPublicMediaAllowlistAndInquiryRoutes(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	cache := NewCache()
	compiled := &Compiled{
		TenantID: "acme",
		Lang:     "en",
		Active:   true,
		Site: protocol.PublicPortalSiteView{
			TenantID:    "acme",
			SiteID:      "site-1",
			Title:       "Acme Portal",
			DefaultPage: "home",
			UpdatedAt:   now,
		},
		Pages: map[string]protocol.PublicPortalPageView{
			"home": {TenantID: "acme", SiteID: "site-1", PageID: "pg-1", Slug: "home", Title: "Home", CanonicalPath: "/", UpdatedAt: now},
		},
		PageOrder: []string{"home"},
		Media: map[string]MediaEntry{
			"allowedhash": {Hash: "allowedhash", Mime: "image/svg+xml", Name: "hero.svg"},
		},
	}
	cache.cur[cacheKey{tenantID: "acme", recordsGen: 1, defsGen: 1, lang: "en"}] = compiled

	files := memFileStore{blobs: map[string][]byte{
		"acme/allowedhash":  []byte("<svg></svg>"),
		"acme/unreferenced": []byte("secret"),
	}}
	var gotIdempotency string
	mux := http.NewServeMux()
	RegisterRoutes(
		func(pattern, _ string, _, _ any, fn http.HandlerFunc) {
			mux.HandleFunc(pattern, fn)
		},
		Deps{
			Cache: cache,
			Resolve: func(_ http.ResponseWriter, _ *http.Request) (TenantAccess, string, bool) {
				return TenantAccess{
					TenantID:   "acme",
					RecordsGen: 1,
					DefsGen:    1,
					Files:      files,
					SubmitInquiry: func(_ context.Context, idempotencyKey string, _ protocol.PublicPortalInquiryInput) (protocol.PublicPortalInquiryAnswer, *platform.Error) {
						gotIdempotency = idempotencyKey
						return protocol.PublicPortalInquiryAnswer{ID: "inq-1", State: "received", CreatedAt: now}, nil
					},
				}, "en", true
			},
			ReplyErr: func(w http.ResponseWriter, err *platform.Error) {
				code := http.StatusBadRequest
				if err != nil && err.Code == pb.ErrorCode_ERROR_CODE_NOT_FOUND {
					code = http.StatusNotFound
				}
				w.WriteHeader(code)
			},
			WriteJSON: func(w http.ResponseWriter, status int, v any) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(v)
			},
		},
	)

	req := httptest.NewRequest(http.MethodGet, "/v1/public/portal/media/unreferenced", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unreferenced media, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/public/portal/media/allowedhash", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for allowed media, got %d", rec.Code)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("missing security headers: %+v", rec.Header())
	}

	payload, _ := json.Marshal(protocol.PublicPortalInquiryInput{Name: "Alice", Email: "alice@portal.local"})
	req = httptest.NewRequest(http.MethodPost, "/v1/public/portal/inquiries", bytes.NewReader(payload))
	req.Header.Set("Idempotency-Key", "idem-123")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotIdempotency != "idem-123" {
		t.Fatalf("expected 200 and idempotency key idem-123, got status=%d key=%q", rec.Code, gotIdempotency)
	}
}

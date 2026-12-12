package transport

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"net/http"
	"platformserver/kernel/protocol"
	"strings"
)

func injectPublicHTML(base webAsset, inj *protocol.PublicHTMLInjection) webAsset {
	if inj == nil {
		return base
	}
	doc := string(base.body)
	var head strings.Builder
	if inj.Title != "" {
		escapedTitle := html.EscapeString(inj.Title)
		if start := strings.Index(doc, "<title>"); start >= 0 {
			if end := strings.Index(doc[start:], "</title>"); end >= 0 {
				doc = doc[:start] + "<title>" + escapedTitle + "</title>" + doc[start+end+len("</title>"):]
			}
		} else {
			fmt.Fprintf(&head, "<title>%s</title>", escapedTitle)
		}
		fmt.Fprintf(&head, `<meta property="og:title" content="%s">`, escapedTitle)
	}
	if inj.Description != "" {
		escapedDesc := html.EscapeString(inj.Description)
		fmt.Fprintf(&head, `<meta name="description" content="%s">`, escapedDesc)
		fmt.Fprintf(&head, `<meta property="og:description" content="%s">`, escapedDesc)
	}
	if inj.CanonicalPath != "" {
		fmt.Fprintf(&head, `<link rel="canonical" href="%s">`, html.EscapeString(inj.CanonicalPath))
	}
	if inj.OGImageURL != "" {
		fmt.Fprintf(&head, `<meta property="og:image" content="%s">`, html.EscapeString(inj.OGImageURL))
	}
	if len(inj.SnapshotJSON) > 0 {
		safeJSON := strings.ReplaceAll(string(inj.SnapshotJSON), "</", `<\/`)
		fmt.Fprintf(&head, `<script id="platform-public-snapshot" type="application/json">%s</script>`, safeJSON)
	}
	if head.Len() > 0 {
		if idx := strings.Index(doc, "</head>"); idx >= 0 {
			doc = doc[:idx] + head.String() + doc[idx:]
		} else {
			doc = head.String() + doc
		}
	}
	if inj.NoScriptHTML != "" {
		ns := "<noscript>" + inj.NoScriptHTML + "</noscript>"
		if idx := strings.Index(doc, "</body>"); idx >= 0 {
			doc = doc[:idx] + ns + doc[idx:]
		} else {
			doc += ns
		}
	}
	body := []byte(doc)
	sum := sha256.Sum256(body)
	return webAsset{
		body:      body,
		etag:      `"` + hex.EncodeToString(sum[:16]) + `"`,
		mediaType: base.mediaType,
		immutable: false,
	}
}

func HealthzHandler(release int, digest string, counts func() (int, int)) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		tenants, quarantined := counts()
		WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "tenants": tenants, "quarantined": quarantined, "release": release, "releaseDigest": digest})
	}
}

type EdgeConfig struct {
	WebDir              string
	Web                 **WebFiles
	PublicInjector      func(*http.Request) *protocol.PublicHTMLInjection
	PublicMarkdown      func(http.ResponseWriter, *http.Request) bool
	Limiter             **Limiter
	Stats               **Stats
	TenantHeader        string
	SchemaVersionHeader string
	Release             int
	ReleaseDigest       string
	HealthCounts        func() (int, int)
	Submissions         func(io.Writer)
	ScrapeAllowed       func(*http.Request) bool
}

func MountEdge(mux *http.ServeMux, cfg EdgeConfig) http.Handler {
	mux.HandleFunc("GET /healthz", HealthzHandler(cfg.Release, cfg.ReleaseDigest, cfg.HealthCounts))
	if cfg.WebDir != "" {
		if *cfg.Web == nil {
			*cfg.Web = LoadWeb(cfg.WebDir)
		}
		(*cfg.Web).PublicInjector = cfg.PublicInjector
		mux.Handle("/", *cfg.Web)
	}
	if *cfg.Limiter == nil {
		*cfg.Limiter = LimiterFromEnv()
	}
	if *cfg.Stats == nil {
		*cfg.Stats = NewStats()
	}
	mux.HandleFunc("GET /metrics", MetricsHandler(*cfg.Stats, cfg.Submissions, cfg.ScrapeAllowed))
	var base http.Handler = mux
	if cfg.PublicMarkdown != nil {
		base = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if cfg.PublicMarkdown(w, r) {
				return
			}
			mux.ServeHTTP(w, r)
		})
	}
	return Edge(base, *cfg.Stats, *cfg.Limiter, cfg.TenantHeader, cfg.SchemaVersionHeader)
}

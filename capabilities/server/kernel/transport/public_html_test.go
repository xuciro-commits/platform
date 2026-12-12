package transport

import (
	"platformserver/kernel/protocol"
	"strings"
	"testing"
)

func TestInjectPublicHTML(t *testing.T) {
	base := webAsset{
		body:      []byte(`<!doctype html><html><head><title>Default</title></head><body><div id="root"></div></body></html>`),
		etag:      `"base"`,
		mediaType: "text/html; charset=utf-8",
	}
	inj := &protocol.PublicHTMLInjection{
		Title:         `Platform <Portal> & "Docs"`,
		Description:   `Declarative portal description`,
		CanonicalPath: `/site/home`,
		OGImageURL:    `/v1/public/portal/media/abc123`,
		SnapshotJSON:  []byte(`{"title":"</script><script>alert(1)</script>"}`),
		NoScriptHTML:  `<article><h1>Platform</h1></article>`,
	}
	got := injectPublicHTML(base, inj)
	body := string(got.body)

	if !strings.Contains(body, `<title>Platform &lt;Portal&gt; &amp; &#34;Docs&#34;</title>`) {
		t.Fatalf("expected escaped title replacement, got: %s", body)
	}
	if !strings.Contains(body, `<meta name="description" content="Declarative portal description">`) {
		t.Fatalf("expected meta description, got: %s", body)
	}
	if !strings.Contains(body, `<link rel="canonical" href="/site/home">`) {
		t.Fatalf("expected canonical link, got: %s", body)
	}
	if !strings.Contains(body, `<meta property="og:image" content="/v1/public/portal/media/abc123">`) {
		t.Fatalf("expected og:image, got: %s", body)
	}
	if strings.Contains(body, `</script><script>alert(1)`) {
		t.Fatalf("expected script close sequence to be escaped, got: %s", body)
	}
	if !strings.Contains(body, `<script id="platform-public-snapshot" type="application/json">{"title":"<\/script><script>alert(1)<\/script>"}</script>`) {
		t.Fatalf("expected escaped snapshot json script, got: %s", body)
	}
	if !strings.Contains(body, `<noscript><article><h1>Platform</h1></article></noscript></body>`) {
		t.Fatalf("expected noscript block before </body>, got: %s", body)
	}
	if got.etag == base.etag || got.immutable {
		t.Fatalf("expected fresh non-immutable etag, got %q immutable=%v", got.etag, got.immutable)
	}
}

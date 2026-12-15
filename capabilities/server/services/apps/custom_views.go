package apps

import (
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"net/http"
	"slices"
	"strings"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
)

type CustomViewPackageCatalog interface {
	InstalledPackages() map[string]*protocol.InstalledPackage
	SealedReboundDescriptor(id, version string) (platform.PackageDescriptor, bool)
}

func packageDictForLang(desc platform.PackageDescriptor, lang string) map[string]string {
	if lang == "" {
		return nil
	}
	out := map[string]string{}
	merge := func(langs platform.Languages) {
		for k, v := range langs[lang] {
			if v != "" && out[k] == "" {
				out[k] = v
			}
		}
	}
	merge(desc.Languages)
	if desc.Blueprint != nil {
		for _, asset := range desc.Blueprint.Assets {
			if asset.Ref.Kind == platform.AssetApp {
				var holder struct {
					Languages platform.Languages `json:"languages"`
				}
				if json.Unmarshal(asset.Body, &holder) == nil {
					merge(holder.Languages)
				}
			}
		}
	}
	return out
}

func translateCustomViewText(dict map[string]string, lang string, say func(string, string) string, text string) string {
	if text == "" {
		return ""
	}
	if v := dict[text]; v != "" {
		return v
	}
	if say != nil {
		if v := say(lang, text); v != "" {
			return v
		}
	}
	return text
}

func customViewAllowed(m platform.Member, space string, v protocol.PackageCustomView, visibleTypes map[string]bool) bool {
	if obj := strings.TrimSpace(v.Object); obj != "" {
		return visibleTypes[obj]
	}
	return m.Holds("platform", "admin") || len(m.RolesIn(space)) > 0
}

func toCustomViewDescriptor(pkgID, space string, v protocol.PackageCustomView, dict map[string]string, lang string, say func(string, string) string) protocol.CustomViewDescriptor {
	title := cmp.Or(strings.TrimSpace(v.Title), v.Name)
	reads := slices.Clone(v.Reads)
	if v.Object != "" && !slices.Contains(reads, v.Object) {
		reads = append([]string{v.Object}, reads...)
	}
	return protocol.CustomViewDescriptor{
		Package:     pkgID,
		Namespace:   space,
		Name:        v.Name,
		Title:       translateCustomViewText(dict, lang, say, title),
		Description: translateCustomViewText(dict, lang, say, strings.TrimSpace(v.Description)),
		Surfaces:    slices.Clone(v.Surfaces),
		Object:      strings.TrimSpace(v.Object),
		Reads:       reads,
		Actions:     slices.Clone(v.Actions),
		Digest:      v.Digest,
	}
}

func AuthorizedCustomViews(
	m platform.Member,
	catalog CustomViewPackageCatalog,
	entities []platform.RecordTypeInfo,
	lang string,
	say func(string, string) string,
) []protocol.CustomViewDescriptor {
	if catalog == nil {
		return []protocol.CustomViewDescriptor{}
	}
	visibleTypes := make(map[string]bool, len(entities))
	for _, e := range entities {
		visibleTypes[e.Type] = true
	}
	installed := catalog.InstalledPackages()
	pkgIDs := make([]string, 0, len(installed))
	for id, held := range installed {
		if held != nil && held.State == "active" {
			pkgIDs = append(pkgIDs, id)
		}
	}
	slices.Sort(pkgIDs)
	out := []protocol.CustomViewDescriptor{}
	for _, pkgID := range pkgIDs {
		held := installed[pkgID]
		desc, ok := catalog.SealedReboundDescriptor(pkgID, held.Version)
		if !ok || desc.Blueprint == nil || len(desc.Blueprint.Views) == 0 {
			continue
		}
		views, err := protocol.DecodePackageCustomViews(desc.Blueprint.Views)
		if err != nil {
			continue
		}
		space := cmp.Or(held.Space, held.Namespace, desc.Namespace)
		dict := packageDictForLang(desc, lang)
		for _, v := range views {
			if !customViewAllowed(m, space, v, visibleTypes) {
				continue
			}
			out = append(out, toCustomViewDescriptor(pkgID, space, v, dict, lang, say))
		}
	}
	return out
}

const sandboxRuntimeBootstrapJS = `(() => {
  "use strict";
  let port = null;
  let context = null;
  let seq = 0;
  const pending = new Map();
  const contextListeners = new Set();
  const changeListeners = new Set();
  const observationListeners = new Set();

  function applyTheme(ctx) {
    if (!ctx) return;
    if (ctx.locale) document.documentElement.lang = String(ctx.locale);
    document.documentElement.dataset.theme = ctx.dark ? "dark" : "light";
    const styleEl = document.getElementById("xirang-theme-tokens");
    if (styleEl && ctx.themeTokens && typeof ctx.themeTokens === "object") {
      const lines = [];
      for (const [k, v] of Object.entries(ctx.themeTokens)) {
        if (/^--[a-z0-9-]+$/i.test(k) && typeof v === "string" && !/[{};<>]/.test(v)) {
          lines.push(k + ":" + v + ";");
        }
      }
      styleEl.textContent = ":root{color-scheme:" + (ctx.dark ? "dark" : "light") + ";" + lines.join("") + "}";
    }
  }

  function invoke(kind, payload) {
    return new Promise((resolve, reject) => {
      if (!port) {
        reject(new Error("Host bridge is not connected yet"));
        return;
      }
      const id = "req-" + (++seq);
      const timer = setTimeout(() => {
        if (pending.delete(id)) reject(new Error("Host bridge request timed out"));
      }, 30000);
      pending.set(id, { resolve, reject, timer });
      port.postMessage({ type: "xirang.view.call", id, kind, payload: payload || {} });
    });
  }

  window.addEventListener("message", (event) => {
    const data = event.data;
    if (!data || typeof data !== "object" || data.type !== "xirang.view.init") return;
    if (port || !event.ports || !event.ports[0]) return;
    port = event.ports[0];
    port.onmessage = (msgEvent) => {
      const msg = msgEvent.data;
      if (!msg || typeof msg !== "object") return;
      if (msg.type === "xirang.view.context") {
        context = msg.context || null;
        applyTheme(context);
        for (const fn of contextListeners) {
          try { fn(context); } catch {}
        }
        return;
      }
      if (msg.type === "xirang.view.changes") {
        for (const fn of changeListeners) {
          try { fn(msg.delta || {}); } catch {}
        }
        return;
      }
      if (msg.type === "xirang.view.observation") {
        for (const fn of observationListeners) {
          try { fn(msg.frame); } catch {}
        }
        return;
      }
      if (msg.type === "xirang.view.reply" && typeof msg.id === "string") {
        const waiter = pending.get(msg.id);
        if (!waiter) return;
        pending.delete(msg.id);
        clearTimeout(waiter.timer);
        if (msg.ok) waiter.resolve(msg.result);
        else {
          const err = new Error(msg.error || "Host refused request");
          if (msg.code) err.code = msg.code;
          if (msg.currentRevision !== undefined) err.currentRevision = msg.currentRevision;
          if (msg.currentValues !== undefined) err.currentValues = msg.currentValues;
          waiter.reject(err);
        }
      }
    };
    port.start();
    if (data.context) {
      context = data.context;
      applyTheme(context);
      for (const fn of contextListeners) {
        try { fn(context); } catch {}
      }
    }
    port.postMessage({ type: "xirang.view.ready" });
  });

  const api = Object.freeze({
    getContext: () => context,
    onContext: (fn) => {
      if (typeof fn !== "function") return () => {};
      contextListeners.add(fn);
      if (context) {
        try { fn(context); } catch {}
      }
      return () => contextListeners.delete(fn);
    },
    onChanges: (fn) => {
      if (typeof fn !== "function") return () => {};
      changeListeners.add(fn);
      return () => changeListeners.delete(fn);
    },
    onObservation: (fn) => {
      if (typeof fn !== "function") return () => {};
      observationListeners.add(fn);
      return () => observationListeners.delete(fn);
    },
    readRecords: (query) => invoke("readRecords", query),
    readRecord: (input) => invoke("readRecord", input),
    readObservation: (input) => invoke("readObservation", input),
    subscribeObservations: (input) => invoke("subscribeObservations", input),
    act: (input) => invoke("act", input),
    selectRecord: (id) => invoke("selectRecord", { id }),
    openRecord: (id, type) => invoke("openRecord", { id, type }),
  });

  Object.defineProperty(window, "XirangView", {
    value: api,
    writable: false,
    configurable: false,
    enumerable: true,
  });

  try {
    if (window.parent && window.parent !== window) {
      window.parent.postMessage({ type: "xirang.view.boot" }, "*");
    }
  } catch {}
})();
`

func BuildSandboxedCustomViewHTML(desc protocol.CustomViewDescriptor, module string, lang string) (body []byte, cspHeader string) {
	scriptContent := "\n" + sandboxRuntimeBootstrapJS + "\n;(() => {\n" + module + "\n})();\n"
	sum := sha256.Sum256([]byte(scriptContent))
	scriptToken := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	metaDirectives := "default-src 'none'; script-src " + scriptToken + "; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; connect-src 'none'; form-action 'none'; base-uri 'none'; object-src 'none'"
	cspHeader = metaDirectives + "; frame-ancestors 'none'; sandbox allow-scripts"
	docLang := cmp.Or(strings.TrimSpace(lang), "en")
	doc := `<!doctype html>
<html lang="` + html.EscapeString(docLang) + `">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="` + metaDirectives + `">
<title>` + html.EscapeString(desc.Title) + `</title>
<style id="xirang-theme-tokens">:root{color-scheme:light dark;}</style>
<style>
*,*::before,*::after{box-sizing:border-box;}
html,body{margin:0;padding:0;width:100%;height:100%;font-family:var(--font-sans,-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif);background:var(--xirang-bg,transparent);color:var(--xirang-fg,inherit);}
#xirang-view-root{width:100%;min-height:100%;}
</style>
</head>
<body>
<div id="xirang-view-root" data-package="` + html.EscapeString(desc.Package) + `" data-view="` + html.EscapeString(desc.Name) + `"></div>
<script type="module">` + scriptContent + `</script>
</body>
</html>`
	return []byte(doc), cspHeader
}

func ServeCustomViewArtifact(
	w http.ResponseWriter,
	r *http.Request,
	m platform.Member,
	catalog CustomViewPackageCatalog,
	entities []platform.RecordTypeInfo,
	lang string,
	say func(string, string) string,
) *platform.Error {
	pkgID, viewName, wantDigest := r.PathValue("pkg"), r.PathValue("view"), r.PathValue("digest")
	if catalog == nil || pkgID == "" || viewName == "" || !strings.HasPrefix(wantDigest, "sha256:") {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Custom view artifact not found"}
	}
	held := catalog.InstalledPackages()[pkgID]
	if held == nil || held.State != "active" {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Package is not active in this workspace"}
	}
	desc, ok := catalog.SealedReboundDescriptor(pkgID, held.Version)
	if !ok || desc.Blueprint == nil || len(desc.Blueprint.Views) == 0 {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Custom view artifact not found"}
	}
	views, err := protocol.DecodePackageCustomViews(desc.Blueprint.Views)
	if err != nil {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT, Message: err.Error()}
	}
	idx := slices.IndexFunc(views, func(v protocol.PackageCustomView) bool { return v.Name == viewName })
	if idx < 0 {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Custom view is not declared by this package"}
	}
	chosen := views[idx]
	if chosen.Digest != wantDigest || protocol.CustomViewModuleDigest(chosen.Module) != wantDigest {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND, Message: "Custom view artifact digest mismatch"}
	}
	visibleTypes := make(map[string]bool, len(entities))
	for _, e := range entities {
		visibleTypes[e.Type] = true
	}
	space := cmp.Or(held.Space, held.Namespace, desc.Namespace)
	if !customViewAllowed(m, space, chosen, visibleTypes) {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED, Message: "You do not have access to this custom view"}
	}
	dict := packageDictForLang(desc, lang)
	cvDesc := toCustomViewDescriptor(pkgID, space, chosen, dict, lang, say)
	htmlBytes, csp := BuildSandboxedCustomViewHTML(cvDesc, chosen.Module, lang)
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", csp)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Platform-View-Digest", chosen.Digest)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(htmlBytes)
	return nil
}

import { useEffect, useState } from "react";
import { refusal } from "./request";

export type PublicPortalNavItem = {
  label: string;
  href: string;
  kind?: string;
};

export type PublicPortalTelemetry = {
  schemaEpoch: number;
  publishedTypes: number;
  publishedPages: number;
  publicArticles: number;
  updatedAt: string;
};

export type PublicPortalSiteView = {
  tenantId: string;
  siteId: string;
  hostDomain?: string;
  title: string;
  tagline?: string;
  announcement?: string;
  announcementUrl?: string;
  defaultPage?: string;
  defaultDocSpace?: string;
  webchatEnabled?: boolean;
  signupBundle?: string;
  navItems: PublicPortalNavItem[];
  language?: string;
  languages?: string[];
  telemetry?: PublicPortalTelemetry;
  updatedAt: string;
};

export type PublicPortalMediaRef = {
  assetId?: string;
  track?: string;
  alt?: string;
  caption?: string;
  url?: string;
  lightUrl?: string;
  darkUrl?: string;
  lightZhUrl?: string;
  darkZhUrl?: string;
  lightEnUrl?: string;
  darkEnUrl?: string;
};

export type PublicPortalSectionItem = {
  id?: string;
  rowPosition?: number;
  itemKind?: string;
  title: string;
  description?: string;
  badge?: string;
  value?: string;
  col2?: string;
  col3?: string;
  tone?: string;
  code?: string;
  language?: string;
  href?: string;
  author?: string;
  role?: string;
  verifiedBy?: string;
  sourceRef?: string;
  updatedAt?: string;
  media?: PublicPortalMediaRef;
};

export type PublicPortalSectionView = {
  id: string;
  rowPosition: number;
  kind: string;
  eyebrow?: string;
  title?: string;
  body?: string;
  ctaPrimaryLabel?: string;
  ctaPrimaryHref?: string;
  ctaSecondaryLabel?: string;
  ctaSecondaryHref?: string;
  code?: string;
  codeLanguage?: string;
  codeTitle?: string;
  matrixHeaders?: string[];
  verifiedBy?: string;
  sourceRef?: string;
  media?: PublicPortalMediaRef;
  items?: PublicPortalSectionItem[];
  sandboxType?: string;
  sandboxColumns?: string[];
  sandboxRows?: Record<string, unknown>[];
};

export type PublicPortalPageView = {
  tenantId: string;
  siteId: string;
  pageId: string;
  slug: string;
  title: string;
  summary?: string;
  seoTitle?: string;
  seoDescription?: string;
  canonicalPath: string;
  ogImageUrl?: string;
  heroAsset?: PublicPortalMediaRef;
  ctaPrimaryLabel?: string;
  ctaPrimaryHref?: string;
  ctaSecondaryLabel?: string;
  ctaSecondaryHref?: string;
  sections: PublicPortalSectionView[];
  updatedAt: string;
};

export type PublicPortalDocTreeItem = {
  id: string;
  spaceSlug: string;
  slug: string;
  title: string;
  summary?: string;
  parentId?: string;
  sortOrder?: number;
  children?: PublicPortalDocTreeItem[];
};

export type PublicPortalDocSpaceView = {
  id: string;
  slug: string;
  title: string;
  description?: string;
  sortOrder?: number;
  articles: PublicPortalDocTreeItem[];
};

export type PublicPortalDocsIndexView = {
  tenantId: string;
  siteId: string;
  spaces: PublicPortalDocSpaceView[];
  updatedAt: string;
};

export type OfficialPackageDocs = {
  id: string;
  version: string;
  kind: "application" | "master-data" | "capability" | "extension";
  title: string;
  titleZh?: string;
  description?: string;
  descriptionZh?: string;
  updatedAt: string;
  docs: { slug: string; body: string; source: string }[];
};

export function useOfficialPackageDocs(): PublicLoadState<OfficialPackageDocs[]> {
  return usePublicResource<OfficialPackageDocs[]>("/package-docs.json", "en", undefined);
}

export type PublicPortalArticleView = {
  tenantId: string;
  id: string;
  spaceId: string;
  spaceSlug: string;
  spaceTitle: string;
  slug: string;
  title: string;
  summary?: string;
  body: string;
  refDeclaration?: string;
  verifiedBy?: string;
  readingMinutes?: number;
  pdfUrl?: string;
  updatedAt: string;
};

export type PublicPortalSearchHit = {
  kind: string;
  document: string;
  title: string;
  summary?: string;
  snippet?: string;
  href: string;
  spaceSlug?: string;
  score: number;
};

export type PublicPortalSearchAnswer = {
  query: string;
  hits: PublicPortalSearchHit[];
};

export type PublicPortalInquiryInput = {
  pageSlug?: string;
  name: string;
  email: string;
  phone?: string;
  company?: string;
  role?: string;
  message?: string;
  source?: string;
  utmSource?: string;
  utmMedium?: string;
  utmCampaign?: string;
};

export type PublicPortalInquiryAnswer = {
  id: string;
  state: string;
  createdAt: string;
  downstreamRef?: string;
  downstreamRefType?: string;
};

export type PublicPortalSnapshot = {
  kind: string;
  tenantId: string;
  lang?: string;
  title: string;
  description?: string;
  canonicalPath: string;
  ogImageUrl?: string;
  site?: PublicPortalSiteView;
  page?: PublicPortalPageView;
  docsIndex?: PublicPortalDocsIndexView;
  article?: PublicPortalArticleView;
};

export type PublicLoadState<T> =
  | { status: "loading" }
  | { status: "ready"; data: T }
  | { status: "missing" }
  | { status: "error"; reason: string };

let cachedSnapshot: PublicPortalSnapshot | null | undefined;

export function readPublicSnapshot(): PublicPortalSnapshot | null {
  if (cachedSnapshot !== undefined) return cachedSnapshot;
  if (typeof document === "undefined") {
    cachedSnapshot = null;
    return null;
  }
  const el = document.getElementById("platform-public-snapshot");
  if (!el || !el.textContent) {
    cachedSnapshot = null;
    return null;
  }
  try {
    cachedSnapshot = JSON.parse(el.textContent) as PublicPortalSnapshot;
  } catch {
    cachedSnapshot = null;
  }
  return cachedSnapshot;
}

function tenantParam(): string {
  if (typeof window === "undefined") return "";
  return new URLSearchParams(window.location.search).get("tenant")?.trim() ?? "";
}

function withQuery(path: string, extra?: Record<string, string | undefined>): string {
  const params = new URLSearchParams();
  const tenant = tenantParam();
  if (tenant) params.set("tenant", tenant);
  if (extra) {
    for (const [k, v] of Object.entries(extra)) {
      if (v) params.set(k, v);
    }
  }
  const qs = params.toString();
  return qs ? `${path}?${qs}` : path;
}

type FetchPublicOutcome<T> =
  | { ok: true; data: T }
  | { ok: false; status: number; reason: string };

async function fetchPublic<T>(path: string, lang: string, signal?: AbortSignal): Promise<FetchPublicOutcome<T>> {
  const response = await fetch(withQuery(path, { lang }), {
    headers: { "accept-language": lang || navigator.language || "zh-CN" },
    signal,
  });
  if (response.status === 404) {
    return { ok: false, status: 404, reason: "" };
  }
  const payload = await response.json().catch(() => ({}));
  if (!response.ok) {
    const err = refusal(response.status, payload);
    return { ok: false, status: response.status, reason: err.message };
  }
  return { ok: true, data: payload as T };
}

function snapshotMatchesLang(snap: PublicPortalSnapshot | null, lang: string): boolean {
  if (!snap) return false;
  if (!snap.lang) return true;
  const a = snap.lang.toLowerCase().startsWith("zh") ? "zh-CN" : "en";
  const b = lang.toLowerCase().startsWith("zh") ? "zh-CN" : "en";
  return a === b;
}

function usePublicResource<T>(
  path: string | null,
  lang: string,
  initial: T | undefined,
): PublicLoadState<T> {
  const [state, setState] = useState<PublicLoadState<T>>(() =>
    initial !== undefined ? { status: "ready", data: initial } : path ? { status: "loading" } : { status: "missing" },
  );

  useEffect(() => {
    if (!path) {
      setState({ status: "missing" });
      return;
    }
    if (initial !== undefined) {
      setState({ status: "ready", data: initial });
    } else {
      setState({ status: "loading" });
    }
    const controller = new AbortController();
    void fetchPublic<T>(path, lang, controller.signal).then((res) => {
      if (controller.signal.aborted) return;
      if (res.ok) setState({ status: "ready", data: res.data });
      else if (res.status === 404) setState({ status: "missing" });
      else setState({ status: "error", reason: res.reason });
    }).catch(() => {
      if (!controller.signal.aborted && initial === undefined) {
        setState({ status: "missing" });
      }
    });
    return () => controller.abort();
  }, [path, lang, initial]);

  return state;
}

export function usePublicSite(lang: string): PublicLoadState<PublicPortalSiteView> {
  const snap = readPublicSnapshot();
  const initial = snapshotMatchesLang(snap, lang) ? snap?.site : undefined;
  return usePublicResource<PublicPortalSiteView>("/v1/public/portal/site", lang, initial);
}

export function usePublicPage(slug: string, lang: string): PublicLoadState<PublicPortalPageView> {
  const snap = readPublicSnapshot();
  const initial = snapshotMatchesLang(snap, lang) && snap?.page && (!slug || snap.page.slug === slug) ? snap.page : undefined;
  const target = slug ? `/v1/public/portal/pages/${encodeURIComponent(slug)}` : "/v1/public/portal/pages/home";
  return usePublicResource<PublicPortalPageView>(target, lang, initial);
}

export function usePublicDocs(lang: string): PublicLoadState<PublicPortalDocsIndexView> {
  const snap = readPublicSnapshot();
  const initial = snapshotMatchesLang(snap, lang) ? snap?.docsIndex : undefined;
  return usePublicResource<PublicPortalDocsIndexView>("/v1/public/portal/docs", lang, initial);
}

export function usePublicArticle(space: string, slug: string, lang: string): PublicLoadState<PublicPortalArticleView> {
  const snap = readPublicSnapshot();
  const initial = snapshotMatchesLang(snap, lang) && snap?.article && snap.article.spaceSlug === space && snap.article.slug === slug
    ? snap.article
    : undefined;
  const target = space && slug ? `/v1/public/portal/docs/${encodeURIComponent(space)}/${encodeURIComponent(slug)}` : null;
  return usePublicResource<PublicPortalArticleView>(target, lang, initial);
}

export async function searchPublicPortal(query: string, lang: string): Promise<PublicPortalSearchAnswer> {
  const trimmed = query.trim();
  if (!trimmed) return { query: "", hits: [] };
  const response = await fetch(withQuery("/v1/public/portal/search", { q: trimmed, lang }), {
    headers: { "accept-language": lang || navigator.language || "zh-CN" },
  });
  const payload = await response.json().catch(() => ({ query: trimmed, hits: [] }));
  if (!response.ok) {
    throw refusal(response.status, payload);
  }
  return payload as PublicPortalSearchAnswer;
}

export async function submitPublicInquiry(
  input: PublicPortalInquiryInput,
  idempotencyKey: string,
  lang: string,
): Promise<PublicPortalInquiryAnswer> {
  const headers: Record<string, string> = {
    "content-type": "application/json",
    "accept-language": lang || navigator.language || "zh-CN",
    "Idempotency-Key": idempotencyKey,
  };
  const tenant = tenantParam();
  if (tenant) headers["Platform-Tenant"] = tenant;
  const response = await fetch(withQuery("/v1/public/portal/inquiries"), {
    method: "POST",
    headers,
    body: JSON.stringify(input),
  });
  const payload = await response.json().catch(() => ({}));
  if (!response.ok) {
    throw refusal(response.status, payload);
  }
  return payload as PublicPortalInquiryAnswer;
}

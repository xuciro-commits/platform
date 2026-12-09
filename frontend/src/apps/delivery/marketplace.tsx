import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Grid } from "@astryxdesign/core/Grid";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { MoreMenu } from "@astryxdesign/core/MoreMenu";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Selector } from "@astryxdesign/core/Selector";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useEffect, useMemo, useRef, useState } from "react";
import { type Api, request, reread, useRead, reasonOf } from "../../host";
import { t } from "../../i18n";
import { navigate, useSearch } from "../../router";
import { PageTitle, useGutter } from "../../pages/frame";
import { PackageCard, kindLabel, kindPlace, packageKinds, listingLabel, sourceMeta } from "../../pages/PackageCard";
import { marketProducts, matchesMarketVersion, marketStatus, marketRepresentative, localVersion, orderedMarketVersions, activeInstallation, packageInstallIntent, type MarketVersion, type VersionSelection } from "../../pages/packageMarket";
import { PackageImportWizard } from "../../pages/PackageImportWizard";
import { PackageLibraryManager } from "../../pages/PackageLibraryManager";
import { PackageReview } from "../../pages/PackageReview";
import { JUST_INSTALLED_KEY } from "./installations";

type Tab = "all" | "available" | "updates" | "installed";

const LIBRARY_TTL_MS = 5 * 60 * 1000;

const styles = stylex.create({
  surface: { backgroundColor: colorVars["--color-background-surface"] },
});

function libraryNeedsRefresh(lib: Api.PackageLibraryView) {
  if (lib.status === "pending" || lib.status === "stale") return true;
  if (lib.status !== "ready") return false;
  const fetched = Date.parse(lib.fetchedAt ?? "");
  return !Number.isFinite(fetched) || Date.now() - fetched > LIBRARY_TTL_MS;
}

function finishInstall(installedIds?: string[]) {
  try {
    if (installedIds?.length) sessionStorage.setItem(JUST_INSTALLED_KEY, JSON.stringify(installedIds));
    else sessionStorage.removeItem(JUST_INSTALLED_KEY);
  } catch {}
  navigate("/delivery/installations");
}

export default function Marketplace() {
  const packages = useRead<Api.PackageView[]>("/v1/packages");
  const libraries = useRead<Api.PackageLibraryView[]>("/v1/packages/libraries");
  const [selected, setSelected] = useState<MarketVersion>();
  const [importing, setImporting] = useState(false);
  const [managingLibraries, setManagingLibraries] = useState(false);
  const [tab, setTab] = useState<Tab>("all");
  const [source, setSource] = useState("all");
  const [industry, setIndustry] = useState("all");
  const [domain, setDomain] = useState("all");
  const initialSearch = useSearch();
  const [kind, setKind] = useState(() => new URLSearchParams(initialSearch).get("kind") || "all");
  const [stage, setStage] = useState("all");
  const [query, setQuery] = useState("");
  const gutter = useGutter();
  const rows = packages.status === "ready" ? packages.data : [];
  const autoSynced = useRef(false);
  const [syncFailure, setSyncFailure] = useState("");
  const libraryName = (lib: Api.PackageLibraryView) => (lib.builtin ? t("Official library") : (lib.title || lib.url));

  const refreshLibraries = () => {
    setSyncFailure("");
    void request<Api.PackageLibraryView[]>("/v1/packages/libraries/refresh", { body: {} })
      .then(() => reread())
      .catch((problem) => setSyncFailure(reasonOf(problem)));
  };

  useEffect(() => {
    if (autoSynced.current || libraries.status !== "ready") return;
    if (!libraries.data.some(libraryNeedsRefresh)) return;
    autoSynced.current = true;
    refreshLibraries();
  }, [libraries]);

  const products = useMemo(() => packages.status === "ready" ? marketProducts(rows, libraries.status === "ready" ? libraries.data : []) : [], [packages.status, rows, libraries]);
  const facets = useMemo(() => {
    const industries = new Set<string>();
    const domains = new Set<string>();
    for (const product of products) for (const version of product.versions) {
      version.entry?.listing?.industries?.forEach(value => industries.add(value));
      (version.entry?.listing?.domains ?? version.entry?.listing?.capabilities)?.forEach(value => domains.add(value));
    }
    return { industries: [...industries].sort(), domains: [...domains].sort() };
  }, [products]);
  const classified = industry !== "all" || domain !== "all" || stage !== "all";
  const filtered = useMemo(() => products.flatMap(product => {
    const matches = product.versions.filter(version => matchesMarketVersion(version, { source, kind, industry, domain, stage, query }));
    if (!matches.length) return [];
    return [{ product, matches, status: marketStatus(product, matches) }];
  }), [products, source, kind, industry, domain, stage, query]);
  const counts = {
    all: filtered.length,
    available: filtered.filter(row => row.status === "available").length,
    updates: filtered.filter(row => row.status === "updates").length,
    installed: filtered.filter(row => Boolean(activeInstallation(row.product))).length,
  };
  const visible = filtered.flatMap(({ product, matches, status }) => {
    if (tab === "installed" ? !activeInstallation(product) : tab !== "all" && status !== tab) return [];
    const candidate = marketRepresentative(product, matches, tab === "installed");
    return candidate ? [{ product, candidate, status: tab === "installed" ? "installed" as const : status }] : [];
  });
  const modeOf = (view: Api.PackageView): "install" | "manage" =>
    packageInstallIntent(view) ? "install" : "manage";
  const totalVisible = visible.length;
  const hasActiveFilter = Boolean(query.trim() || source !== "all" || kind !== "all" || classified || tab !== "all");
  const clearFilters = () => {
    setQuery("");
    setSource("all");
    setKind("all");
    setIndustry("all");
    setDomain("all");
    setStage("all");
    setTab("all");
    if (initialSearch) void navigate("/delivery/marketplace", null, true);
  };
  const failedLibraries = libraries.status === "ready" ? libraries.data.filter((lib) => lib.status === "error") : [];
  const libraryProblem = syncFailure || failedLibraries.map((lib) => (lib.error ? `${libraryName(lib)}: ${lib.error}` : libraryName(lib))).join(" · ");
  const selectedProduct = selected && products.find(product => product.id === selected.id);
  const versions = selectedProduct ? orderedMarketVersions(selectedProduct.versions) : [];
  const versionSelection: VersionSelection | undefined = selected && versions.length > 1 ? {
    value: selected.key,
    options: versions.map(version => ({
      value: version.key,
      label: `${version.version} · ${localVersion(version)
        ? sourceMeta(version.view.source, version.view.origin).label + (modeOf(version.view) === "manage" ? " · " + t("Installed") : "")
        : libraryName(version.library) + " · " + version.entry.sha256.replace("sha256:", "").slice(0, 12)}`,
    })),
    onChange: key => { const next = versions.find(version => version.key === key); if (next) setSelected(next); },
  } : undefined;

  return (
    <>
      <Layout
        height="fill"
        xstyle={styles.surface}
        header={
          <LayoutHeader padding={gutter} hasDivider>
            <VStack gap={4}>
              <PageTitle
                title={t("Marketplace")}
                actions={
                  <HStack gap={2} vAlign="center">
                    <Button label={t("Manage library")} variant="secondary" size="sm" onClick={() => setManagingLibraries(true)} />
                    <MoreMenu
                      label={t("More actions")}
                      alignment="end"
                      items={[
                        { id: "refresh-libraries", label: t("Refresh all"), onClick: refreshLibraries },
                        { id: "import-package", label: t("Install from URL or file"), onClick: () => { setImporting(true); } },
                      ]}
                    />
                  </HStack>
                }
              >
                <Text type="body" color="secondary">{t("Review versions, dependencies and their installation scope before adding them to this workspace.")}</Text>
              </PageTitle>
              <HStack gap={3} vAlign="center" wrap="wrap">
                <SegmentedControl size="sm" label={t("Filter")} value={tab} onChange={(next) => setTab(next as Tab)}>
                  <SegmentedControlItem value="all" label={`${t("All")} ${counts.all}`} />
                  <SegmentedControlItem value="available" label={`${t("Available")} ${counts.available}`} />
                  <SegmentedControlItem value="updates" label={`${t("Updates")} ${counts.updates}`} />
                  <SegmentedControlItem value="installed" label={`${t("Installed")} ${counts.installed}`} />
                </SegmentedControl>
                <StackItem size="fill" />
                <HStack gap={2} vAlign="center" wrap="wrap">
                  <Selector
                    label={t("Source filter")}
                    isLabelHidden
                    value={source}
                    onChange={setSource}
                    options={[
                      { value: "all", label: t("All sources") },
                      { value: "index", label: t("Built-in index") },
                      { value: "official", label: t("Official library") },
                      { value: "third-party", label: t("Third-party library") },
                      { value: "product", label: t("Product version") },
                      { value: "imported", label: t("Local library") },
                      { value: "installed", label: t("Installed") },
                    ]}
                  />
                  <Selector
                    label={t("Kind filter")}
                    isLabelHidden
                    value={kind}
                    onChange={setKind}
                    options={[{ value: "all", label: t("All kinds") }, ...packageKinds.map((value) => ({ value, label: kindLabel(value) }))]}
                  />
                  <Selector
                    label={t("Industry filter")}
                    isLabelHidden
                    value={industry}
                    onChange={setIndustry}
                    options={[{ value: "all", label: t("All industries") }, ...facets.industries.map((value) => ({ value, label: listingLabel(value) }))]}
                  />
                  <Selector
                    label={t("Domain filter")}
                    isLabelHidden
                    value={domain}
                    onChange={setDomain}
                    options={[{ value: "all", label: t("All domains") }, ...facets.domains.map((value) => ({ value, label: listingLabel(value) }))]}
                  />
                  <Selector
                    label={t("Stage filter")}
                    isLabelHidden
                    value={stage}
                    onChange={setStage}
                    options={[
                      { value: "all", label: t("All stages") },
                      { value: "stable", label: t("Stable packages") },
                      { value: "preview", label: t("Preview packages") },
                      { value: "test", label: t("Test packages") },
                    ]}
                  />
                  <TextInput
                    label={t("Search")}
                    isLabelHidden
                    placeholder={t("Search packages…")}
                    value={query}
                    onChange={setQuery}
                  />
                </HStack>
              </HStack>
            </VStack>
          </LayoutHeader>
        }
        content={
          <LayoutContent padding={gutter} role="main">
            <VStack gap={5}>
              {libraryProblem && (
                <Banner
                  status="warning"
                  title={t("Some package libraries could not be synced. Retry from Manage library.")}
                  description={libraryProblem}
                  endContent={
                    <HStack gap={2} vAlign="center">
                      <Button label={t("Refresh all")} variant="ghost" size="sm" onClick={refreshLibraries} />
                      <Button label={t("Manage library")} variant="secondary" size="sm" onClick={() => setManagingLibraries(true)} />
                    </HStack>
                  }
                />
              )}
              {kind !== "all" && kindPlace(kind) && (
                <Banner status="info" title={kindLabel(kind)} description={kindPlace(kind)} />
              )}
              {packages.status === "loading" && (
                <Grid columns={{ minWidth: 320, repeat: "fit" }} gap={4}>
                  {[0, 1, 2].map((index) => <Skeleton key={index} height={156} index={index} />)}
                </Grid>
              )}
              {packages.status === "error" && (
                <Banner
                  status="error"
                  title={t("This list could not be loaded")}
                  description={packages.reason || t("Reload the page to try again.")}
                  endContent={<Button label={t("Retry")} variant="ghost" size="sm" onClick={reread} />}
                />
              )}
              {packages.status === "refused" && (
                <EmptyState
                  headingLevel={2}
                  title={t("You cannot see this list")}
                  description={packages.reason || t("Ask an administrator of this workspace for access.")}
                />
              )}
              {packages.status === "ready" && totalVisible === 0 && (
                <EmptyState
                  headingLevel={2}
                  title={!hasActiveFilter && products.length === 0 ? t("No package versions are available.") : t("No matches")}
                  description={!hasActiveFilter && products.length === 0 ? t("Review versions, dependencies and their installation scope before adding them to this workspace.") : t("Try a different search.")}
                  actions={
                    hasActiveFilter ? (
                      <Button label={t("Clear all")} variant="secondary" onClick={clearFilters} />
                    ) : (
                      <HStack gap={2} wrap="wrap">
                        <Button label={t("Manage library")} variant="primary" onClick={() => setManagingLibraries(true)} />
                        <Button label={t("Install from URL or file")} variant="secondary" onClick={() => { setImporting(true); }} />
                      </HStack>
                    )
                  }
                />
              )}
              {packages.status !== "loading" && totalVisible > 0 && (
                <Grid columns={{ minWidth: 320, repeat: "fit" }} gap={4} role="list">
                  {visible.map(({ product, candidate, status }) => (
                    <PackageCard key={product.id} product={product} candidate={candidate} status={status} onSelect={() => setSelected(candidate)} />
                  ))}
                </Grid>
              )}
              <Text type="supporting" color="secondary">
                {t("Packages are immutable declarative artifacts. No package code runs on the server, and installing never grants data or action permissions.")}
              </Text>
            </VStack>
          </LayoutContent>
        }
      />
      {selected && localVersion(selected) && (
        <PackageReview
          key={selected.key}
          view={selected.view}
          mode={modeOf(selected.view)}
          versionSelection={versionSelection}
          close={() => setSelected(undefined)}
          done={(installedIds) => { setSelected(undefined); finishInstall(installedIds); }}
        />
      )}
      {(importing || (selected && !localVersion(selected))) && (
        <PackageImportWizard
          key={selected?.key ?? "manual"}
          initialSource={selected && !localVersion(selected) ? { url: selected.entry.url, sha256: selected.entry.sha256 } : undefined}
          versionSelection={versionSelection}
          onClose={() => { setImporting(false); setSelected(undefined); }}
          onDone={(installedIds) => { setImporting(false); setSelected(undefined); finishInstall(installedIds); }}
        />
      )}
      {managingLibraries && (
        <PackageLibraryManager onClose={() => { setManagingLibraries(false); setSyncFailure(""); }} />
      )}
    </>
  );
}

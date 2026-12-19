import { Button } from "@astryxdesign/core/Button";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Layout, LayoutContent, LayoutHeader, Stack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Selector } from "@astryxdesign/core/Selector";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { XMarkIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { ReactFlowProvider } from "@xyflow/react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import { useSearch } from "../router";
import { ErCanvasViewport } from "./ErCanvasViewport";
import { ErGraphInspector } from "./ErGraphInspector";
import { buildGraphProjection } from "./erGraphLayout";
import {
  buildErCatalog,
  type ErDensity,
  type ErDirection,
  type ErViewMode,
} from "./erGraphModel";
import { PageTitle, useGutter } from "./frame";

const styles = stylex.create({
  workspaceShell: {
    width: "100%",
    height: "100%",
    minHeight: 540,
    overflow: "hidden",
    boxSizing: "border-box",
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-container"],
    backgroundColor: colorVars["--color-background-body"],
  },
  canvasPane: {
    position: "relative",
    height: "100%",
    minWidth: 0,
    minHeight: 520,
  },
  domainSelectorBox: { width: 224, maxWidth: "100%" },
  focusSelectorBox: { width: 244, maxWidth: "100%" },
  searchBox: { width: 220, maxWidth: "100%" },
});

export function EnterpriseErGraphPage() {
  const gutter = useGutter();
  const searchStr = useSearch();
  const initialParams = useMemo(() => new URLSearchParams(searchStr), []);

  const entities = useRead<Api.EntityInfo[]>("/v1/entities");
  const applications = useRead<Api.ApplicationView[]>("/v1/applications");
  const actions = useRead<Api.Action[]>("/v1/actions");
  const metamodel = useRead<{ contracts?: { stereotype?: string }[] }>("/v1/enterprise-metamodel");

  const [mode, setMode] = useState<ErViewMode>(() => {
    const m = initialParams.get("mode");
    return m === "domain" || m === "focus" || m === "galaxy" ? m : "galaxy";
  });
  const [domain, setDomain] = useState(() => initialParams.get("domain") || "all");
  const [focusType, setFocusType] = useState(() => initialParams.get("focus") || "");
  const [hops, setHops] = useState<1 | 2>(() => (initialParams.get("hops") === "2" ? 2 : 1));
  const [query, setQuery] = useState(() => initialParams.get("q") || "");
  const [density, setDensity] = useState<ErDensity>("standard");
  const [direction, setDirection] = useState<ErDirection>("RIGHT");
  const [showAnchors, setShowAnchors] = useState(true);
  const [showMinimap, setShowMinimap] = useState(false);
  const [selectedId, setSelectedId] = useState("");
  const [expandedIds, setExpandedIds] = useState<Set<string>>(() => new Set());

  const entityList = entities.status === "ready" ? entities.data : null;
  const appList = applications.status === "ready" ? applications.data : null;
  const actionList = actions.status === "ready" ? actions.data : null;

  const catalog = useMemo(() => {
    if (!entityList) return null;
    return buildErCatalog(entityList, appList ?? [], actionList ?? []);
  }, [entityList, appList, actionList]);

  useEffect(() => {
    if (!catalog) return;
    if (mode === "focus" && (!focusType || !catalog.entitiesByType.has(focusType))) {
      const preferredDomain = domain !== "all" ? catalog.domainsById.get(domain) : catalog.domains[0];
      const fallbackFocus = preferredDomain?.hubTypes[0] ?? [...catalog.entitiesByType.keys()][0] ?? "";
      if (fallbackFocus) {
        setFocusType(fallbackFocus);
        setSelectedId(fallbackFocus);
      }
    }
  }, [catalog, mode, focusType, domain]);

  useEffect(() => {
    const next = new URLSearchParams();
    if (mode !== "galaxy") next.set("mode", mode);
    if (domain !== "all") next.set("domain", domain);
    if (mode === "focus" && focusType) next.set("focus", focusType);
    if (mode === "focus" && hops === 2) next.set("hops", "2");
    if (query.trim()) next.set("q", query.trim());
    const qs = next.toString();
    const targetUrl = qs ? `${location.pathname}?${qs}` : location.pathname;
    if (location.pathname + location.search !== targetUrl) {
      history.replaceState(history.state, "", targetUrl);
    }
  }, [mode, domain, focusType, hops, query]);

  const projection = useMemo(() => {
    if (!catalog) return null;
    return buildGraphProjection(catalog, {
      mode,
      domain,
      focusType,
      hops,
      query,
      density,
      showAnchors,
      expandedIds,
      direction,
    });
  }, [catalog, mode, domain, focusType, hops, query, density, showAnchors, expandedIds, direction]);

  const handleToggleExpand = useCallback((entityType: string) => {
    setExpandedIds((prev) => {
      const next = new Set(prev);
      if (next.has(entityType)) next.delete(entityType);
      else next.add(entityType);
      return next;
    });
  }, []);

  const handleEnterDomain = useCallback((domainId: string) => {
    setDomain(domainId);
    setMode("domain");
    setQuery("");
    setSelectedId("");
  }, []);

  const handleFocusEntity = useCallback(
    (entityType: string) => {
      const ent = catalog?.entitiesByType.get(entityType);
      if (ent) setDomain(ent.domainId);
      setFocusType(entityType);
      setMode("focus");
      setSelectedId(entityType);
    },
    [catalog],
  );

  const handleSelectFromInspector = useCallback(
    (entityType: string) => {
      if (!projection) return;
      if (projection.nodes.some((n) => n.id === entityType)) setSelectedId(entityType);
      else handleFocusEntity(entityType);
    },
    [projection, handleFocusEntity],
  );

  const handleModeChange = (nextMode: ErViewMode) => {
    if (!catalog) return;
    if (nextMode === "galaxy") {
      setMode("galaxy");
      setDomain("all");
      setQuery("");
      setSelectedId("");
      return;
    }
    if (nextMode === "domain") {
      setMode("domain");
      if (domain === "all") {
        const picked = selectedId.startsWith("domain:")
          ? selectedId.slice("domain:".length)
          : catalog.entitiesByType.get(selectedId)?.domainId;
        setDomain(picked || catalog.domains[0]?.id || "all");
      }
      return;
    }
    const candidate =
      (!selectedId.startsWith("domain:") && catalog.entitiesByType.has(selectedId) ? selectedId : "") ||
      (focusType && catalog.entitiesByType.has(focusType) ? focusType : "") ||
      (domain !== "all" ? catalog.domainsById.get(domain)?.hubTypes[0] : "") ||
      catalog.domains[0]?.hubTypes[0] ||
      "";
    if (candidate) handleFocusEntity(candidate);
  };

  const inspectedEntity = useMemo(() => {
    if (!catalog || !selectedId || selectedId.startsWith("domain:")) return undefined;
    return catalog.entitiesByType.get(selectedId);
  }, [catalog, selectedId]);

  const inspectedDomain = useMemo(() => {
    if (!catalog || !selectedId.startsWith("domain:")) return undefined;
    return catalog.domainsById.get(selectedId.slice("domain:".length));
  }, [catalog, selectedId]);

  const domainOptions = useMemo(() => {
    if (!catalog) return [{ value: "all", label: t("All domains") }];
    return [
      { value: "all", label: `${t("All domains")} (${catalog.totalEntities})` },
      ...catalog.domains.map((d) => ({ value: d.id, label: `${d.title} (${d.entityTypes.length})` })),
    ];
  }, [catalog]);

  const entityOptions = useMemo(() => {
    if (!catalog) return [];
    return [...catalog.entitiesByType.values()]
      .sort((a, b) => a.domainTitle.localeCompare(b.domainTitle) || b.centrality - a.centrality)
      .map((ent) => ({ value: ent.type, label: `${ent.title} (${ent.domainTitle})` }));
  }, [catalog]);

  const contractCount = metamodel.status === "ready" ? (metamodel.data.contracts?.length ?? 0) : 0;
  const effectiveMode = projection?.effectiveMode ?? mode;

  return (
    <Layout
      height="fill"
      header={
        <LayoutHeader padding={gutter} hasDivider>
          <VStack gap={2}>
            <HStack justify="between" vAlign="end" gap={3} wrap="wrap">
              <PageTitle title={t("Enterprise ontology map")}>
                <Text type="body" color="secondary">
                  {t("Visual entity-relationship topology across all business domains, shared interfaces and reference links.")}
                </Text>
              </PageTitle>
              {catalog && (
                <Text type="supporting" color="secondary" hasTabularNumbers>
                  {contractCount > 0
                    ? `${catalog.domains.length} ${t("Domains")} · ${catalog.totalEntities} ${t("Object types")} · ${catalog.totalRelations} ${t("Relationships")} · ${contractCount} ${t("Capability contracts")}`
                    : `${catalog.domains.length} ${t("Domains")} · ${catalog.totalEntities} ${t("Object types")} · ${catalog.totalRelations} ${t("Relationships")}`}
                </Text>
              )}
            </HStack>

            <HStack gap={2} vAlign="center" wrap="wrap">
              <SegmentedControl label={t("Mode")} size="sm" value={effectiveMode} onChange={(next) => handleModeChange(next as ErViewMode)}>
                <SegmentedControlItem value="galaxy" label={t("Domain galaxy")} />
                <SegmentedControlItem value="domain" label={t("Domain ER")} />
                <SegmentedControlItem value="focus" label={t("Lineage focus")} />
              </SegmentedControl>

              <Stack xstyle={styles.domainSelectorBox}>
                <Selector
                  label={t("Domain")}
                  isLabelHidden
                  hasSearch
                  value={domain}
                  onChange={(next) => {
                    setDomain(next);
                    if (next === "all") {
                      if (!query.trim()) setMode("galaxy");
                    } else {
                      setMode("domain");
                    }
                    setSelectedId("");
                  }}
                  options={domainOptions}
                />
              </Stack>

              {effectiveMode === "focus" && entityOptions.length > 0 && (
                <>
                  <Stack xstyle={styles.focusSelectorBox}>
                    <Selector label={t("Object")} isLabelHidden hasSearch value={focusType} onChange={handleFocusEntity} options={entityOptions} />
                  </Stack>
                  <SegmentedControl label={t("Level")} size="sm" value={String(hops)} onChange={(next) => setHops(next === "2" ? 2 : 1)}>
                    <SegmentedControlItem value="1" label={t("1 hop")} />
                    <SegmentedControlItem value="2" label={t("2 hops")} />
                  </SegmentedControl>
                </>
              )}

              {effectiveMode !== "focus" && (
                <HStack gap={1} vAlign="center">
                  <Stack xstyle={styles.searchBox}>
                    <TextInput
                      label={t("Search")}
                      isLabelHidden
                      value={query}
                      onChange={(val) => {
                        setQuery(val);
                        if (val.trim() && mode === "galaxy") setMode("domain");
                      }}
                      placeholder={t("Search objects or fields…")}
                    />
                  </Stack>
                  {query.trim().length > 0 && (
                    <IconButton
                      label={t("Reset")}
                      tooltip={t("Reset")}
                      variant="ghost"
                      size="sm"
                      icon={<Icon icon={XMarkIcon} size="sm" />}
                      onClick={() => {
                        setQuery("");
                        if (domain === "all") setMode("galaxy");
                      }}
                    />
                  )}
                </HStack>
              )}

              <StackItem size="fill" />

              {effectiveMode !== "galaxy" && (
                <HStack gap={1.5} vAlign="center" wrap="wrap">
                  {effectiveMode === "domain" && domain !== "all" && (
                    <ToggleButton size="sm" label={t("Cross-domain anchors")} isPressed={showAnchors} onPressedChange={setShowAnchors} />
                  )}
                  <SegmentedControl label={t("Appearance")} size="sm" value={density} onChange={(next) => setDensity(next as ErDensity)}>
                    <SegmentedControlItem value="compact" label={t("Compact")} />
                    <SegmentedControlItem value="standard" label={t("Standard")} />
                    <SegmentedControlItem value="all" label={t("All fields")} />
                  </SegmentedControl>
                </HStack>
              )}
            </HStack>
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {entities.status === "loading" && <Skeleton height={540} />}
          {catalog && projection && projection.nodes.length === 0 && (
            <EmptyState
              headingLevel={2}
              title={t("No matching object types")}
              description={t("Choose another domain or clear your search filter.")}
              actions={
                <Button
                  label={t("Reset")}
                  variant="secondary"
                  onClick={() => {
                    setQuery("");
                    setDomain("all");
                    setMode("galaxy");
                  }}
                />
              }
            />
          )}
          {catalog && projection && projection.nodes.length > 0 && (
            <ReactFlowProvider>
              <HStack gap={0} xstyle={styles.workspaceShell}>
                <StackItem size="fill" xstyle={styles.canvasPane}>
                  <ErCanvasViewport
                    catalog={catalog}
                    nodeSpecs={projection.nodes}
                    edgeSpecs={projection.edges}
                    effectiveMode={effectiveMode}
                    domain={domain}
                    focusType={focusType}
                    direction={direction}
                    selectedId={selectedId}
                    showMinimap={showMinimap}
                    onToggleDirection={() => setDirection((prev) => (prev === "RIGHT" ? "DOWN" : "RIGHT"))}
                    onToggleMinimap={() => setShowMinimap((prev) => !prev)}
                    onSelectNode={setSelectedId}
                    onClearSelection={() => setSelectedId("")}
                    onEnterDomain={handleEnterDomain}
                    onFocusEntity={handleFocusEntity}
                    onBackToGalaxy={() => {
                      setDomain("all");
                      setQuery("");
                      setMode("galaxy");
                      setSelectedId("");
                    }}
                    onBackToDomain={(domainId) => {
                      setDomain(domainId);
                      setMode("domain");
                    }}
                    onToggleExpand={handleToggleExpand}
                  />
                </StackItem>
                {(inspectedEntity || inspectedDomain) && (
                  <ErGraphInspector
                    catalog={catalog}
                    entitySummary={inspectedEntity}
                    domainSummary={inspectedDomain}
                    effectiveMode={effectiveMode}
                    focusType={focusType}
                    onClose={() => setSelectedId("")}
                    onSelectEntity={handleSelectFromInspector}
                    onFocusEntity={handleFocusEntity}
                    onEnterDomain={handleEnterDomain}
                  />
                )}
              </HStack>
            </ReactFlowProvider>
          )}
        </LayoutContent>
      }
    />
  );
}

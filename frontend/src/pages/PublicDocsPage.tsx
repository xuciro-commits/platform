import { Collapsible } from "@astryxdesign/core/Collapsible";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { createMarkdownHeadingLinks } from "@astryxdesign/core/Markdown/plugins";
import { Button } from "@astryxdesign/core/Button";
import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Divider } from "@astryxdesign/core/Divider";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Markdown } from "@astryxdesign/core/Markdown";
import { Outline, useOutlineFromMarkdown } from "@astryxdesign/core/Outline";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { borderVars, colorVars, radiusVars, spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import {
  ArrowDownTrayIcon,
  ArrowUpRightIcon,
  CheckIcon,
  ClipboardDocumentIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useEffect, useMemo, useState } from "react";
import {
  type PublicPortalDocSpaceView,
  type PublicPortalDocTreeItem,
  usePublicArticle,
  usePublicDocs,
  usePublicSite,
} from "../host";
import { dateText, t, useLocale } from "../i18n";
import { navigate } from "../router";
import { PublicShell } from "./PublicShell";

const styles = stylex.create({
  docsGrid: {
    display: "grid",
    gridTemplateColumns: {
      default: "minmax(0, 1fr)",
      "@media (min-width: 800px)": "14rem minmax(0, 1fr)",
      "@media (min-width: 1120px)": "14rem minmax(0, 1fr) 12rem",
    },
    gap: spacingVars["--spacing-8"],
    width: "100%",
    alignItems: "start",
  },
  sidebar: {
    position: "sticky",
    top: spacingVars["--spacing-6"],
    maxHeight: "calc(100dvh - 8rem)",
    overflowY: "auto",
  },
  article: {
    maxWidth: "76ch",
    width: "100%",
    marginInline: "auto",
    minWidth: 0,
  },
  wide: { width: "100%", minWidth: 0 },
  treeChild: {
    paddingInlineStart: spacingVars["--spacing-3"],
  },
  treeRow: {
    width: "100%",
    borderRadius: radiusVars["--radius-element"],
  },
  treeRowActive: {
    width: "100%",
    borderRadius: radiusVars["--radius-element"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  prevNextWrap: {
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
  },
});

const plugins = [createMarkdownHeadingLinks({ headingIdPrefix: "article" })];

type ReadingLayout = "standard" | "wide" | "compact";
type RenderMode = "rendered" | "markdown";

const LAYOUT_STORAGE_KEY = "platform:docs-layout";

function readStoredLayout(): ReadingLayout {
  if (typeof window === "undefined") return "standard";
  const saved = window.localStorage.getItem(LAYOUT_STORAGE_KEY);
  if (saved === "standard" || saved === "wide" || saved === "compact") return saved;
  return "standard";
}

function flattenArticles(spaces: PublicPortalDocSpaceView[]): PublicPortalDocTreeItem[] {
  const flat: PublicPortalDocTreeItem[] = [];
  const walk = (nodes: PublicPortalDocTreeItem[]) => {
    for (const n of nodes) {
      flat.push(n);
      if (n.children && n.children.length > 0) walk(n.children);
    }
  };
  for (const sp of spaces) walk(sp.articles);
  return flat;
}

function filterTreeNodes(nodes: PublicPortalDocTreeItem[], q: string): PublicPortalDocTreeItem[] {
  if (!q) return nodes;
  const out: PublicPortalDocTreeItem[] = [];
  for (const node of nodes) {
    const kids = node.children ? filterTreeNodes(node.children, q) : [];
    const hit =
      node.title.toLowerCase().includes(q) ||
      (node.summary ?? "").toLowerCase().includes(q) ||
      node.slug.toLowerCase().includes(q);
    if (hit || kids.length > 0) {
      out.push({ ...node, children: kids });
    }
  }
  return out;
}

function firstArticleInSpaces(spaces: PublicPortalDocSpaceView[], preferredSpace?: string): { space: string; slug: string } | null {
  const ordered = preferredSpace
    ? [...spaces].sort((a, b) => (a.slug === preferredSpace ? -1 : b.slug === preferredSpace ? 1 : 0))
    : spaces;
  for (const sp of ordered) {
    if (sp.articles.length > 0) {
      return { space: sp.slug, slug: sp.articles[0].slug };
    }
  }
  return null;
}

function DocTreeBranch({
  nodes,
  activeSpace,
  activeSlug,
  nested = false,
}: {
  nodes: PublicPortalDocTreeItem[];
  activeSpace: string;
  activeSlug: string;
  nested?: boolean;
}) {
  return (
    <VStack gap={0.5} width="100%" xstyle={nested ? styles.treeChild : undefined}>
      {nodes.map((node) => {
        const isCurrent = node.spaceSlug === activeSpace && node.slug === activeSlug;
        return (
          <VStack key={node.id} gap={0.5} width="100%">
            <HStack
              paddingBlock={1}
              paddingInline={2}
              xstyle={isCurrent ? styles.treeRowActive : styles.treeRow}
            >
              <Link href={`/docs/${encodeURIComponent(node.spaceSlug)}/${encodeURIComponent(node.slug)}`} isStandalone>
                <Text
                  type="body"
                  weight={isCurrent ? "semibold" : "normal"}
                  color={isCurrent ? "primary" : "secondary"}
                  maxLines={1}
                >
                  {node.title}
                </Text>
              </Link>
            </HStack>
            {node.children && node.children.length > 0 ? (
              <DocTreeBranch
                nodes={node.children}
                activeSpace={activeSpace}
                activeSlug={activeSlug}
                nested
              />
            ) : null}
          </VStack>
        );
      })}
    </VStack>
  );
}

export function PublicDocsPage({ space = "", slug = "" }: { space?: string; slug?: string }) {
  const locale = useLocale();
  const siteState = usePublicSite(locale);
  const docsState = usePublicDocs(locale);
  const [treeFilter, setTreeFilter] = useState("");
  const [renderMode, setRenderMode] = useState<RenderMode>("rendered");
  const [readingLayout, setReadingLayout] = useState<ReadingLayout>(readStoredLayout);
  const [copied, setCopied] = useState(false);

  const fallbackTarget = useMemo(() => {
    if (docsState.status !== "ready") return null;
    return firstArticleInSpaces(docsState.data.spaces, space || (siteState.status === "ready" ? siteState.data.defaultDocSpace : undefined));
  }, [docsState, space, siteState]);

  const activeSpace = space && slug ? space : (fallbackTarget?.space ?? "");
  const activeSlug = space && slug ? slug : (fallbackTarget?.slug ?? "");
  const articleState = usePublicArticle(activeSpace, activeSlug, locale);

  const articleBody = articleState.status === "ready" ? articleState.data.body : "";
  const outlineItems = useOutlineFromMarkdown(articleBody, { plugins });
  const mobile = useMediaQuery("(max-width: 799px)");
  const rails = useMediaQuery("(min-width: 1120px)");

  const fullMarkdownSource = useMemo(() => {
    if (articleState.status !== "ready") return "";
    const parts = [`# ${articleState.data.title}`];
    if (articleState.data.summary) {
      parts.push("", `> ${articleState.data.summary}`);
    }
    parts.push("", articleState.data.body.trim());
    return parts.join("\n") + "\n";
  }, [articleState]);

  const allFlat = useMemo(() => {
    if (docsState.status !== "ready") return [];
    return flattenArticles(docsState.data.spaces);
  }, [docsState]);

  const currentIdx = allFlat.findIndex((item) => item.spaceSlug === activeSpace && item.slug === activeSlug);
  const prevItem = currentIdx > 0 ? allFlat[currentIdx - 1] : undefined;
  const nextItem = currentIdx >= 0 && currentIdx < allFlat.length - 1 ? allFlat[currentIdx + 1] : undefined;

  useEffect(() => {
    if (articleState.status === "ready") {
      document.title = `${articleState.data.title} - ${t("Docs")}`;
    } else if (siteState.status === "ready") {
      document.title = `${siteState.data.title} - ${t("Docs")}`;
    }
  }, [articleState, siteState]);

  useEffect(() => {
    setRenderMode("rendered");
    setCopied(false);
  }, [activeSpace, activeSlug]);

  const handleLayoutChange = (next: string) => {
    if (next === "standard" || next === "wide" || next === "compact") {
      setReadingLayout(next);
      if (typeof window !== "undefined") {
        window.localStorage.setItem(LAYOUT_STORAGE_KEY, next);
      }
    }
  };

  const handleCopyMarkdown = () => {
    if (!fullMarkdownSource || typeof navigator === "undefined" || !navigator.clipboard) return;
    void navigator.clipboard.writeText(fullMarkdownSource).then(() => {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    });
  };

  if (siteState.status === "missing" || siteState.status === "error") {
    return (
      <EmptyState
        headingLevel={1}
        title={t("Documentation is not published")}
        description={t("Activate a portal site and public documentation space to browse articles.")}
        actions={<Button label={t("Back to home")} variant="primary" href="/welcome" />}
      />
    );
  }

  if (siteState.status === "loading" || docsState.status === "loading") {
    return <Skeleton height={96} />;
  }

  const spaces = docsState.status === "ready" ? docsState.data.spaces : [];
  const filterQuery = treeFilter.trim().toLowerCase();
  const filteredSpaces = spaces
    .map((sp) => ({
      ...sp,
      articles: filterTreeNodes(sp.articles, filterQuery),
    }))
    .filter((sp) => sp.articles.length > 0);

  const navigation = (
    <VStack gap={4} xstyle={mobile ? undefined : styles.sidebar}>
      <TextInput
        isLabelHidden
        label={t("Filter docs")}
        value={treeFilter}
        onChange={setTreeFilter}
        placeholder={t("Filter docs")}
        size="sm"
      />
      {filteredSpaces.length === 0 ? (
        <Text type="supporting" color="secondary">{t("No matching articles")}</Text>
      ) : (
        <VStack gap={5} width="100%">
          {filteredSpaces.map((sp) => (
            <VStack key={sp.id} gap={1.5} width="100%">
              <HStack gap={2} vAlign="center" paddingInline={2}>
                <Text type="supporting" weight="bold" color="secondary">
                  {sp.title}
                </Text>
              </HStack>
              <DocTreeBranch
                nodes={sp.articles}
                activeSpace={activeSpace}
                activeSlug={activeSlug}
              />
            </VStack>
          ))}
        </VStack>
      )}
    </VStack>

  );
  const options = articleState.status === "ready" && (
    <VStack gap={3} hAlign="start">
      <SegmentedControl
        label={t("Article format")}
        value={renderMode}
        onChange={(next) => {
          if (next === "rendered" || next === "markdown") setRenderMode(next);
        }}
        size="sm"
      >
        <SegmentedControlItem value="rendered" label={t("Reading view")} />
        <SegmentedControlItem value="markdown" label={t("Markdown")} />
      </SegmentedControl>
      {renderMode === "rendered" ? (
        <SegmentedControl
          label={t("Typography layout")}
          value={readingLayout}
          onChange={handleLayoutChange}
          size="sm"
        >
          <SegmentedControlItem value="standard" label={t("Standard")} />
          <SegmentedControlItem value="wide" label={t("Wide")} />
          <SegmentedControlItem value="compact" label={t("Compact")} />
        </SegmentedControl>
      ) : null}
      <Button
        label={copied ? t("Copied") : t("Copy Markdown")}
        variant="secondary"
        size="sm"
        icon={<Icon icon={copied ? CheckIcon : ClipboardDocumentIcon} size="sm" />}
        onClick={handleCopyMarkdown}
      />
      {articleState.data.pdfUrl ? (
        <Button
          label={t("Download PDF")}
          variant="secondary"
          size="sm"
          icon={<Icon icon={ArrowDownTrayIcon} size="sm" />}
          href={articleState.data.pdfUrl}
        />
      ) : null}
    </VStack>
  );
  const outline = renderMode === "rendered" && outlineItems.length > 0 && (
    <VStack gap={3}>
      {rails && <Text type="body" weight="semibold">{t("On this page")}</Text>}
      <Outline items={outlineItems} density="compact" />
    </VStack>
  );
  const resources = articleState.status === "ready" && (
      <VStack gap={1.5} width="100%">
        <Text type="supporting" weight="bold" color="secondary">{t("For AI & tools")}</Text>
        <Link
          href={`/docs/${encodeURIComponent(articleState.data.spaceSlug)}/${encodeURIComponent(articleState.data.slug)}.md`}
          isStandalone
        >
          <HStack gap={1} vAlign="center">
            <Text type="supporting" color="secondary">{t("Open raw .md")}</Text>
            <Icon icon={ArrowUpRightIcon} size="sm" color="secondary" />
          </HStack>
        </Link>
        <Link href="/llms.txt" isStandalone>
          <HStack gap={1} vAlign="center">
            <Text type="supporting" color="secondary">{t("Full /llms.txt index")}</Text>
            <Icon icon={ArrowUpRightIcon} size="sm" color="secondary" />
          </HStack>
        </Link>
      </VStack>
  );

  return (
    <PublicShell site={siteState.data} maxWidth={1280} docs>
      {spaces.length === 0 ? (
        <EmptyState
          headingLevel={1}
          title={t("No published articles yet")}
          description={t("Published public articles will appear here automatically.")}
          actions={<Button label={t("Back to home")} variant="primary" href="/welcome" />}
        />
      ) : (
        <VStack xstyle={styles.docsGrid}>
          {mobile ? (
            <Collapsible defaultIsOpen={false} trigger={<Text type="body" weight="semibold">{t("Docs")}</Text>}>
              <VStack paddingBlock={4}>{navigation}</VStack>
            </Collapsible>
          ) : navigation}
          <VStack gap={6} xstyle={readingLayout === "wide" ? styles.wide : styles.article}>
            {articleState.status === "ready" ? (
              <>
                <VStack gap={3}>
                  <HStack gap={2} vAlign="center" wrap="wrap">
                    <Text type="supporting" weight="semibold">{articleState.data.spaceTitle}</Text>
                    {articleState.data.readingMinutes && <Text type="supporting">
                      {t("{min} min read").replace("{min}", String(articleState.data.readingMinutes))}
                    </Text>}
                    <StackItem size="fill" />
                    {!rails && <Collapsible defaultIsOpen={false} trigger={<Text type="supporting">{t("Article format")}</Text>}>{options}</Collapsible>}
                  </HStack>
                  <Heading level={1} type="display-3" weight="semibold">{articleState.data.title}</Heading>
                  {articleState.data.summary && <Text type="large" color="secondary">{articleState.data.summary}</Text>}
                </VStack>
                {!rails && outline && <Collapsible defaultIsOpen={false} trigger={<Text type="body">{t("On this page")}</Text>}>{outline}</Collapsible>}
                <Divider />
                {renderMode === "markdown" ? (
                  <CodeBlock
                    code={fullMarkdownSource}
                    language="markdown"
                    title={`${articleState.data.slug}.md`}
                    isWrapped
                    hasLineNumbers
                    hasCopyButton
                    width="100%"
                    size="sm"
                  />
                ) : (
                  <Markdown
                    id="article" plugins={plugins} contentWidth="100%"
                    density={readingLayout === "compact" ? "compact" : "default"}
                  >
                    {articleState.data.body}
                  </Markdown>
                )}

                <Text type="supporting">{t("Last updated: {date}").replace("{date}", dateText(articleState.data.updatedAt))}</Text>
                {!rails && resources}
                {prevItem || nextItem ? (
                  <VStack paddingBlockStart={5} width="100%" xstyle={styles.prevNextWrap}>
                    <Grid columns={2} gap={3} width="100%">
                      {prevItem ? (
                        <ClickableCard
                          label={prevItem.title}
                          padding={4}
                          onClick={() => void navigate(`/docs/${encodeURIComponent(prevItem.spaceSlug)}/${encodeURIComponent(prevItem.slug)}`)}
                        >
                          <VStack gap={0.5}>
                            <Text type="supporting" color="secondary">{t("Previous article")}</Text>
                            <Text type="body" weight="semibold">{prevItem.title}</Text>
                          </VStack>
                        </ClickableCard>
                      ) : <VStack />}
                      {nextItem ? (
                        <ClickableCard
                          label={nextItem.title}
                          padding={4}
                          onClick={() => void navigate(`/docs/${encodeURIComponent(nextItem.spaceSlug)}/${encodeURIComponent(nextItem.slug)}`)}
                        >
                          <VStack gap={0.5} hAlign="end">
                            <Text type="supporting" color="secondary">{t("Next article")}</Text>
                            <Text type="body" weight="semibold">{nextItem.title}</Text>
                          </VStack>
                        </ClickableCard>
                      ) : <VStack />}
                    </Grid>
                  </VStack>
                ) : null}
              </>
            ) : articleState.status === "loading" ? <Skeleton height={160} /> : (
              <EmptyState
                headingLevel={2}
                title={t("Article not found")}
                description={t("Choose another article from the documentation navigation.")}
              />
            )}
          </VStack>

          {rails && articleState.status === "ready" && (
            <VStack gap={6} xstyle={styles.sidebar}>
              {outline}
              {options}
              {resources}
            </VStack>
          )}
        </VStack>
      )}
    </PublicShell>
  );
}

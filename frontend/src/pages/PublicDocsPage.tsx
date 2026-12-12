import { Badge } from "@astryxdesign/core/Badge";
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
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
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
    gridTemplateColumns: "232px minmax(0, 1fr) 204px",
    gap: 36,
    width: "100%",
    alignItems: "start",
  },
  sidebar: {
    borderInlineEndWidth: borderVars["--border-width"],
    borderInlineEndStyle: "solid",
    borderInlineEndColor: colorVars["--color-border"],
    paddingInlineEnd: 20,
    position: "sticky",
    top: 24,
  },
  toc: {
    borderInlineStartWidth: borderVars["--border-width"],
    borderInlineStartStyle: "solid",
    borderInlineStartColor: colorVars["--color-border"],
    paddingInlineStart: 20,
    position: "sticky",
    top: 24,
  },
  treeChild: {
    paddingInlineStart: 12,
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
  articleHeader: {
    maxWidth: 760,
    width: "100%",
  },
  articleHeaderWide: {
    width: "100%",
  },
  prevNextWrap: {
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
  },
});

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

function countTreeNodes(nodes: PublicPortalDocTreeItem[]): number {
  let total = 0;
  for (const node of nodes) {
    total += 1;
    if (node.children && node.children.length > 0) {
      total += countTreeNodes(node.children);
    }
  }
  return total;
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
  const outlineItems = useOutlineFromMarkdown(articleBody);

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
        actions={<Button label={t("Back to home")} variant="primary" href="/" />}
      />
    );
  }

  if (siteState.status === "loading" || docsState.status === "loading") {
    return null;
  }

  const spaces = docsState.status === "ready" ? docsState.data.spaces : [];
  const filterQuery = treeFilter.trim().toLowerCase();
  const filteredSpaces = spaces
    .map((sp) => ({
      ...sp,
      totalCount: countTreeNodes(sp.articles),
      articles: filterTreeNodes(sp.articles, filterQuery),
    }))
    .filter((sp) => sp.articles.length > 0);

  const markdownContentWidth = readingLayout === "wide" ? "100%" : readingLayout === "compact" ? 760 : 680;
  const markdownDensity = readingLayout === "compact" ? "compact" : "default";

  return (
    <PublicShell site={siteState.data} maxWidth={1280}>
      {spaces.length === 0 ? (
        <EmptyState
          headingLevel={1}
          title={t("No published articles yet")}
          description={t("Published public articles will appear here automatically.")}
          actions={<Button label={t("Back to home")} variant="primary" href="/" />}
        />
      ) : (
        <VStack xstyle={styles.docsGrid}>
          <VStack gap={4} xstyle={styles.sidebar}>
            <TextInput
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
                      <StackItem size="fill" />
                      <Text type="supporting" color="secondary" hasTabularNumbers>
                        {String(sp.totalCount)}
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

          <VStack gap={6} width="100%">
            {articleState.status === "ready" ? (
              <>
                <VStack
                  gap={3}
                  xstyle={readingLayout === "wide" ? styles.articleHeaderWide : styles.articleHeader}
                >
                  <HStack gap={2} vAlign="center" wrap="wrap" width="100%">
                    <Badge variant="neutral" label={articleState.data.spaceTitle} />
                    {articleState.data.readingMinutes ? (
                      <Text type="supporting" color="secondary">
                        {t("{min} min read").replace("{min}", String(articleState.data.readingMinutes))}
                      </Text>
                    ) : null}
                    <Text type="supporting" color="secondary">
                      {dateText(articleState.data.updatedAt)}
                    </Text>
                    <StackItem size="fill" />
                    <HStack gap={2} vAlign="center" wrap="wrap">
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
                    </HStack>
                  </HStack>

                  <Heading level={1}>{articleState.data.title}</Heading>
                  {articleState.data.summary ? (
                    <Text type="body" color="secondary">{articleState.data.summary}</Text>
                  ) : null}
                </VStack>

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
                    contentWidth={markdownContentWidth}
                    density={markdownDensity}
                  >
                    {articleState.data.body}
                  </Markdown>
                )}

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
            ) : articleState.status === "loading" ? null : (
              <EmptyState
                headingLevel={2}
                title={t("Article not found")}
                description={t("Choose another article from the documentation navigation.")}
              />
            )}
          </VStack>

          <VStack gap={4} xstyle={styles.toc}>
            {renderMode === "rendered" && outlineItems.length > 0 ? (
              <VStack gap={2} width="100%">
                <Text type="supporting" weight="bold" color="secondary">{t("On this page")}</Text>
                <Outline items={outlineItems} density="compact" />
              </VStack>
            ) : null}

            {articleState.status === "ready" ? (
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
            ) : null}
          </VStack>
        </VStack>
      )}
    </PublicShell>
  );
}

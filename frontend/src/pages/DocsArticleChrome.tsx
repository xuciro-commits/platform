import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Collapsible } from "@astryxdesign/core/Collapsible";
import { DropdownMenu, DropdownMenuDivider, DropdownMenuItem } from "@astryxdesign/core/DropdownMenu";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import {
  ArrowDownTrayIcon, ArrowLeftIcon, ArrowRightIcon, ArrowUpIcon,
  ArrowUpRightIcon, ChatBubbleLeftRightIcon, CheckIcon, ClipboardDocumentIcon, DocumentTextIcon, HandThumbDownIcon, HandThumbUpIcon,
  SparklesIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type KeyboardEvent as ReactKeyboardEvent, useEffect, useMemo, useRef, useState } from "react";
import { type PublicPortalArticleView, type PublicPortalDocTreeItem } from "../host";
import { dateText, t } from "../i18n";
import { navigate } from "../router";
import { DocsRichMarkdown } from "./DocsRichMarkdown";

export type ReadingLayout = "standard" | "wide" | "compact";
type RenderMode = "rendered" | "markdown";
type HeadingEntry = { id: string; text: string; level: 2 | 3 };

const styles = stylex.create({
  stageGridWithToc: { display: "grid", gridTemplateColumns: "minmax(0, 1fr) 224px", alignItems: "start", width: "100%",
  },
  stageSingle: { width: "100%" },
  articleColumn: (maxW: number) => ({ maxWidth: maxW, width: "100%", minWidth: 0, marginInline: "auto", paddingBlockStart: 32, paddingBlockEnd: 56, paddingInline: 48, }),
  articleColumnMobile: { paddingBlockStart: 22, paddingBlockEnd: 36, paddingInline: 20,
  },
  betweenRow: { justifyContent: "space-between", width: "100%" },
  breadcrumbCurrent: { maxWidth: 230, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap",
  },
  actionsGroup: { height: 31, borderRadius: 8, borderWidth: borderVars["--border-width"], borderStyle: "solid", borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-surface"], overflow: "hidden",
  },
  copyActionBtn: { height: "100%", paddingInline: 10, cursor: "pointer", userSelect: "none",
    ":hover": { backgroundColor: colorVars["--color-overlay-hover"] },
  },
  moreTriggerWrap: { height: "100%",
    borderInlineStartWidth: borderVars["--border-width"], borderInlineStartStyle: "solid",
    borderInlineStartColor: colorVars["--color-border"],
  },
  articleTitle: { fontSize: 38, fontWeight: 620, letterSpacing: "-0.028em", lineHeight: 1.14,
  },
  articleTitleMobile: { fontSize: 30 },
  articleLead: { fontSize: 16, lineHeight: 1.65,
  },
  refChip: { paddingBlock: 2, paddingInline: 8, borderRadius: 999, borderWidth: borderVars["--border-width"], borderStyle: "solid", borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  neighborCard: { width: "100%", paddingBlock: 14, paddingInline: 16, borderRadius: 10, borderWidth: borderVars["--border-width"], borderStyle: "solid", borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-surface"], cursor: "pointer",
    ":hover": { backgroundColor: colorVars["--color-overlay-hover"] },
  },
  uppercaseSmall: { fontSize: 10, fontWeight: 600, letterSpacing: "0.05em", textTransform: "uppercase",
  },
  tocRail: { position: "sticky", top: 94, maxHeight: "calc(100dvh - 110px)", overflowY: "auto", paddingBlockStart: 36, paddingBlockEnd: 24, paddingInlineEnd: 22, paddingInlineStart: 4,
  },
  progressTrack: { width: "100%", height: 3, borderRadius: 99,
    backgroundColor: colorVars["--color-overlay-hover"], overflow: "hidden",
  },
  progressFill: (pct: number) => ({ width: `${pct}%`, height: "100%", borderRadius: 99,
    backgroundColor: colorVars["--color-icon-green"], transitionProperty: "width", transitionDuration: "0.2s", }),
  tocLink: (active: boolean, nested: boolean) => ({ width: "100%", paddingBlock: 4.5, paddingInlineStart: nested ? 22 : 13, borderInlineStartWidth: 1.5, borderInlineStartStyle: "solid",
    borderInlineStartColor: active ? colorVars["--color-text-primary"] : colorVars["--color-border"], cursor: "pointer", }),
  railActions: { width: "100%", paddingBlock: 13, marginBlockStart: 12,
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockEndWidth: borderVars["--border-width"], borderBlockStartStyle: "solid", borderBlockEndStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
    borderBlockEndColor: colorVars["--color-border"],
  },
  railActionRow: { cursor: "pointer", userSelect: "none",
  },
  thumbBtn: (chosen: boolean) => ({ padding: 4, borderRadius: 6, cursor: "pointer",
    color: chosen ? colorVars["--color-icon-green"] : colorVars["--color-icon-secondary"],
    ":hover": { backgroundColor: colorVars["--color-overlay-hover"] },
  }),
  helpCard: { width: "100%", paddingBlock: 9, paddingInline: 11, borderRadius: 10, borderWidth: borderVars["--border-width"], borderStyle: "solid", borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-muted"], cursor: "pointer",
    ":hover": { backgroundColor: colorVars["--color-overlay-hover"] },
  },
});

function onActivateKey(action: () => void) {
  return (event: ReactKeyboardEvent<HTMLElement>) => {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      action();
    }
  };
}

function slugifyHeading(text: string, index: number): string {
  const base = text
    .toLowerCase()
    .replace(/[^a-z0-9\u4e00-\u9fff]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 56);
  return base ? `sec-${base}-${index}` : `sec-${index}`;
}

export type DocsArticleViewProps = {
  article: PublicPortalArticleView;
  prevItem?: PublicPortalDocTreeItem;
  nextItem?: PublicPortalDocTreeItem;
  readingLayout: ReadingLayout;
  onLayoutChange: (layout: ReadingLayout) => void;
  onOpenAssistant: () => void;
  webchatEnabled?: boolean;
  sourceHref?: string;
};

export function DocsArticleView({
  article, prevItem, nextItem, readingLayout, onLayoutChange, onOpenAssistant, webchatEnabled = false, sourceHref,
}: DocsArticleViewProps) {
  const [renderMode, setRenderMode] = useState<RenderMode>("rendered");
  const [copied, setCopied] = useState(false);
  const [feedback, setFeedback] = useState<"up" | "down" | null>(null);
  const [headings, setHeadings] = useState<HeadingEntry[]>([]);
  const [activeHeading, setActiveHeading] = useState("");
  const [readProgress, setReadProgress] = useState(0);
  const bodyRef = useRef<HTMLDivElement>(null);

  const desktopToc = useMediaQuery("(min-width: 1280px)");
  const mobile = useMediaQuery("(max-width: 640px)");
  const showTocRail = desktopToc && readingLayout !== "wide";

  useEffect(() => {
    setRenderMode("rendered");
    setCopied(false);
    setFeedback(null);
  }, [article.spaceSlug, article.slug]);

  useEffect(() => {
    if (renderMode !== "rendered") {
      setHeadings([]);
      return;
    }
    const root = bodyRef.current;
    if (!root) return;

    const collect = () => {
      const nodes = Array.from(root.querySelectorAll<HTMLElement>("h2, h3"));
      const used = new Set<string>();
      const next: HeadingEntry[] = nodes.map((node, idx) => {
        const text = (node.textContent ?? "").trim();
        let id = node.id || slugifyHeading(text, idx);
        if (used.has(id)) id = `${id}-${idx}`;
        used.add(id);
        if (node.id !== id) node.id = id;
        const level: 2 | 3 = node.tagName === "H3" ? 3 : 2;
        return { id, text, level };
      }).filter((entry) => entry.text.length > 0);
      setHeadings(next);
      setActiveHeading((prev) => (next.some((h) => h.id === prev) ? prev : (next[0]?.id ?? "")));
    };

    collect();
    const observer = new MutationObserver(collect);
    observer.observe(root, { childList: true, subtree: true });
    return () => observer.disconnect();
  }, [article.body, renderMode]);

  useEffect(() => {
    let scheduled = false;
    const updateScroll = () => {
      const root = bodyRef.current;
      if (root) {
        const rect = root.getBoundingClientRect();
        const denom = Math.max(1, rect.height - window.innerHeight + 160);
        const pct = Math.round(Math.min(100, Math.max(0, ((-rect.top + 110) / denom) * 100)));
        setReadProgress(rect.height <= window.innerHeight * 0.75 ? 100 : pct);
      }
      if (headings.length > 0) {
        const threshold = Math.max(150, window.innerHeight * 0.26);
        let current = headings[0].id;
        for (const h of headings) {
          const top = document.getElementById(h.id)?.getBoundingClientRect().top ?? Infinity;
          if (top <= threshold) current = h.id;
        }
        setActiveHeading(current);
      }
    };
    const onScroll = () => {
      if (!scheduled) {
        scheduled = true;
        window.requestAnimationFrame(() => {
          updateScroll();
          scheduled = false;
        });
      }
    };
    updateScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("resize", onScroll);
    return () => {
      window.removeEventListener("scroll", onScroll);
      window.removeEventListener("resize", onScroll);
    };
  }, [headings, article.spaceSlug, article.slug]);

  const fullMarkdownSource = useMemo(() => {
    const parts = [`# ${article.title}`];
    if (article.summary) parts.push("", `> ${article.summary}`);
    parts.push("", article.body.trim());
    return `${parts.join("\n")}\n`;
  }, [article]);

  const handleCopyMarkdown = () => {
    if (!fullMarkdownSource || typeof navigator === "undefined" || !navigator.clipboard) return;
    void navigator.clipboard.writeText(fullMarkdownSource).then(() => {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    });
  };

  const scrollToHeading = (id: string) => {
    const el = document.getElementById(id);
    if (!el) return;
    setActiveHeading(id);
    const y = el.getBoundingClientRect().top + window.scrollY - 96;
    window.scrollTo({ top: Math.max(0, y), behavior: "smooth" });
  };

  const rawMdHref = sourceHref ?? `/docs/${encodeURIComponent(article.spaceSlug)}/${encodeURIComponent(article.slug)}.md`;
  const spaceFirstHref = `/docs/${encodeURIComponent(article.spaceSlug)}`;

  return (
    <VStack xstyle={showTocRail ? styles.stageGridWithToc : styles.stageSingle}>
      <VStack
        gap={6}
        xstyle={[
          styles.articleColumn(readingLayout === "wide" ? 980 : 736),
          mobile && styles.articleColumnMobile,
        ]}
      >
        <HStack gap={3} vAlign="center" wrap="wrap" xstyle={styles.betweenRow}>
          <HStack gap={1.5} vAlign="center" wrap="wrap">
            <Link href="/docs" isStandalone>
              <Text type="supporting" color="secondary">{t("Docs")}</Text>
            </Link>
            <Text type="supporting" color="disabled">{"/"}</Text>
            <Link href={spaceFirstHref} isStandalone>
              <Text type="supporting" color="secondary">{article.spaceTitle}</Text>
            </Link>
            <Text type="supporting" color="disabled">{"/"}</Text>
            <Text type="supporting" color="primary" weight="medium" xstyle={styles.breadcrumbCurrent}>
              {article.title}
            </Text>
          </HStack>

          <HStack gap={2} vAlign="center" wrap="wrap">
            <SegmentedControl
              label={t("Article format")}
              value={renderMode}
              size="sm"
              onChange={(next) => { if (next === "rendered" || next === "markdown") setRenderMode(next); }}
            >
              <SegmentedControlItem value="rendered" label={t("Reading view")} />
              <SegmentedControlItem value="markdown" label={t("Markdown")} />
            </SegmentedControl>

            <HStack gap={0} vAlign="center" xstyle={styles.actionsGroup}>
              <HStack
                gap={1.5}
                vAlign="center"
                role="button"
                tabIndex={0}
                xstyle={styles.copyActionBtn}
                onClick={handleCopyMarkdown}
                onKeyDown={onActivateKey(handleCopyMarkdown)}
              >
                <Icon icon={copied ? CheckIcon : ClipboardDocumentIcon} size="sm" color="secondary" />
                <Text type="supporting" color="secondary">{copied ? t("Copied") : t("Copy page")}</Text>
              </HStack>
              <HStack vAlign="center" xstyle={styles.moreTriggerWrap}>
                <DropdownMenu
                  button={{ label: t("More"), variant: "ghost", size: "sm" }} hasChevron
                  alignment="end"
                  menuWidth={210}
                >
                  <DropdownMenuItem label={t("Standard")} icon={readingLayout === "standard" ? <Icon icon={CheckIcon} size="sm" /> : undefined} onClick={() => onLayoutChange("standard")} />
                  <DropdownMenuItem label={t("Wide")} icon={readingLayout === "wide" ? <Icon icon={CheckIcon} size="sm" /> : undefined} onClick={() => onLayoutChange("wide")} />
                  <DropdownMenuItem label={t("Compact")} icon={readingLayout === "compact" ? <Icon icon={CheckIcon} size="sm" /> : undefined} onClick={() => onLayoutChange("compact")} />
                  <DropdownMenuDivider />
                  <DropdownMenuItem label={t(sourceHref ? "Open source document" : "Open raw .md")} icon={<Icon icon={DocumentTextIcon} size="sm" />} href={rawMdHref} />
                  {article.pdfUrl ? (
                    <DropdownMenuItem label={t("Download PDF")} icon={<Icon icon={ArrowDownTrayIcon} size="sm" />} href={article.pdfUrl} />
                  ) : null}
                  {webchatEnabled ? (
                    <DropdownMenuItem label={t("Ask AI about this page")} icon={<Icon icon={SparklesIcon} size="sm" />} onClick={onOpenAssistant} />
                  ) : null}
                </DropdownMenu>
              </HStack>
            </HStack>
          </HStack>
        </HStack>

        <VStack gap={3}>
          <Heading level={1} type="display-2" xstyle={[styles.articleTitle, mobile && styles.articleTitleMobile]}>
            {article.title}
          </Heading>
          {article.summary ? (
            <Text type="large" color="secondary" xstyle={styles.articleLead}>{article.summary}</Text>
          ) : null}
          <HStack gap={2} vAlign="center" wrap="wrap" paddingBlockStart={1}>
            {article.readingMinutes ? (
              <Text type="supporting" color="secondary">
                {t("{min} min read").replace("{min}", String(article.readingMinutes))}
              </Text>
            ) : null}
            {article.verifiedBy ? (
              <HStack gap={1.5} vAlign="center">
                <StatusDot variant="success" label={article.verifiedBy} />
                <Text type="supporting" color="secondary">{article.verifiedBy}</Text>
              </HStack>
            ) : null}
            {article.refDeclaration ? (
              <HStack vAlign="center" xstyle={styles.refChip}>
                <Text type="code" size="xsm" color="secondary">{article.refDeclaration}</Text>
              </HStack>
            ) : null}
            <Text type="supporting" color="disabled">
              {t("Last updated: {date}").replace("{date}", dateText(article.updatedAt))}
            </Text>
          </HStack>
        </VStack>

        {!showTocRail && renderMode === "rendered" && headings.length > 0 ? (
          <Collapsible defaultIsOpen={false} trigger={<Text type="supporting" weight="semibold">{t("On this page")}</Text>}>
            <VStack gap={1} paddingBlock={2}>
              {headings.map((h) => (
                <HStack key={h.id} role="link" tabIndex={0} xstyle={styles.tocLink(activeHeading === h.id, h.level === 3)} onClick={() => scrollToHeading(h.id)} onKeyDown={onActivateKey(() => scrollToHeading(h.id))}>
                  <Text type="supporting" color={activeHeading === h.id ? "primary" : "secondary"}>{h.text}</Text>
                </HStack>
              ))}
            </VStack>
          </Collapsible>
        ) : null}

        <VStack ref={bodyRef} id="article-body" width="100%" paddingBlockStart={2}>
          {renderMode === "markdown" ? (
            <CodeBlock
              code={fullMarkdownSource}
              language="markdown"
              title={`${article.slug}.md`}
              isWrapped
              hasLineNumbers
              hasCopyButton
              width="100%"
              size="sm"
            />
          ) : (
            <DocsRichMarkdown idPrefix="article" density={readingLayout === "compact" ? "compact" : "default"}>
              {article.body}
            </DocsRichMarkdown>
          )}
        </VStack>

        {prevItem || nextItem ? (
          <VStack paddingBlockStart={6} width="100%">
            <Grid columns={mobile ? 1 : 2} gap={3} width="100%">
              {prevItem ? (
                <VStack
                  gap={1.5}
                  role="link"
                  tabIndex={0}
                  xstyle={styles.neighborCard}
                  onClick={() => void navigate(`/docs/${encodeURIComponent(prevItem.spaceSlug)}/${encodeURIComponent(prevItem.slug)}`)}
                  onKeyDown={onActivateKey(() => void navigate(`/docs/${encodeURIComponent(prevItem.spaceSlug)}/${encodeURIComponent(prevItem.slug)}`))}
                >
                  <Text type="supporting" color="secondary" xstyle={styles.uppercaseSmall}>{t("Previous")}</Text>
                  <HStack gap={1.5} vAlign="center">
                    <Icon icon={ArrowLeftIcon} size="sm" color="secondary" />
                    <Text type="supporting" weight="semibold" maxLines={1}>{prevItem.title}</Text>
                  </HStack>
                </VStack>
              ) : <VStack />}

              {nextItem ? (
                <VStack
                  gap={1.5}
                  hAlign="end"
                  role="link"
                  tabIndex={0}
                  xstyle={styles.neighborCard}
                  onClick={() => void navigate(`/docs/${encodeURIComponent(nextItem.spaceSlug)}/${encodeURIComponent(nextItem.slug)}`)}
                  onKeyDown={onActivateKey(() => void navigate(`/docs/${encodeURIComponent(nextItem.spaceSlug)}/${encodeURIComponent(nextItem.slug)}`))}
                >
                  <Text type="supporting" color="secondary" xstyle={styles.uppercaseSmall}>{t("Next")}</Text>
                  <HStack gap={1.5} vAlign="center">
                    <Text type="supporting" weight="semibold" maxLines={1}>{nextItem.title}</Text>
                    <Icon icon={ArrowRightIcon} size="sm" color="secondary" />
                  </HStack>
                </VStack>
              ) : <VStack />}
            </Grid>
          </VStack>
        ) : null}
      </VStack>

      {showTocRail ? (
        <VStack gap={3} xstyle={styles.tocRail}>
          <VStack gap={1.5} width="100%">
            <HStack vAlign="center" xstyle={styles.betweenRow}>
              <Text type="supporting" color="secondary" xstyle={styles.uppercaseSmall}>{t("On this page")}</Text>
              <Text type="supporting" color="disabled" hasTabularNumbers>{`${readProgress}%`}</Text>
            </HStack>
            <VStack xstyle={styles.progressTrack}>
              <VStack xstyle={styles.progressFill(readProgress)} />
            </VStack>
          </VStack>

          {headings.length > 0 ? (
            <VStack gap={0} width="100%">
              {headings.map((h) => {
                const active = activeHeading === h.id;
                return (
                  <HStack
                    key={h.id}
                    role="link"
                    tabIndex={0}
                    xstyle={styles.tocLink(active, h.level === 3)}
                    onClick={() => scrollToHeading(h.id)}
                    onKeyDown={onActivateKey(() => scrollToHeading(h.id))}
                  >
                    <Text
                      type="supporting"
                      weight={active ? "semibold" : "normal"}
                      color={active ? "primary" : "secondary"}
                      maxLines={2}
                    >
                      {h.text}
                    </Text>
                  </HStack>
                );
              })}
            </VStack>
          ) : null}

          <VStack gap={2} xstyle={styles.railActions}>
            <HStack gap={2} vAlign="center" role="button" tabIndex={0} xstyle={styles.railActionRow} onClick={handleCopyMarkdown} onKeyDown={onActivateKey(handleCopyMarkdown)}>
              <Icon icon={copied ? CheckIcon : ClipboardDocumentIcon} size="sm" color="secondary" />
              <Text type="supporting" color="secondary">{copied ? t("Copied") : t("Copy page as Markdown")}</Text>
            </HStack>
            {webchatEnabled ? (
              <HStack gap={2} vAlign="center" role="button" tabIndex={0} xstyle={styles.railActionRow} onClick={onOpenAssistant} onKeyDown={onActivateKey(onOpenAssistant)}>
                <Icon icon={SparklesIcon} size="sm" color="secondary" />
                <Text type="supporting" color="secondary">{t("Ask AI about this page")}</Text>
              </HStack>
            ) : null}
            <Link href={rawMdHref} isStandalone>
              <HStack gap={2} vAlign="center">
                <Icon icon={DocumentTextIcon} size="sm" color="secondary" />
                <Text type="supporting" color="secondary">{t(sourceHref ? "Open source document" : "Open raw .md")}</Text>
                <Icon icon={ArrowUpRightIcon} size="sm" color="secondary" />
              </HStack>
            </Link>
          </VStack>

          <HStack gap={2} vAlign="center" xstyle={styles.betweenRow}>
            <Text type="supporting" color="secondary">{t("Was this page helpful?")}</Text>
            <HStack gap={1} vAlign="center">
              <HStack role="button" tabIndex={0} aria-label={t("Helpful")} xstyle={styles.thumbBtn(feedback === "up")} onClick={() => setFeedback("up")} onKeyDown={onActivateKey(() => setFeedback("up"))}>
                <Icon icon={HandThumbUpIcon} size="sm" color="inherit" />
              </HStack>
              <HStack role="button" tabIndex={0} aria-label={t("Needs improvement")} xstyle={styles.thumbBtn(feedback === "down")} onClick={() => setFeedback("down")} onKeyDown={onActivateKey(() => setFeedback("down"))}>
                <Icon icon={HandThumbDownIcon} size="sm" color="inherit" />
              </HStack>
            </HStack>
          </HStack>
          {feedback ? <Text type="supporting" color="secondary">{t("Thanks for your feedback.")}</Text> : null}

          {webchatEnabled ? (
            <HStack gap={2} vAlign="center" role="button" tabIndex={0} xstyle={styles.helpCard} onClick={onOpenAssistant} onKeyDown={onActivateKey(onOpenAssistant)}>
              <Icon icon={ChatBubbleLeftRightIcon} size="sm" color="secondary" />
              <VStack gap={0}>
                <Text type="supporting" weight="semibold">{t("Need help?")}</Text>
                <Text type="supporting" color="secondary">{t("Ask Platform AI")}</Text>
              </VStack>
            </HStack>
          ) : null}

          <HStack
            gap={1.5}
            vAlign="center"
            role="button"
            tabIndex={0}
            xstyle={styles.railActionRow}
            onClick={() => window.scrollTo({ top: 0, behavior: "smooth" })}
            onKeyDown={onActivateKey(() => window.scrollTo({ top: 0, behavior: "smooth" }))}
          >
            <Icon icon={ArrowUpIcon} size="sm" color="secondary" />
            <Text type="supporting" color="secondary">{t("Back to top")}</Text>
          </HStack>
        </VStack>
      ) : null}
    </VStack>
  );
}

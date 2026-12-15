import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Collapsible } from "@astryxdesign/core/Collapsible";
import { Grid } from "@astryxdesign/core/Grid";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Markdown } from "@astryxdesign/core/Markdown";
import { createMarkdownHeadingLinks } from "@astryxdesign/core/Markdown/plugins";
import { useOutlineFromMarkdown } from "@astryxdesign/core/Outline";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars, spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import {
  ArrowRightIcon, ArrowUpRightIcon, ExclamationTriangleIcon,
  InformationCircleIcon, LightBulbIcon, ShieldExclamationIcon, SparklesIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type KeyboardEvent as ReactKeyboardEvent, type MouseEvent, useEffect, useMemo, useState } from "react";
import { t } from "../i18n";
import { navigate } from "../router";
import {
  type AccordionEntry, type CalloutVariant, type CardGridEntry, type CodeTabEntry,
  canonicalFenceLang, parseDocBlocks,
} from "./docsMarkdownBlocks";

const TAB_STORAGE_KEY = "platform:docs-tab";
const TAB_SYNC_EVENT = "platform:docs-tab-sync";

const styles = stylex.create({
  calloutBase: {
    width: "100%",
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockEndWidth: borderVars["--border-width"],
    borderInlineEndWidth: borderVars["--border-width"],
    borderInlineStartWidth: 3,
    borderBlockStartStyle: "solid",
    borderBlockEndStyle: "solid",
    borderInlineEndStyle: "solid",
    borderInlineStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
    borderBlockEndColor: colorVars["--color-border"],
    borderInlineEndColor: colorVars["--color-border"],
    borderRadius: 12,
    paddingBlock: 15,
    paddingInline: 18,
  },
  calloutNote: {
    backgroundColor: "color-mix(in srgb, var(--color-icon-blue) 5%, var(--color-background-surface))",
    borderInlineStartColor: colorVars["--color-icon-blue"],
  },
  calloutTip: {
    backgroundColor: "color-mix(in srgb, var(--color-icon-green) 5.5%, var(--color-background-surface))",
    borderInlineStartColor: colorVars["--color-icon-green"],
  },
  calloutImportant: {
    backgroundColor: "color-mix(in srgb, var(--color-icon-purple) 5.5%, var(--color-background-surface))",
    borderInlineStartColor: colorVars["--color-icon-purple"],
  },
  calloutWarning: {
    backgroundColor: "color-mix(in srgb, var(--color-icon-orange) 6%, var(--color-background-surface))",
    borderInlineStartColor: colorVars["--color-icon-orange"],
  },
  calloutDanger: {
    backgroundColor: "color-mix(in srgb, var(--color-icon-red) 6%, var(--color-background-surface))",
    borderInlineStartColor: colorVars["--color-icon-red"],
  },
  calloutLabel: {
    textTransform: "uppercase",
    letterSpacing: "0.055em",
    fontSize: 11,
  },
  accentNote: { color: colorVars["--color-icon-blue"] },
  accentTip: { color: colorVars["--color-icon-green"] },
  accentImportant: { color: colorVars["--color-icon-purple"] },
  accentWarning: { color: colorVars["--color-icon-orange"] },
  accentDanger: { color: colorVars["--color-icon-red"] },
  codeTabsFrame: {
    width: "100%",
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: 12,
    backgroundColor: colorVars["--color-background-muted"],
    overflow: "hidden",
  },
  codeTabsBar: {
    width: "100%",
    paddingInline: spacingVars["--spacing-3"],
    backgroundColor: colorVars["--color-background-surface"],
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
    overflowX: "auto",
  },
  codeTabBtn: {
    height: 40,
    paddingInline: 12,
    cursor: "pointer",
    userSelect: "none",
    borderBlockEndWidth: 2,
    borderBlockEndStyle: "solid",
    borderBlockEndColor: "transparent",
    whiteSpace: "nowrap",
  },
  codeTabBtnActive: {
    borderBlockEndColor: colorVars["--color-text-primary"],
  },
  codeLangBadge: {
    fontSize: 11,
    paddingInline: 7,
    paddingBlock: 2,
    borderRadius: 6,
    backgroundColor: colorVars["--color-overlay-hover"],
  },
  cardItem: {
    width: "100%",
    paddingBlock: 18,
    paddingInline: 20,
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: 10,
    backgroundColor: colorVars["--color-background-surface"],
    cursor: "pointer",
    transitionProperty: "background-color, border-color, transform",
    transitionDuration: "0.16s",
    ":hover": {
      backgroundColor: colorVars["--color-overlay-hover"],
      borderColor: colorVars["--color-border-emphasized"],
      transform: "translateY(-1px)",
    },
  },
  accordionPill: {
    paddingBlock: 4,
    paddingInline: 11,
    borderRadius: 999,
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-surface"],
    cursor: "pointer",
    userSelect: "none",
    ":hover": {
      backgroundColor: colorVars["--color-overlay-hover"],
    },
  },
  accordionList: {
    width: "100%",
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: 12,
    backgroundColor: colorVars["--color-background-surface"],
    overflow: "hidden",
  },
  accordionRow: {
    width: "100%",
    paddingBlock: 13,
    paddingInline: 16,
  },
  accordionRowDivided: {
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
  },
});

function isExternalHref(href: string): boolean {
  return /^[a-z][a-z0-9+.-]*:/i.test(href);
}

function handleHrefNavigate(href: string): void {
  if (href.startsWith("/")) {
    void navigate(href);
    return;
  }
  if (href.startsWith("#") && typeof document !== "undefined") {
    const el = document.getElementById(href.slice(1));
    if (el) el.scrollIntoView({ behavior: "smooth", block: "start" });
    return;
  }
  if (typeof window !== "undefined") window.open(href, "_blank", "noopener,noreferrer");
}

function handleMarkdownLinkClick(href: string, event: MouseEvent<HTMLAnchorElement>): false | void {
  if (href.startsWith("/")) {
    event.preventDefault();
    void navigate(href);
    return false;
  }
}

function onActivateKey(action: () => void) {
  return (event: ReactKeyboardEvent<HTMLElement>) => {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      action();
    }
  };
}

const markdownComponents = {
  code: ({ code, language }: { code: string; language?: string }) => {
    const lang = canonicalFenceLang(language);
    return (
      <CodeBlock
        code={code}
        language={lang || undefined}
        isWrapped
        hasCopyButton
        width="100%"
        size="sm"
      />
    );
  },
};

function calloutMeta(variant: CalloutVariant) {
  if (variant === "tip") return { label: t("Tip"), icon: LightBulbIcon, box: styles.calloutTip, accent: styles.accentTip };
  if (variant === "important") return { label: t("Important"), icon: SparklesIcon, box: styles.calloutImportant, accent: styles.accentImportant };
  if (variant === "warning") return { label: t("Warning"), icon: ExclamationTriangleIcon, box: styles.calloutWarning, accent: styles.accentWarning };
  if (variant === "danger") return { label: t("Danger"), icon: ShieldExclamationIcon, box: styles.calloutDanger, accent: styles.accentDanger };
  return { label: t("Note"), icon: InformationCircleIcon, box: styles.calloutNote, accent: styles.accentNote };
}

function CalloutBlockView({
  variant, title, body, density,
}: {
  variant: CalloutVariant; title: string; body: string; density: "default" | "compact";
}) {
  const meta = calloutMeta(variant);
  const headingLabel = title ? `${meta.label} \u00b7 ${title}` : meta.label;
  return (
    <VStack gap={1.5} width="100%" xstyle={[styles.calloutBase, meta.box]}>
      <HStack gap={1.5} vAlign="center" width="100%" xstyle={meta.accent}>
        <Icon icon={meta.icon} size="sm" />
        <Text type="supporting" weight="bold" xstyle={[styles.calloutLabel, meta.accent]}>{headingLabel}</Text>
      </HStack>
      {body ? (
        <Markdown contentWidth="100%" density={density} onLinkClick={handleMarkdownLinkClick} components={markdownComponents}>
          {body}
        </Markdown>
      ) : null}
    </VStack>
  );
}

function readPreferredTabIndex(items: CodeTabEntry[]): number {
  if (typeof window === "undefined") return 0;
  const stored = window.localStorage.getItem(TAB_STORAGE_KEY);
  if (!stored) return 0;
  const idx = items.findIndex((item) => item.label.toLowerCase() === stored.toLowerCase());
  return idx >= 0 ? idx : 0;
}

function CodeTabsBlockView({ items }: { items: CodeTabEntry[] }) {
  const [activeIndex, setActiveIndex] = useState<number>(() => readPreferredTabIndex(items));

  useEffect(() => {
    const syncToLabel = (preferred: string | null) => {
      if (!preferred) return;
      const found = items.findIndex((entry) => entry.label.toLowerCase() === preferred.toLowerCase());
      if (found >= 0) setActiveIndex(found);
    };
    syncToLabel(typeof window !== "undefined" ? window.localStorage.getItem(TAB_STORAGE_KEY) : null);

    const onCustomSync = (event: Event) => {
      const custom = event as CustomEvent<string>;
      syncToLabel(typeof custom.detail === "string" ? custom.detail : null);
    };
    const onStorageSync = (event: StorageEvent) => {
      if (event.key === TAB_STORAGE_KEY) syncToLabel(event.newValue);
    };

    window.addEventListener(TAB_SYNC_EVENT, onCustomSync);
    window.addEventListener("storage", onStorageSync);
    return () => {
      window.removeEventListener(TAB_SYNC_EVENT, onCustomSync);
      window.removeEventListener("storage", onStorageSync);
    };
  }, [items]);

  const safeIndex = activeIndex >= 0 && activeIndex < items.length ? activeIndex : 0;
  const activeItem = items[safeIndex] ?? items[0];
  if (!activeItem) return null;

  const selectTab = (parsedIdx: number) => {
    if (parsedIdx < 0 || parsedIdx >= items.length) return;
    setActiveIndex(parsedIdx);
    const selectedLabel = items[parsedIdx].label;
    if (typeof window !== "undefined") {
      window.localStorage.setItem(TAB_STORAGE_KEY, selectedLabel);
      window.dispatchEvent(new CustomEvent<string>(TAB_SYNC_EVENT, { detail: selectedLabel }));
    }
  };

  return (
    <VStack gap={0} width="100%" xstyle={styles.codeTabsFrame}>
      <HStack gap={1} vAlign="center" width="100%" xstyle={styles.codeTabsBar}>
        <HStack gap={0.5} vAlign="center" role="tablist">
          {items.map((item, idx) => {
            const active = idx === safeIndex;
            return (
              <HStack
                key={`${idx}-${item.label}`}
                vAlign="center"
                role="tab"
                tabIndex={0}
                aria-selected={active}
                xstyle={[styles.codeTabBtn, active && styles.codeTabBtnActive]}
                onClick={() => selectTab(idx)}
                onKeyDown={onActivateKey(() => selectTab(idx))}
              >
                <Text type="supporting" weight={active ? "semibold" : "medium"} color={active ? "primary" : "secondary"}>
                  {item.label}
                </Text>
              </HStack>
            );
          })}
        </HStack>
        <StackItem size="fill" />
        {activeItem.language ? (
          <HStack vAlign="center" xstyle={styles.codeLangBadge}>
            <Text type="code" size="xsm" color="secondary">{activeItem.language}</Text>
          </HStack>
        ) : null}
      </HStack>
      <CodeBlock
        code={activeItem.code}
        language={activeItem.language || undefined}
        container="section"
        hasLanguageLabel={false}
        isWrapped
        hasCopyButton
        width="100%"
        size="sm"
      />
    </VStack>
  );
}

function CardGridBlockView({ items }: { items: CardGridEntry[] }) {
  const narrow = useMediaQuery("(max-width: 680px)");
  return (
    <Grid columns={narrow ? 1 : 2} gap={3} width="100%">
      {items.map((item, idx) => (
        <VStack
          key={`${idx}-${item.href}-${item.title}`}
          gap={1.5}
          role="link"
          tabIndex={0}
          aria-label={item.title}
          xstyle={styles.cardItem}
          onClick={() => handleHrefNavigate(item.href)}
          onKeyDown={onActivateKey(() => handleHrefNavigate(item.href))}
        >
          <HStack gap={2} vAlign="center" width="100%">
            <Text type="body" weight="semibold">{item.title}</Text>
            <StackItem size="fill" />
            <Icon
              icon={isExternalHref(item.href) ? ArrowUpRightIcon : ArrowRightIcon}
              size="sm"
              color="secondary"
            />
          </HStack>
          <Text type="supporting" color="secondary" maxLines={3}>{item.description}</Text>
        </VStack>
      ))}
    </Grid>
  );
}

function AccordionBlockView({
  items, density,
}: {
  items: AccordionEntry[]; density: "default" | "compact";
}) {
  const [openSet, setOpenSet] = useState<Set<string>>(() => new Set());

  const handleToggle = (id: string, nextOpen: boolean) => {
    setOpenSet((prev) => {
      const next = new Set(prev);
      if (nextOpen) next.add(id);
      else next.delete(id);
      return next;
    });
  };

  const expandAll = () => setOpenSet(new Set(items.map((item) => item.id)));
  const collapseAll = () => setOpenSet(new Set());

  return (
    <VStack gap={2} width="100%">
      <HStack gap={1.5} width="100%" hAlign="end" vAlign="center">
        <HStack vAlign="center" role="button" tabIndex={0} xstyle={styles.accordionPill} onClick={expandAll} onKeyDown={onActivateKey(expandAll)}>
          <Text type="supporting" color="secondary">{t("Expand all")}</Text>
        </HStack>
        <HStack vAlign="center" role="button" tabIndex={0} xstyle={styles.accordionPill} onClick={collapseAll} onKeyDown={onActivateKey(collapseAll)}>
          <Text type="supporting" color="secondary">{t("Collapse all")}</Text>
        </HStack>
      </HStack>
      <VStack gap={0} width="100%" xstyle={styles.accordionList}>
        {items.map((item, idx) => (
          <VStack key={item.id} width="100%" xstyle={[styles.accordionRow, idx > 0 && styles.accordionRowDivided]}>
            <Collapsible
              isOpen={openSet.has(item.id)}
              onOpenChange={(nextOpen) => handleToggle(item.id, nextOpen)}
              trigger={<Text type="body" weight="medium">{item.question}</Text>}
            >
              <VStack paddingBlockStart={2} width="100%">
                <Markdown contentWidth="100%" density={density} onLinkClick={handleMarkdownLinkClick} components={markdownComponents}>
                  {item.answer}
                </Markdown>
              </VStack>
            </Collapsible>
          </VStack>
        ))}
      </VStack>
    </VStack>
  );
}

export function useDocsOutline(markdown: string, idPrefix?: string) {
  const plugins = useMemo(
    () => (idPrefix ? [createMarkdownHeadingLinks({ headingIdPrefix: idPrefix })] : []),
    [idPrefix],
  );
  return useOutlineFromMarkdown(markdown, { plugins });
}

export function DocsRichMarkdown({
  children, idPrefix, density = "default",
}: {
  children: string; idPrefix?: string; density?: "default" | "compact";
}) {
  const plugins = useMemo(
    () => (idPrefix ? [createMarkdownHeadingLinks({ headingIdPrefix: idPrefix })] : []),
    [idPrefix],
  );
  const outline = useOutlineFromMarkdown(children, { plugins });
  const activePlugins = outline.length > 0 ? plugins : undefined;
  const blocks = useMemo(() => parseDocBlocks(children), [children]);

  let firstMarkdownAssigned = false;

  return (
    <VStack gap={density === "compact" ? 3 : 4} width="100%">
      {blocks.map((block, idx) => {
        if (block.kind === "callout") {
          return <CalloutBlockView key={`callout-${idx}`} variant={block.variant} title={block.title} body={block.body} density={density} />;
        }
        if (block.kind === "code_tabs") {
          return <CodeTabsBlockView key={`tabs-${idx}`} items={block.items} />;
        }
        if (block.kind === "card_grid") {
          return <CardGridBlockView key={`cards-${idx}`} items={block.items} />;
        }
        if (block.kind === "accordion") {
          return <AccordionBlockView key={`accordion-${idx}`} items={block.items} density={density} />;
        }
        const assignRootId = !firstMarkdownAssigned && idPrefix ? idPrefix : undefined;
        firstMarkdownAssigned = true;
        return (
          <Markdown
            key={`md-${idx}`}
            id={assignRootId}
            plugins={activePlugins}
            contentWidth="100%"
            density={density}
            onLinkClick={handleMarkdownLinkClick}
            components={markdownComponents}
          >
            {block.source}
          </Markdown>
        );
      })}
    </VStack>
  );
}

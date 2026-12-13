import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { Heading } from "@astryxdesign/core/Heading";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Markdown } from "@astryxdesign/core/Markdown";
import { createMarkdownHeadingLinks } from "@astryxdesign/core/Markdown/plugins";
import { Outline, useOutlineFromMarkdown } from "@astryxdesign/core/Outline";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import { type Api, useRead } from "../host";
import { t, useLocale } from "../i18n";
import type { Described, Values } from "./describe";
import { type Editor, EditorConflict } from "./RecordFields";

const styles = stylex.create({
  reader: {
    width: "100%",
    display: "grid",
    gridTemplateColumns: "15rem minmax(0, 1fr) 12rem",
    alignItems: "start",
  },
  side: { position: "sticky", top: spacingVars["--spacing-4"], maxHeight: "70dvh", overflowY: "auto" },
  prose: { width: "100%", maxWidth: "76ch", minWidth: 0, marginInline: "auto" },
});
const plugins = [createMarkdownHeadingLinks({ headingIdPrefix: "reading" })];

function splitBlocks(body: string) {
  const result: string[] = [];
  let fence = "";
  let current = "";
  for (const line of body.split(/\r?\n/)) {
    const marker = line.match(/^ {0,3}(`{3,}|~{3,})/)?.[1];
    if (!fence && marker) fence = marker;
    else if (fence && marker?.startsWith(fence) && line.trim() === marker) fence = "";
    if (!fence && !line.trim() && current) {
      result.push(current);
      current = "";
    } else if (current || line) current += (current ? "\n" : "") + line;
  }
  if (current) result.push(current);
  return result;
}

export function ArticleBlocks({ described, editor, listPath, id, editable, field }: {
  described: Described; editor: Editor; listPath: string; id: string; editable: boolean; field: Api.FieldInfo;
}) {
  const locale = useLocale();
  const [query, setQuery] = useState("");
  const [editing, setEditing] = useState(false);
  const [kind, setKind] = useState("paragraph");
  const [selected, setSelected] = useState<number>();
  const narrow = useMediaQuery("(max-width: 1120px)");
  const index = useRead<Api.RecordPage>(`/v1/records/${described.type}?` + new URLSearchParams({ limit: "200", search: query }));
  const localized = (values: Values, key: string) => String(values[key + (locale === "en" ? "en" : "zh")] || values[key] || "");
  const translation = field.name + (locale === "en" ? "en" : "zh");
  const name = described.field(translation) ? translation : field.name;
  const parameter = described.edit?.payload.find(p => p.name === name);
  const [draft, setDraft] = useState<string[]>();
  const body = editing && draft ? String(editor.values[name] ?? "") : localized(editor.values, field.name);
  const outline = useOutlineFromMarkdown(body, { plugins });
  const blocks = draft?.join("\n\n") === body ? draft : splitBlocks(body);
  const templates: Record<string, string> = {
    paragraph: t("New paragraph"), heading: "## " + t("New heading"),
    list: "- " + t("List item"), quote: "> " + t("Quote"), code: "```\n" + t("Code") + "\n```",
  };
  const update = (next: string[], cursor: number | undefined, commit = true) => {
    if (!parameter) return;
    setDraft(next);
    setSelected(cursor);
    editor.change(parameter, next.join("\n\n"));
    if (commit) editor.settle();
  };
  const move = (from: number, to: number) => {
    const next = blocks.slice();
    next.splice(to, 0, ...next.splice(from, 1));
    update(next, to);
  };
  const contents = (
    <VStack gap={4} xstyle={narrow ? undefined : styles.side}>
      <TextInput label={t("Filter docs")} isLabelHidden placeholder={t("Filter docs")} value={query} onChange={setQuery} />
      {index.status === "ready" ? (index.data.records as Values[]).map(row => (
        <Link key={String(row.id)} href={listPath + "/" + encodeURIComponent(String(row.id)) + "/blocks"} isStandalone>
          <Text type="body" weight={row.id === id ? "semibold" : "normal"} color={row.id === id ? "primary" : "secondary"}>
            {localized(row, "title") || described.name(row, String(row.id))}
          </Text>
        </Link>
      )) : index.status !== "loading" && <Banner status="error" title={index.reason} />}
    </VStack>
  );
  return (
    <VStack gap={8} xstyle={narrow ? undefined : styles.reader}>
      {!narrow && contents}
      <VStack gap={5} xstyle={styles.prose}>
        <HStack gap={2} wrap="wrap" vAlign="center">
          <Heading level={2} type="display-3">{localized(editor.values, "title") || described.name(editor.values, id)}</Heading>
          <StackItem size="fill" />
          {editable && parameter && <Button label={editing ? t("Reading view") : t("Edit blocks")} variant="secondary"
            onClick={() => { setDraft(undefined); setEditing(!editing); setSelected(undefined); }} />}
        </HStack>
        {localized(editor.values, "summary") && <Text type="large" color="secondary">{localized(editor.values, "summary")}</Text>}
        {editor.conflict && <EditorConflict editor={editor} described={described} />}
        {editor.status[name]?.type === "error" && <Banner status="error" title={editor.status[name].message || t("Not saved")} />}
        {!editable && parameter && <Text type="supporting">{t("Withdraw this article before editing its blocks.")}</Text>}
        <Divider />
        {editing && editable ? (
          <>
            {blocks.map((block, i) => {
              const prefix = block.match(/^(?:#{1,6}|>|[-*+]) +/)?.[0] ?? "";
              const code = block.match(/^(```[^\n]*\n)([\s\S]*)(\n```)$/);
              const content = code ? code[2] : block.slice(prefix.length);
              return (
                <VStack key={i} gap={3}>
                  <HStack gap={1} wrap="wrap">
                    <Button label={t("Edit block") + " " + (i + 1)} size="sm" variant={selected === i ? "secondary" : "ghost"} onClick={() => setSelected(i)} />
                    <StackItem size="fill" />
                    <Button label={t("Move up")} variant="ghost" size="sm" isDisabled={!i} onClick={() => move(i, i - 1)} />
                    <Button label={t("Move down")} variant="ghost" size="sm" isDisabled={i === blocks.length - 1} onClick={() => move(i, i + 1)} />
                    <Button label={t("Remove block")} variant="ghost" size="sm" isDisabled={blocks.length === 1}
                      onClick={() => update(blocks.filter((_, index) => index !== i), undefined)} />
                  </HStack>
                  {selected === i && <TextArea label={t("Block content")} rows={Math.min(14, block.split("\n").length + 1)}
                    value={content} onChange={value => {
                      const next = code ? code[1] + value + code[3] : prefix + value;
                      update(blocks.map((text, index) => index === i ? next : text), i, false);
                    }}
                    onBlur={editor.settle} />}
                  <Markdown contentWidth="100%">{block}</Markdown>
                  <Divider />
                </VStack>
              );
            })}
            <HStack gap={2} vAlign="end" wrap="wrap">
              <Selector label={t("Block type")} value={kind} onChange={setKind} options={[
                { value: "paragraph", label: t("Paragraph") }, { value: "heading", label: t("Heading") },
                { value: "list", label: t("List") }, { value: "quote", label: t("Quote") }, { value: "code", label: t("Code") },
              ]} />
              <Button label={t("Add block")} onClick={() => update([...blocks, templates[kind]], blocks.length)} />
            </HStack>
          </>
        ) : <Markdown id="reading" plugins={plugins} contentWidth="100%">{body}</Markdown>}
      </VStack>
      {!narrow && !editing && outline.length > 0 && <VStack gap={3} xstyle={styles.side}>
        <Text type="body" weight="semibold">{t("On this page")}</Text>
        <Outline items={outline} density="compact" />
      </VStack>}
      {narrow && contents}
    </VStack>
  );
}

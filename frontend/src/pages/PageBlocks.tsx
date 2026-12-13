import { AlertDialog } from "@astryxdesign/core/AlertDialog";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Selector } from "@astryxdesign/core/Selector";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { Theme } from "@astryxdesign/core/theme";
import { useAppearance } from "../shell/appearance";
import { platformPublicTheme } from "./platform-public";
import "./platform-public.css";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import { type Api, type PublicPortalSectionView, reasonOf, send, useRead } from "../host";
import { t, useLocale } from "../i18n";
import { useRecordHref } from "../recordRoutes";
import { type Described, type Values } from "./describe";
import { ParameterInput } from "./ParameterInput";
import { PublicSectionBlock } from "./PublicSections";
import { EditorConflict, useEditor } from "./RecordFields";
import type { Line } from "./recordLinesModel";

const styles = stylex.create({
  split: { display: "grid", gridTemplateColumns: "minmax(0, 1fr) 20rem", alignItems: "start" },
  preview: { width: "100%", minWidth: 0, backgroundColor: "var(--color-cover)" },
});

type BlockResult = Promise<void>;
type BlockSet = { set: Api.RecordSet; child: Described };
type PageProps = BlockSet & { parent: string; id: string; slug: string; editable: boolean; siteType?: string; siteId: string };

export function PageBlocks({ parent, id, slug, child, set, editable, siteType, siteId }: PageProps) {
  const locale = useLocale();
  const site = useRead<Api.RecordView>(siteType && siteId ? `/v1/records/${siteType}/${encodeURIComponent(siteId)}` : null);
  const meta = site.status === "ready" ? site.data.values : undefined;
  const brand = meta?.defaultpage === slug ? String(meta[locale === "en" ? "titleen" : "titlezh"] || meta.title) : undefined;
  const assetType = child.field("asset")?.ref;
  const assets = useRead<Api.RecordPage>(assetType ? `/v1/records/${assetType}?limit=500` : null);
  const images = new Map(assets.status === "ready" ? (assets.data.records as Line[]).map(row => [row.id, row]) : []);
  const read = useRead<Api.RecordSetResult>(`/v1/record-sets/${parent}/${encodeURIComponent(id)}/${set.name}`);
  const [kind, setKind] = useState("feature_grid");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [removing, setRemoving] = useState<Line>();
  const [active, setActive] = useState("");
  if (read.status === "loading") return <Skeleton height={120} />;
  if (read.status !== "ready") return <Banner status="error" title={read.reason} />;
  const rows = read.data.records as Line[];
  const type = child.field("sectionkind")!;
  const choices = (type.choices ?? []).map((value, i) => ({ value, label: t(type.choiceTitles?.[i] ?? value) }))
    .filter(choice => ["hero", "feature_grid", "live_sandbox", "catalog", "faq", "cta_band", "markdown", "code_showcase"].includes(choice.value));
  const via = child.entity.fields.find(field => field.ref === parent && field.inverse === set.from);
  const archive = child.action(child.type + ".archive");
  const mutate = async (work: () => BlockResult) => {
    setBusy(true);
    setError("");
    try {
      await work();
    } catch (problem) {
      setError(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };
  const add = () => mutate(async () => {
    const created = await send(child.create!, crypto.randomUUID(), {
      [via!.name]: id, sectionkind: kind, rowposition: Number(rows.at(-1)?.rowposition ?? 0) + 10,
      title: choices.find(choice => choice.value === kind)!.label,
    }, 0);
    setActive(created.id);
  });
  const move = (index: number, direction: number) => mutate(async () => {
    const row = rows[index];
    const neighbor = rows[index + direction];
    const after = rows[index + direction * 2];
    const position = Number(neighbor.rowposition);
    const gap = after ? Math.abs(Number(after.rowposition) - position) : 20;
    if (gap > 1) {
      await send(child.edit!, row.id, { rowposition: position + direction * Math.floor(gap / 2) }, row.revision);
    } else {
      await send(child.edit!, row.id, { rowposition: position }, row.revision);
      await send(child.edit!, neighbor.id, { rowposition: Number(row.rowposition) }, neighbor.revision);
    }
  });
  return (
    <VStack gap={6}>
      {error && <Banner status="error" title={error} />}
      {!editable && <Text type="supporting">{t("Withdraw this page before editing its blocks.")}</Text>}
      {rows.map((row, i) => (
        <VStack key={row.id} gap={4}>
          {editable && child.edit && (
            <HStack gap={2} vAlign="center" wrap="wrap">
              <Button label={active === row.id ? t("Close") : t("Edit block") + " " + (i + 1)} size="sm"
                onClick={() => setActive(active === row.id ? "" : row.id)} />
              <Text type="supporting">{choices.find(c => c.value === row.sectionkind)?.label}</Text>
              <StackItem size="fill" />
              <Button label={t("Move up")} variant="ghost" size="sm" isDisabled={busy || !i} onClick={() => void move(i, -1)} />
              <Button label={t("Move down")} variant="ghost" size="sm" isDisabled={busy || i === rows.length - 1} onClick={() => void move(i, 1)} />
              {archive && <Button label={t("Remove block")} variant="ghost" size="sm" isDisabled={busy} onClick={() => setRemoving(row)} />}
            </HStack>
          )}
          <SectionRow row={row} child={child} images={images} slug={slug} brand={brand} editing={editable && active === row.id}
            withheld={read.data.authorization?.elements.find(item => item.record === row.id)?.decision.withheld} />
          <Divider />
        </VStack>
      ))}
      {editable && child.create && via && <HStack gap={3} vAlign="end" wrap="wrap">
        <Selector label={t("Block type")} value={kind} onChange={setKind} options={choices} />
        <Button label={t("Add block")} variant="primary" isDisabled={busy} onClick={() => void add()} />
      </HStack>}
      {removing && archive && <AlertDialog isOpen title={t("Remove block")} description={String(removing.title)}
        actionLabel={t("Remove block")} cancelLabel={t("Cancel")} actionVariant="destructive" onOpenChange={() => setRemoving(undefined)}
        onAction={() => { setRemoving(undefined); void mutate(async () => { await send(archive, removing.id, {}, removing.revision); }); }} />}
    </VStack>
  );
}

function SectionRow({ row, child, images, slug, brand, editing, withheld }: {
  row: Line; child: Described; images: Map<string, Line>; slug: string; brand?: string; editing: boolean; withheld?: string[];
}) {
  const locale = useLocale();
  const href = useRecordHref();
  const narrow = useMediaQuery("(max-width: 1120px)");
  const editor = useEditor(child, row.id, row, row.revision);
  const values = editor.values;
  const set = !["hero", "cta_band", "markdown"].includes(String(values.sectionkind)) && child.entity.sets?.find(candidate => candidate.name === "items");
  const children = useRead<Api.RecordSetResult>(set ? `/v1/record-sets/${child.type}/${encodeURIComponent(row.id)}/${set.name}` : null);
  const suffix = locale === "en" ? "en" : "zh";
  const text = (record: Values, key: string) => String(record[key + suffix] || record[key] || "");
  const mediaFor = (id: unknown) => {
    const asset = images.get(String(id));
    return asset && {
      track: text(asset, "track"), alt: text(asset, "alt"), caption: text(asset, "caption"),
      url: text(asset, "filepath"), lightUrl: text(asset, "lightpath"), darkUrl: text(asset, "darkpath"),
      lightEnUrl: text(asset, "lightenpath"), darkEnUrl: text(asset, "darkenpath"),
      lightZhUrl: text(asset, "lightzhpath"), darkZhUrl: text(asset, "darkzhpath"),
    };
  };
  const section: PublicPortalSectionView = {
    id: row.id, kind: String(values.sectionkind), rowPosition: Number(values.rowposition),
    title: text(values, "title"), body: text(values, "body"), eyebrow: text(values, "eyebrow"),
    ctaPrimaryLabel: text(values, "ctaprimarylabel"), ctaPrimaryHref: text(values, "ctaprimaryhref"),
    ctaSecondaryLabel: text(values, "ctasecondarylabel"), ctaSecondaryHref: text(values, "ctasecondaryhref"),
    code: text(values, "code"), codeLanguage: text(values, "codelanguage"), codeTitle: text(values, "codetitle"),
    matrixHeaders: text(values, "matrixheaders").split(",").map(s => s.trim()).filter(Boolean),
    media: mediaFor(values.asset),
    items: children.status === "ready" ? (children.data.records as Line[]).map(item => ({
      id: item.id, media: mediaFor(item.asset), title: text(item, "title"), description: text(item, "description"), href: text(item, "href"),
      value: text(item, "value"), badge: text(item, "badge"), sourceRef: text(item, "sourceref"),
      col2: text(item, "col2"), col3: text(item, "col3"), code: text(item, "code"), language: text(item, "codelanguage"),
    })) : [],
  };
  const fields = ["sectionkind", "eyebrow", "title", "body", "asset"];
  if (["hero", "cta_band"].includes(section.kind)) fields.push("ctaprimarylabel", "ctaprimaryhref", "ctasecondarylabel", "ctasecondaryhref");
  if (["live_sandbox", "comparison"].includes(section.kind)) fields.push("matrixheaders");
  if (["live_sandbox", "markdown", "code_showcase"].includes(section.kind)) fields.push("code", "codelanguage", "codetitle");
  return (
    <VStack gap={6} xstyle={editing && !narrow ? styles.split : undefined}>
      <Theme theme={platformPublicTheme} mode={useAppearance()}>
        <VStack padding={5} xstyle={styles.preview}>
          {children.status === "error" || children.status === "refused" ? <Banner status="error" title={children.reason} /> :
            <PublicSectionBlock section={section} pageSlug={slug} brand={brand} preview />}
        </VStack>
      </Theme>
      {editor.conflict && <EditorConflict editor={editor} described={child} />}
      {editor.leave && <AlertDialog isOpen title={t("Discard unsaved changes?")}
        description={t("The record could not be saved. Stay to correct the input or discard it and leave.")}
        cancelLabel={t("Stay")} actionLabel={t("Discard")} onAction={() => editor.leave?.(true)}
        onOpenChange={open => !open && editor.leave?.(false)} />}
      {editing && <VStack gap={3} onBlur={editor.settle}>
        {fields.map(key => {
          const name = child.field(key + suffix) ? key + suffix : key;
          const parameter = child.edit?.payload.find(p => p.name === name);
          if (!parameter || withheld?.includes(name) || !child.editable.has(name)) return null;
          if (child.field(name)?.type === "longtext") return (
            <TextArea key={name} label={t(child.field(name)!.title)} value={String(values[name] ?? values[key] ?? "")} rows={4}
              status={editor.status[name]} onChange={value => editor.change(parameter, value)} />
          );
          return <ParameterInput key={name} parameter={parameter} described={child.entity} value={values[name] ?? values[key]}
            form={values} status={editor.status[name]} onChange={value => editor.change(parameter, value)} />;
        })}
        <Link href={href(child.type, row.id)}>{t("Edit all fields and items")}</Link>
      </VStack>}
    </VStack>
  );
}

import { AlertDialog } from "@astryxdesign/core/AlertDialog";
import { Badge } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { FileInput } from "@astryxdesign/core/FileInput";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { Heading, Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { ChevronRightIcon, LinkIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useEffect, useState } from "react";
import { useRecordHref } from "../recordRoutes";
import { type Api, type Read, request, requestBlob, reread, useRead, reasonOf, send } from "../host";
import { t } from "../i18n";
import { AttachmentGallery, useFilePasteAndDrop } from "./AttachmentGallery";
import { iconOf } from "./icons";
import { AudioSlot, detectSafeMime, kindOf, MediaPreview } from "./MediaPreview";
import type { Values } from "./describe";
import { shown } from "./values";

type Section = Read<Api.RecordSectionView>;
type Attached = { id: string; revision?: number; name: string; size: number; contentType: string; by?: string };

const styles = stylex.create({
  header: {
    borderBlockEndColor: colorVars["--color-border"],
    borderBlockEndStyle: "solid",
    borderBlockEndWidth: borderVars["--border-width"],
  },
  tile: {
    display: "grid",
    placeItems: "center",
    width: 24,
    height: 24,
    flexShrink: 0,
    borderRadius: radiusVars["--radius-inner"],
    backgroundColor: colorVars["--color-background-muted"],
  },
});

function InlineAudioCard({ file, path, onFailure }: { file: Attached; path: string; onFailure: (reason: string) => void }) {
  const [url, setUrl] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    let created = "";
    requestBlob(path, controller.signal).then(
      async (blob) => {
        if (controller.signal.aborted) return;
        const bytes = new Uint8Array(await blob.arrayBuffer());
        if (controller.signal.aborted) return;
        const safeMime = detectSafeMime("audio", bytes);
        if (!safeMime) return;
        created = URL.createObjectURL(new Blob([bytes], { type: safeMime }));
        setUrl(created);
      },
      (problem) => {
        if (!controller.signal.aborted) onFailure(reasonOf(problem));
      },
    );
    return () => {
      controller.abort();
      if (created) URL.revokeObjectURL(created);
    };
  }, [path, onFailure]);
  return (
    <Card padding={3}>
      <VStack gap={2}>
        <HStack gap={2} vAlign="center">
          <Text weight="semibold">{file.name}</Text>
          <StackItem size="fill" />
          <Text type="supporting">{`${(file.size / 1024).toFixed(1)} KB`}</Text>
        </HStack>
        {url ? <AudioSlot src={url} name={file.name} /> : <Text type="supporting">{t("Loading…")}</Text>}
      </VStack>
    </Card>
  );
}

export function relatedGroups(section: Api.RecordSectionView) {
  return [...(section.related ?? []), ...(section.linked ?? [])].filter((group) => group.total > 0);
}

function RelatedGroupCard({
  group,
  type,
  route,
  domain,
  limit,
  alwaysShowAll,
}: {
  group: NonNullable<Api.RecordSectionView["related"]>[number];
  type?: Api.EntityInfo;
  route: string;
  domain: unknown[];
  limit: number;
  alwaysShowAll?: boolean;
}) {
  const rows = group.records as (Values & { id: string })[];
  const summaryFields = (type?.fields ?? []).filter((f) =>
    f.name !== type?.display && (f.type === "choice" || f.type === "money" || f.type === "decimal" || f.type === "float" || f.type === "integer")
  ).slice(0, 3);
  const showViewAll = alwaysShowAll || group.total > limit;
  return (
    <Card padding={0}>
      <HStack gap={2} vAlign="center" paddingInline={4} paddingBlock={3} xstyle={styles.header}>
        <HStack xstyle={styles.tile}>
          <Icon icon={iconOf(type?.icon, LinkIcon)} size="sm" />
        </HStack>
        <Heading level={3} accessibilityLevel={2}>{t(group.title)}</Heading>
        <Badge variant="neutral" label={String(group.total)} />
        <StackItem size="fill" />
        {showViewAll && (
          <Button
            label={t("View all")}
            variant="ghost"
            size="sm"
            href={`${route}?${new URLSearchParams({ domain: JSON.stringify(domain) })}`}
          />
        )}
      </HStack>
      <List density="balanced" hasDividers edge="bleed">
        {rows.slice(0, limit).map((row) => {
          const summary = summaryFields
            .map((f) => {
              const v = shown(row[f.name]);
              return v ? `${t(f.title)}: ${f.type === "choice" ? t(v) : v}` : "";
            })
            .filter(Boolean)
            .join(" · ");
          return (
            <ListItem
              key={row.id}
              label={(type && shown(row[type.display])) || row.id}
              description={summary || undefined}
              href={`${route}/${encodeURIComponent(row.id)}`}
              endContent={<Icon icon={ChevronRightIcon} size="sm" color="secondary" />}
            />
          );
        })}
      </List>
    </Card>
  );
}

export function RecordLinks({ read, id, entities }: { read: Section; id: string; entities: Api.EntityInfo[] }) {
  const href = useRecordHref();
  if (read.status === "loading") return <Text type="supporting">{t("Loading…")}</Text>;
  if (read.status !== "ready") return <Banner status="warning" title={t("Links could not be loaded")} description={read.reason} />;
  const groups = relatedGroups(read.data);
  return (
    <VStack gap={4}>
      {read.data.partial && <Banner status="warning" title={t("Some links are unavailable")} />}
      {!groups.length && <EmptyState headingLevel={3} title={t("No related records")} />}
      {groups.map((group) => {
        const type = entities.find((entity) => entity.type === group.type);
        const rows = group.records as (Values & { id: string })[];
        const linked = (read.data.linked ?? []).includes(group);
        const refField = type?.fields.find((f) => f.name === group.field);
        const domain = linked
          ? [["id", "in", rows.map((row) => row.id)]]
          : refField?.refType
            ? [[refField.refType, "=", rows[0]?.[refField.refType] ?? ""], [group.field, "=", id]]
            : [[group.field, "=", id]];
        return (
          <RelatedGroupCard
            key={`${group.type}/${group.field}/${linked}`}
            group={group}
            type={type}
            route={href(group.type)}
            domain={domain}
            limit={5}
            alwaysShowAll
          />
        );
      })}
    </VStack>
  );
}

export function RecordFiles({ read, attach, detach, target }: { read: Section; attach?: Api.Action; detach?: Api.Action; target: string }) {
  const me = useRead<Api.MeView>("/v1/me");
  const principal = me.status === "ready" ? me.data.principalId : "";
  const [busy, setBusy] = useState(false);
  const [removing, setRemoving] = useState<Attached>();
  const [failure, setFailure] = useState("");
  const [preview, setPreview] = useState<Attached>();
  const files = read.status === "ready" ? (read.data.files ?? []) as Attached[] : [];
  const path = (id: string) => `/v1/files/${encodeURIComponent(id)}`;
  const uploadBatch = async (batch: File[]) => {
    if (!attach || busy || batch.length === 0) return;
    setBusy(true);
    setFailure("");
    try {
      for (const file of batch) {
        const uploaded = await request<Api.Upload>(`/v1/files?${new URLSearchParams({ name: file.name })}`, { body: file });
        await send(attach, crypto.randomUUID(), { ...uploaded, target }, 0);
      }
      reread();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };
  const pasteDrop = useFilePasteAndDrop({
    enabled: Boolean(attach) && !busy,
    onFiles: (incoming) => void uploadBatch(incoming),
  });
  const download = async (file: Attached) => {
    setFailure("");
    try {
      const href = URL.createObjectURL(await requestBlob(path(file.id)));
      Object.assign(document.createElement("a"), { href, download: file.name }).click();
      setTimeout(() => URL.revokeObjectURL(href), 1000);
    } catch (problem) {
      setFailure(reasonOf(problem));
    }
  };
  const remove = async (file: Attached) => {
    if (!detach || busy) return;
    setBusy(true);
    setFailure("");
    try {
      await send(detach, file.id, {}, file.revision);
      if (preview?.id === file.id) setPreview(undefined);
      setRemoving(undefined);
      reread();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };
  const imageItems = files
    .filter((file) => kindOf({ name: file.name, contentType: file.contentType }) === "image")
    .map((file) => ({ id: file.id, path: path(file.id), name: file.name, contentType: file.contentType, size: file.size }));
  const audioItems = files.filter((file) => kindOf({ name: file.name, contentType: file.contentType }) === "audio");
  const imageGallery = imageItems.map((item) => ({ path: item.path, name: item.name, contentType: item.contentType }));
  return (
    <VStack gap={4} onPaste={pasteDrop.onPaste} {...pasteDrop.dropProps}>
      {attach && <FileInput label={t("Attach a file")} placeholder={t("Choose file")} value={null} mode="dropzone" isMultiple isLoading={busy} isDisabled={busy}
        onChange={(selected) => {
          if (!selected) return;
          void uploadBatch(Array.isArray(selected) ? selected : [selected]);
        }} />}
      {failure && <Banner status="error" title={t("The file operation did not finish")} description={failure} />}
      {read.status === "loading" && <Text type="supporting">{t("Loading…")}</Text>}
      {read.status === "ready" && read.data.partial && <Banner status="warning" title={t("Some files are unavailable")} />}
      {(read.status === "error" || read.status === "refused") && <Banner status="warning" title={t("Files could not be loaded")} description={read.reason} />}
      {read.status === "ready" && !files.length && <EmptyState headingLevel={3} title={t("No attached files")} />}
      {audioItems.map((file) => <InlineAudioCard key={file.id} file={file} path={path(file.id)} onFailure={setFailure} />)}
      {imageItems.length > 0 && <AttachmentGallery items={imageItems} scale="md" onFailure={setFailure} />}
      {files.length > 0 && (
        <List header={t("Attached files")}>
          {files.map((file) => {
            const canRemove = Boolean(detach && (!file.by || !principal || file.by === principal));
            return (
              <ListItem key={file.id} label={file.name} description={`${file.size.toLocaleString()} ${t("bytes")}`} endContent={
                <HStack gap={2}>
                  {kindOf(file) && <Button label={t("Preview")} variant="ghost" onClick={() => { setFailure(""); setPreview(file); }} />}
                  <Button label={t("Download")} variant="secondary" onClick={() => download(file)} />
                  {canRemove && <Button label={t("Remove")} variant="ghost" isDisabled={busy} onClick={() => { setFailure(""); setRemoving(file); }} />}
                </HStack>
              } />
            );
          })}
        </List>
      )}
      {removing && (
        <AlertDialog
          isOpen
          title={t("Remove file?")}
          description={t("Remove {name} from this record? It stays in the record's history.").replace("{name}", removing.name)}
          cancelLabel={t("Cancel")}
          actionLabel={t("Remove")}
          actionVariant="destructive"
          onOpenChange={(open) => !open && !busy && setRemoving(undefined)}
          onAction={() => void remove(removing)}
        />
      )}
      {preview && (
        <MediaPreview
          media={{ path: path(preview.id), name: preview.name, contentType: preview.contentType }}
          gallery={kindOf(preview) === "image" ? imageGallery : undefined}
          onClose={() => setPreview(undefined)}
          onFailure={setFailure}
        />
      )}
    </VStack>
  );
}

export function DownstreamDocuments({ read, id, entities, inlineTypes }: { read: Section; id: string; entities: Api.EntityInfo[]; inlineTypes: ReadonlySet<string> }) {
  const href = useRecordHref();
  if (read.status !== "ready") return null;
  const groups = relatedGroups(read.data).filter((group) => !inlineTypes.has(group.type));
  if (!groups.length) return null;
  return (
    <VStack gap={4}>
      <Heading level={3} accessibilityLevel={2}>{t("Downstream documents")}</Heading>
      {groups.map((group) => {
        const type = entities.find((entity) => entity.type === group.type);
        const rows = group.records as (Values & { id: string })[];
        const linked = (read.data.linked ?? []).includes(group);
        const refField = type?.fields.find((f) => f.name === group.field);
        const domain = linked
          ? [["id", "in", rows.map((row) => row.id)]]
          : refField?.refType
            ? [[refField.refType, "=", rows[0]?.[refField.refType] ?? ""], [group.field, "=", id]]
            : [[group.field, "=", id]];
        return (
          <RelatedGroupCard
            key={`${group.type}/${group.field}/${linked}`}
            group={group}
            type={type}
            route={href(group.type)}
            domain={domain}
            limit={10}
          />
        );
      })}
    </VStack>
  );
}

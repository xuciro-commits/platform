import { Button } from "@astryxdesign/core/Button";
import { Carousel } from "@astryxdesign/core/Carousel";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Thumbnail } from "@astryxdesign/core/Thumbnail";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { ArrowDownTrayIcon, DocumentTextIcon, PaperClipIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type ClipboardEvent, type DragEvent, useCallback, useMemo, useRef, useState } from "react";
import { reasonOf, requestBlob, useBlobState } from "../host";
import { t } from "../i18n";
import { kindOf, type Media, MediaPreview } from "./MediaPreview";

export type PlatformAttachment = {
  id: string;
  path?: string;
  name: string;
  contentType?: string;
  size?: number;
  localUrl?: string;
  isLoading?: boolean;
};

export type ThumbnailScale = "sm" | "md" | "lg";

const styles = stylex.create({
  thumbSm: { width: 64 },
  thumbMd: { width: 96 },
  thumbLg: { width: 148 },
});

function formatByteSize(bytes?: number): string {
  if (bytes == null || !Number.isFinite(bytes) || bytes <= 0) return "";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function MediaThumbnail({
  item,
  scale = "md",
  onClick,
  onRemove,
}: {
  item: PlatformAttachment;
  scale?: ThumbnailScale;
  onClick?: () => void;
  onRemove?: () => void;
}) {
  const blob = useBlobState(item.localUrl ? null : (item.path ?? null));
  const src = item.localUrl || blob.url;
  const loading = Boolean(item.isLoading || (!item.localUrl && blob.loading));
  const scaleStyle = scale === "sm" ? styles.thumbSm : scale === "lg" ? styles.thumbLg : styles.thumbMd;
  return (
    <Thumbnail
      src={src}
      alt={item.name}
      label={item.name}
      isLoading={loading}
      xstyle={scaleStyle}
      onClick={onClick}
      onRemove={onRemove ? () => onRemove() : undefined}
    />
  );
}

export async function downloadPlatformFile(path: string, name: string): Promise<void> {
  const href = URL.createObjectURL(await requestBlob(path));
  Object.assign(document.createElement("a"), { href, download: name }).click();
  window.setTimeout(() => URL.revokeObjectURL(href), 1000);
}

export function AttachmentGallery({
  items,
  scale = "lg",
  layout = "wrap",
  showFileSize = true,
  onRemove,
  onFailure,
}: {
  items: PlatformAttachment[];
  scale?: ThumbnailScale;
  layout?: "wrap" | "carousel";
  showFileSize?: boolean;
  onRemove?: (index: number, item: PlatformAttachment) => void;
  onFailure?: (reason: string) => void;
}) {
  const toast = useToast();
  const [activeMedia, setActiveMedia] = useState<Media | null>(null);

  const reportFailure = useCallback(
    (reason: string) => {
      if (onFailure) onFailure(reason);
      else toast({ body: reason, type: "error" });
    },
    [onFailure, toast],
  );

  const indexed = useMemo(
    () =>
      items.map((item, index) => ({
        item,
        index,
        kind: kindOf({ name: item.name, contentType: item.contentType }),
      })),
    [items],
  );

  const images = useMemo(() => indexed.filter((entry) => entry.kind === "image"), [indexed]);
  const files = useMemo(() => indexed.filter((entry) => entry.kind !== "image"), [indexed]);
  const imageGallery = useMemo<Media[]>(
    () =>
      images
        .filter((entry) => Boolean(entry.item.path))
        .map((entry) => ({
          path: entry.item.path!,
          name: entry.item.name,
          contentType: entry.item.contentType,
        })),
    [images],
  );

  if (items.length === 0) return null;

  const openOrDownload = (entry: PlatformAttachment, kind?: "image" | "pdf" | "text" | "audio") => {
    if (!entry.path) return;
    if (kind) {
      setActiveMedia({ path: entry.path, name: entry.name, contentType: entry.contentType });
      return;
    }
    void downloadPlatformFile(entry.path, entry.name).catch((problem) => reportFailure(reasonOf(problem)));
  };

  const renderImageNode = ({ item, index }: { item: PlatformAttachment; index: number }) => (
    <MediaThumbnail
      key={`${item.id}-${index}`}
      item={item}
      scale={scale}
      onClick={
        item.path
          ? () => setActiveMedia({ path: item.path!, name: item.name, contentType: item.contentType })
          : undefined
      }
      onRemove={onRemove ? () => onRemove(index, item) : undefined}
    />
  );

  const renderFileNode = ({
    item,
    index,
    kind,
  }: {
    item: PlatformAttachment;
    index: number;
    kind: "pdf" | "text" | "audio" | undefined;
  }) => {
    const sizeText = showFileSize ? formatByteSize(item.size) : "";
    const label = sizeText ? `${item.name} (${sizeText})` : item.name;
    const FileIcon = kind === "pdf" || kind === "text" ? DocumentTextIcon : PaperClipIcon;
    if (onRemove) {
      return (
        <Token
          key={`${item.id}-${index}`}
          size="sm"
          icon={<Icon icon={FileIcon} size="xsm" />}
          label={label}
          onClick={item.path ? () => openOrDownload(item, kind) : undefined}
          onRemove={() => onRemove(index, item)}
        />
      );
    }
    return (
      <HStack key={`${item.id}-${index}`} gap={0.5} vAlign="center">
        <Button
          size="sm"
          variant="secondary"
          icon={<Icon icon={FileIcon} size="sm" />}
          label={label}
          onClick={() => openOrDownload(item, kind)}
        />
        {item.path && kind && (
          <IconButton
            size="sm"
            variant="ghost"
            label={t("Download")}
            tooltip={t("Download")}
            icon={<Icon icon={ArrowDownTrayIcon} size="sm" />}
            onClick={() =>
              void downloadPlatformFile(item.path!, item.name).catch((problem) => reportFailure(reasonOf(problem)))
            }
          />
        )}
      </HStack>
    );
  };

  return (
    <VStack gap={1.5}>
      {layout === "carousel" ? (
        <Carousel gap={1.5} aria-label={t("Attachments")}>
          {images.map(renderImageNode)}
          {files.map(({ item, index, kind }) => renderFileNode({ item, index, kind: kind === "image" ? undefined : kind }))}
        </Carousel>
      ) : (
        <>
          {images.length > 0 && (
            <HStack gap={1.5} wrap="wrap" vAlign="center">
              {images.map(renderImageNode)}
            </HStack>
          )}
          {files.length > 0 && (
            <HStack gap={1.5} wrap="wrap" vAlign="center">
              {files.map(({ item, index, kind }) => renderFileNode({ item, index, kind: kind === "image" ? undefined : kind }))}
            </HStack>
          )}
        </>
      )}

      {activeMedia && (
        <MediaPreview
          media={activeMedia}
          gallery={kindOf(activeMedia) === "image" ? imageGallery : undefined}
          onClose={() => setActiveMedia(null)}
          onFailure={reportFailure}
        />
      )}
    </VStack>
  );
}

function normalizeClipboardFile(file: File, index: number): File {
  const generic = !file.name || /^image\.[a-z0-9]+$/i.test(file.name) || /^blob$/i.test(file.name);
  if (!generic) return file;
  const extFromType = file.type.split("/")[1]?.split(";")[0]?.trim() || "png";
  const ext = extFromType === "jpeg" ? "jpg" : extFromType;
  const iso = new Date().toISOString().replace(/[-:]/g, "").replace(/\..+$/, "").replace("T", "-");
  const suffix = index > 0 ? `-${index + 1}` : "";
  return new File([file], `screenshot-${iso}${suffix}.${ext}`, { type: file.type || "image/png" });
}

export function useFilePasteAndDrop({
  enabled = true,
  onFiles,
}: {
  enabled?: boolean;
  onFiles: (files: File[]) => void;
}) {
  const [isDragOver, setIsDragOver] = useState(false);
  const depthRef = useRef(0);
  const handlerRef = useRef(onFiles);
  handlerRef.current = onFiles;

  const onPaste = useCallback(
    (event: ClipboardEvent<HTMLElement>) => {
      if (!enabled) return;
      const items = Array.from(event.clipboardData?.items ?? []);
      const extracted: File[] = [];
      for (const entry of items) {
        if (entry.kind !== "file") continue;
        const file = entry.getAsFile();
        if (file) extracted.push(normalizeClipboardFile(file, extracted.length));
      }
      if (extracted.length === 0) return;
      event.preventDefault();
      handlerRef.current(extracted);
    },
    [enabled],
  );

  const onDragEnter = useCallback(
    (event: DragEvent<HTMLElement>) => {
      if (!enabled || !event.dataTransfer?.types.includes("Files")) return;
      event.preventDefault();
      depthRef.current += 1;
      setIsDragOver(true);
    },
    [enabled],
  );

  const onDragOver = useCallback(
    (event: DragEvent<HTMLElement>) => {
      if (!enabled || !event.dataTransfer?.types.includes("Files")) return;
      event.preventDefault();
      event.dataTransfer.dropEffect = "copy";
      if (!isDragOver) setIsDragOver(true);
    },
    [enabled, isDragOver],
  );

  const onDragLeave = useCallback(
    (event: DragEvent<HTMLElement>) => {
      if (!enabled) return;
      event.preventDefault();
      depthRef.current = Math.max(0, depthRef.current - 1);
      if (depthRef.current === 0) setIsDragOver(false);
    },
    [enabled],
  );

  const onDrop = useCallback(
    (event: DragEvent<HTMLElement>) => {
      if (!enabled) return;
      event.preventDefault();
      depthRef.current = 0;
      setIsDragOver(false);
      const dropped = Array.from(event.dataTransfer?.files ?? []);
      if (dropped.length > 0) handlerRef.current(dropped);
    },
    [enabled],
  );

  return {
    isDragOver,
    onPaste,
    dropProps: {
      onDragEnter,
      onDragOver,
      onDragLeave,
      onDrop,
    },
  };
}

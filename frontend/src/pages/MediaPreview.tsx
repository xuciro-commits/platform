import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Layout, LayoutContent, VStack } from "@astryxdesign/core/Layout";
import { Lightbox } from "@astryxdesign/core/Lightbox";
import { Markdown } from "@astryxdesign/core/Markdown";
import { Spinner } from "@astryxdesign/core/Spinner";
import { radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import adobeGb1Ucs2Url from "pdfjs-dist/cmaps/Adobe-GB1-UCS2.bcmap?url";
import uniGbUtf16HUrl from "pdfjs-dist/cmaps/UniGB-UTF16-H.bcmap?url";
import pdfWorkerUrl from "pdfjs-dist/build/pdf.worker.min.mjs?url";
import { type ReactNode, useEffect, useMemo, useRef, useState } from "react";
import { createPdfBinaryDataFactory, reasonOf, requestBlob } from "../host";
import { t } from "../i18n";

export type Media = { path: string; name: string; contentType?: string };
export type MediaKind = "image" | "pdf" | "text" | "audio";

const styles = stylex.create({
  page: { width: "100%", height: "auto", borderRadius: radiusVars["--radius-element"] },
  audio: { width: "100%" },
  loading: { minHeight: 160, alignItems: "center", justifyContent: "center" },
});

const byType: Record<string, MediaKind> = {
  "image/png": "image",
  "image/jpeg": "image",
  "image/webp": "image",
  "image/gif": "image",
  "image/avif": "image",
  "application/pdf": "pdf",
  "text/markdown": "text",
  "text/plain": "text",
  "audio/mp4": "audio",
  "audio/m4a": "audio",
  "audio/x-m4a": "audio",
  "audio/ogg": "audio",
  "audio/wav": "audio",
  "audio/x-wav": "audio",
  "audio/mpeg": "audio",
  "audio/webm": "audio",
};

const byExtension: Record<string, MediaKind> = {
  png: "image",
  jpg: "image",
  jpeg: "image",
  webp: "image",
  gif: "image",
  avif: "image",
  pdf: "pdf",
  md: "text",
  txt: "text",
  m4a: "audio",
  ogg: "audio",
  wav: "audio",
  mp3: "audio",
  webm: "audio",
};

export function kindOf(media: Pick<Media, "name" | "contentType">): MediaKind | undefined {
  return (
    (media.contentType && byType[media.contentType.split(";")[0].trim()]) ||
    byExtension[media.name.split(".").pop()?.toLowerCase() ?? ""]
  );
}

export function detectSafeMime(kind: MediaKind, bytes: Uint8Array): string | null {
  if (kind === "pdf") {
    return bytes.length >= 5 && bytes[0] === 0x25 && bytes[1] === 0x50 && bytes[2] === 0x44 && bytes[3] === 0x46 && bytes[4] === 0x2d
      ? "application/pdf"
      : null;
  }
  if (kind === "audio") {
    if (bytes.length >= 12 && bytes[4] === 0x66 && bytes[5] === 0x74 && bytes[6] === 0x79 && bytes[7] === 0x70) return "audio/mp4";
    if (bytes.length >= 4 && bytes[0] === 0x4f && bytes[1] === 0x67 && bytes[2] === 0x67 && bytes[3] === 0x53) return "audio/ogg";
    if (bytes.length >= 12 && bytes[0] === 0x52 && bytes[1] === 0x49 && bytes[2] === 0x46 && bytes[3] === 0x46 && bytes[8] === 0x57 && bytes[9] === 0x41 && bytes[10] === 0x56 && bytes[11] === 0x45) return "audio/wav";
    if (bytes.length >= 3 && bytes[0] === 0x49 && bytes[1] === 0x44 && bytes[2] === 0x33) return "audio/mpeg";
    if (bytes.length >= 2 && bytes[0] === 0xff && (bytes[1] & 0xe0) === 0xe0) return "audio/mpeg";
    if (bytes.length >= 4 && bytes[0] === 0x1a && bytes[1] === 0x45 && bytes[2] === 0xdf && bytes[3] === 0xa3) return "audio/webm";
    return null;
  }
  if (kind === "image") {
    if (bytes.length >= 8 && bytes[0] === 0x89 && bytes[1] === 0x50 && bytes[2] === 0x4e && bytes[3] === 0x47) return "image/png";
    if (bytes.length >= 3 && bytes[0] === 0xff && bytes[1] === 0xd8 && bytes[2] === 0xff) return "image/jpeg";
    if (
      bytes.length >= 12 &&
      bytes[0] === 0x52 &&
      bytes[1] === 0x49 &&
      bytes[2] === 0x46 &&
      bytes[3] === 0x46 &&
      bytes[8] === 0x57 &&
      bytes[9] === 0x45 &&
      bytes[10] === 0x42 &&
      bytes[11] === 0x50
    ) {
      return "image/webp";
    }
    if (bytes.length >= 6 && bytes[0] === 0x47 && bytes[1] === 0x49 && bytes[2] === 0x46 && bytes[3] === 0x38) return "image/gif";
    if (bytes.length >= 12 && bytes[4] === 0x66 && bytes[5] === 0x74 && bytes[6] === 0x79 && bytes[7] === 0x70) return "image/avif";
    return null;
  }
  return "text/plain";
}

function ImageGalleryViewer({
  items,
  initialIndex,
  onClose,
  onFailure,
}: {
  items: Media[];
  initialIndex: number;
  onClose: () => void;
  onFailure: (reason: string) => void;
}) {
  const [index, setIndex] = useState(() => Math.max(0, Math.min(initialIndex, items.length - 1)));
  const [urls, setUrls] = useState<Record<string, string>>({});
  const callbacks = useRef({ onClose, onFailure });
  callbacks.current = { onClose, onFailure };

  useEffect(() => {
    setIndex(Math.max(0, Math.min(initialIndex, items.length - 1)));
  }, [initialIndex, items.length]);

  useEffect(() => {
    const controller = new AbortController();
    const created: string[] = [];
    void Promise.all(
      items.map(async (entry) => {
        const answer = await requestBlob(entry.path, controller.signal);
        const bytes = new Uint8Array(await answer.arrayBuffer());
        const safeMime = detectSafeMime("image", bytes);
        if (!safeMime) throw new Error(t("This file could not be shown"));
        const url = URL.createObjectURL(new Blob([bytes], { type: safeMime }));
        created.push(url);
        return [entry.path, url] as const;
      }),
    ).then(
      (pairs) => {
        if (controller.signal.aborted) return;
        setUrls(Object.fromEntries(pairs));
      },
      (problem) => {
        if (controller.signal.aborted) return;
        callbacks.current.onFailure(reasonOf(problem));
        callbacks.current.onClose();
      },
    );
    return () => {
      controller.abort();
      for (const u of created) URL.revokeObjectURL(u);
    };
  }, [items]);

  const readyItems = useMemo(
    () =>
      items
        .filter((entry) => Boolean(urls[entry.path]))
        .map((entry) => ({ src: urls[entry.path], alt: entry.name, caption: entry.name })),
    [items, urls],
  );

  if (readyItems.length === 0) return null;
  if (readyItems.length === 1) {
    return <Lightbox isOpen hasZoom media={readyItems[0]} onOpenChange={(open) => !open && onClose()} />;
  }
  const clampedIndex = Math.max(0, Math.min(index, readyItems.length - 1));
  return (
    <Lightbox
      isOpen
      hasZoom
      media={readyItems}
      index={clampedIndex}
      onIndexChange={setIndex}
      onOpenChange={(open) => !open && onClose()}
    />
  );
}

function Reader({ media, blob, onClose, children }: { media: Media; blob?: Blob; onClose: () => void; children: ReactNode }) {
  const download = () => {
    if (!blob) return;
    const url = URL.createObjectURL(blob);
    const link = window.document.createElement("a");
    link.href = url;
    link.download = media.name;
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };
  return (
    <Dialog isOpen onOpenChange={onClose} width={880} maxHeight="88dvh">
      <Layout
        height="fill"
        padding={4}
        header={
          <DialogHeader
            title={media.name}
            onOpenChange={onClose}
            endContent={blob ? <Button label={t("Download")} variant="secondary" size="sm" onClick={download} /> : undefined}
          />
        }
        content={<LayoutContent isScrollable>{children}</LayoutContent>}
      />
    </Dialog>
  );
}

const bundledCmaps: Record<string, string> = {
  "Adobe-GB1-UCS2.bcmap": adobeGb1Ucs2Url,
  "UniGB-UTF16-H.bcmap": uniGbUtf16HUrl,
};

const BundledPdfBinaryDataFactory = createPdfBinaryDataFactory(bundledCmaps);

function PdfContent({ media, blob }: { media: Media; blob: Blob }) {
  const pages = useRef<HTMLDivElement>(null);
  const [state, setState] = useState<{ loading: boolean; failure: string }>({ loading: true, failure: "" });
  useEffect(() => {
    let live = true;
    let task: { destroy(): Promise<void> } | undefined;
    const box = pages.current;
    void (async () => {
      const pdfjs = await import("pdfjs-dist");
      pdfjs.GlobalWorkerOptions.workerSrc =
        typeof pdfWorkerUrl === "string" && pdfWorkerUrl
          ? pdfWorkerUrl
          : new URL("pdfjs-dist/build/pdf.worker.min.mjs", import.meta.url).href;
      const loading = pdfjs.getDocument({
        data: new Uint8Array(await blob.arrayBuffer()),
        cMapUrl: "bundled://cmaps/",
        cMapPacked: true,
        useWorkerFetch: false,
        useSystemFonts: true,
        BinaryDataFactory: BundledPdfBinaryDataFactory,
        enableXfa: false,
        disableFontFace: true,
        disableAutoFetch: true,
        disableStream: true,
      });
      task = loading;
      const document = await loading.promise;
      const width = (box?.clientWidth || 800) * window.devicePixelRatio;
      for (let number = 1; number <= document.numPages && live; number += 1) {
        const page = await document.getPage(number);
        const viewport = page.getViewport({ scale: width / page.getViewport({ scale: 1 }).width });
        const canvas = window.document.createElement("canvas");
        Object.assign(canvas, { width: viewport.width, height: viewport.height, className: stylex.props(styles.page).className ?? "" });
        canvas.setAttribute("aria-label", `${t("Page")} ${number}`);
        await page.render({ canvas, viewport }).promise;
        if (live) box?.append(canvas);
        if (number === 1 && live) setState({ loading: false, failure: "" });
      }
    })().catch((problem: unknown) => live && setState({ loading: false, failure: reasonOf(problem) }));
    return () => {
      live = false;
      void task?.destroy();
      box?.replaceChildren();
    };
  }, [blob]);
  return (
    <>
      {state.loading && <VStack xstyle={styles.loading}><Spinner /></VStack>}
      {state.failure && <Banner status="error" title={t("This file could not be shown")} description={state.failure} />}
      <VStack ref={pages} gap={4} role="document" aria-label={media.name} />
    </>
  );
}

export function MediaPreview({
  media,
  gallery,
  initialIndex = 0,
  onClose,
  onFailure,
}: {
  media: Media;
  gallery?: Media[];
  initialIndex?: number;
  onClose: () => void;
  onFailure: (reason: string) => void;
}) {
  const [blob, setBlob] = useState<Blob>();
  const [text, setText] = useState<string>();
  const kind = kindOf(media);
  const callbacks = useRef({ onClose, onFailure });
  callbacks.current = { onClose, onFailure };

  const imageItems = useMemo(() => {
    if (kind !== "image") return [];
    const candidates = gallery && gallery.length > 0 ? gallery.filter((item) => kindOf(item) === "image") : [media];
    return candidates.length > 0 ? candidates : [media];
  }, [kind, gallery, media]);

  useEffect(() => {
    if (!kind || kind === "image") return;
    setBlob(undefined);
    setText(undefined);
    const controller = new AbortController();
    requestBlob(media.path, controller.signal).then(
      async (answer) => {
        if (controller.signal.aborted) return;
        if (kind === "text") {
          const content = await answer.text();
          if (!controller.signal.aborted) {
            setBlob(answer);
            setText(content);
          }
          return;
        }
        const bytes = new Uint8Array(await answer.arrayBuffer());
        if (controller.signal.aborted) return;
        const safeMime = detectSafeMime(kind, bytes);
        if (!safeMime) {
          callbacks.current.onFailure(t("This file could not be shown"));
          callbacks.current.onClose();
          return;
        }
        setBlob(new Blob([bytes], { type: safeMime }));
      },
      (problem) => {
        if (controller.signal.aborted) return;
        callbacks.current.onFailure(reasonOf(problem));
        callbacks.current.onClose();
      },
    );
    return () => controller.abort();
  }, [media.path, kind]);

  if (!kind) return null;
  if (kind === "image") {
    const resolvedIndex = gallery
      ? Math.max(
          0,
          imageItems.findIndex((entry) => entry.path === media.path),
        )
      : initialIndex;
    return <ImageGalleryViewer items={imageItems} initialIndex={resolvedIndex} onClose={onClose} onFailure={onFailure} />;
  }
  return (
    <Reader media={media} blob={blob} onClose={onClose}>
      {kind === "pdf"
        ? (blob ? <PdfContent media={media} blob={blob} /> : <VStack xstyle={styles.loading}><Spinner /></VStack>)
        : kind === "audio"
          ? (blob ? <AudioContent blob={blob} name={media.name} /> : <VStack xstyle={styles.loading}><Spinner /></VStack>)
          : (text !== undefined ? <Markdown>{text}</Markdown> : <VStack xstyle={styles.loading}><Spinner /></VStack>)}
    </Reader>
  );
}

export function AudioSlot({ src, name }: { src: string; name: string }) {
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const box = host.current;
    if (!box || !src) return;
    const player = window.document.createElement("audio");
    player.controls = true;
    player.preload = "metadata";
    player.src = src;
    player.setAttribute("aria-label", name);
    player.className = stylex.props(styles.audio).className ?? "";
    box.replaceChildren(player);
    return () => {
      player.pause();
      box.replaceChildren();
    };
  }, [src, name]);
  return <VStack ref={host} />;
}

function AudioContent({ blob, name }: { blob: Blob; name: string }) {
  const [url, setUrl] = useState("");
  useEffect(() => {
    const next = URL.createObjectURL(blob);
    setUrl(next);
    return () => URL.revokeObjectURL(next);
  }, [blob]);
  if (!url) return null;
  return (
    <VStack paddingBlock={4} gap={3}>
      <AudioSlot src={url} name={name} />
    </VStack>
  );
}

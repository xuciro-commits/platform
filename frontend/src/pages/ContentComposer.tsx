import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { ChatComposer, ChatMessage, ChatMessageBubble, ChatMessageList } from "@astryxdesign/core/Chat";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Divider } from "@astryxdesign/core/Divider";
import { Heading } from "@astryxdesign/core/Heading";
import { HStack, Layout, LayoutContent, LayoutFooter, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Markdown } from "@astryxdesign/core/Markdown";
import { Selector } from "@astryxdesign/core/Selector";
import { Spinner } from "@astryxdesign/core/Spinner";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Theme } from "@astryxdesign/core/theme";
import { colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useEffect, useRef, useState } from "react";
import {
  type Api, type Composition, type ContentSource, type Draft, type Product,
  composeContent, contentText, readContent, reasonOf, saveComposition, sourceDraft,
  usePublicPage, usePublicSite, useRead,
} from "../host";
import { t, useLocale } from "../i18n";
import { navigate } from "../router";
import { useAppearance } from "../shell/appearance";
import { PublicSectionBlock } from "./PublicSections";
import { platformPublicTheme } from "./platform-public";
import "./platform-public.css";

const styles = stylex.create({
  frame: { height: "min(85dvh, 56rem)" },
  columns: {
    display: "grid", width: "100%", height: "100%", minHeight: 0,
    gridTemplateColumns: { default: "minmax(0, 1fr)", "@media (min-width: 880px)": "minmax(0, 2fr) minmax(0, 3fr)" },
    gridTemplateRows: { default: "auto auto", "@media (min-width: 880px)": "minmax(0, 1fr)" },
    overflowY: "auto",
  },
  pane: { minWidth: 0, overflowY: { default: "visible", "@media (min-width: 880px)": "auto" } },
  paper: { backgroundColor: colorVars["--color-background-muted"] },
  canvas: { backgroundColor: colorVars["--color-background-surface"], borderRadius: radiusVars["--radius-container"], minWidth: 0 },
  sample: { maxWidth: "52ch", width: "100%" },
  history: { minHeight: 0, maxHeight: "30dvh", overflowY: "auto" },
});

type Turn = { instruction: string; result: Draft };
type Props = { schema: Composition; actions: Api.Action[]; listPath: string; id?: string; close: () => void };

export default function ContentComposer({ schema, actions, listPath, id, close }: Props) {
  const locale = useLocale();
  const mode = useAppearance();
  const selection = useRead<Api.ModelSelection>("/v1/ai/model-selection?purpose=generation");
  const parents = useRead<Api.RecordPage>(id ? null : "/v1/records/" + schema.parentType + "?limit=200");
  const site = usePublicSite(locale);
  const market = usePublicPage("solutions", locale);
  const [parentId, setParent] = useState("");
  const [productId, setProduct] = useState("");
  const [source, setSource] = useState<ContentSource>();
  const [turns, setTurns] = useState<Turn[]>([]);
  const [prompt, setPrompt] = useState("");
  const [slug, setSlug] = useState("");
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState<"saving" | "writing" | "">("");
  const pending = useRef<AbortController | null>(null);
  const history = useRef<HTMLDivElement>(null);
  const page = Boolean(schema.section);

  useEffect(() => {
    let active = true;
    if (id) void readContent(schema, id).then(result => {
      if (active) setSource(result);
    }, error => { if (active) setProblem(reasonOf(error)); });
    return () => { active = false; pending.current?.abort(); };
  }, [id, schema.type]);

  useEffect(() => {
    if (history.current) history.current.scrollTop = history.current.scrollHeight;
  }, [turns, busy]);

  const model = selection.status === "ready" ? selection.data.resolvedDefault : undefined;
  const targets = parents.status === "ready" ? (parents.data.records as Record<string, unknown>[]).map(row => ({
    value: String(row.id), label: contentText(row, "title", locale),
  })) : [];
  const destination = parentId || targets[0]?.value || "";
  const productItems = market.status === "ready" ? market.data.sections?.find(s => s.kind === "catalog" || s.sourceRef === "packages")?.items ?? [] : [];
  const linked = source?.rows.find(row => row.sectionkind === "hero")?.ctaprimaryhref ?? source?.values.refdeclaration;
  const productItem = productItems.find(item => productId ? item.id === productId : linked && item.href === linked);
  const product: Product = productItem ? {
    title: productItem.title, description: productItem.description ?? "", href: productItem.href,
    version: productItem.value, asset: productItem.media?.assetId,
  } : {
    title: site.status === "ready" ? site.data.title : t("Platform"),
    description: site.status === "ready" ? site.data.tagline ?? "" : "",
    href: "/docs",
  };
  const initial = source && sourceDraft(source, locale);
  const current = turns.at(-1)?.result ?? initial;
  const loading = market.status === "loading" || Boolean(id && !source) || selection.status === "loading" || (!id && parents.status === "loading");
  const submit = async (value: string) => {
    const instruction = value.trim();
    if (!model || busy || !instruction) return;
    setProblem("");
    setBusy("writing");
    const controller = new AbortController();
    pending.current = controller;
    try {
      const named = !productId && !linked && !turns.length && productItems.find(item => {
        const key = item.href?.split("/package-")[1];
        return instruction.includes(item.title) || (key && instruction.toLowerCase().includes(key));
      });
      if (named) setProduct(named.id!);
      const context = named ? { title: named.title, description: named.description ?? "", href: named.href, version: named.value, asset: named.media?.assetId } : product;
      const next = await composeContent(schema, model, context, locale, [...turns.map(turn => turn.instruction), instruction], current, controller.signal);
      setTurns([...turns, { instruction, result: next }]);
      setPrompt("");
      if (!id && !slug) setSlug(next.slug || "draft-" + crypto.randomUUID().slice(0, 8));
    } catch (error) {
      if (!controller.signal.aborted) setProblem(reasonOf(error));
    } finally {
      pending.current = null;
      setBusy("");
    }
  };
  const save = async () => {
    if (!current || busy) return;
    setProblem("");
    setBusy("saving");
    try {
      const saved = await saveComposition(schema, actions, { ...current, slug: id ? current.slug : slug }, locale, destination, product, source);
      close();
      if (!id) await navigate(listPath + "/" + encodeURIComponent(saved) + "/blocks");
    } catch (error) {
      setProblem(reasonOf(error));
    } finally {
      setBusy("");
    }
  };
  const example = page
    ? t("Introduce this product to a team lead. Start with the main benefit, show three capabilities and answer common questions.")
    : t("Write a getting-started guide with a short introduction, numbered steps and a checklist.");
  const unavailable = selection.status === "ready" && !model ? selection.data.defaultProblem || t("Set up a generation model first.")
    : selection.status === "error" || selection.status === "refused" ? selection.reason
    : parents.status === "error" || parents.status === "refused" ? parents.reason : "";
  const canSave = turns.length > 0 && !busy && (id || (destination && /^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(slug)));

  return (
    <Dialog isOpen width={1120} padding={0} purpose="form" onOpenChange={open => !open && busy !== "saving" && close()}>
      <VStack xstyle={styles.frame}>
        <Layout height="fill"
          header={<LayoutHeader padding={4} hasDivider><DialogHeader title={id ? t("Revise with AI") : page ? t("Draft a page with AI") : t("Draft an article with AI")}
            onOpenChange={open => !open && busy !== "saving" && close()} /></LayoutHeader>}
          content={<LayoutContent padding={0}>
            <VStack xstyle={styles.columns}>
              <VStack padding={5} gap={4} xstyle={styles.pane}>
                <Selector label={t("Product")} value={productItem?.id || "site"} hasSearch isDisabled={Boolean(busy || turns.length)}
                  options={[{ value: "site", label: site.status === "ready" ? site.data.title : t("Platform") },
                    ...productItems.map(item => ({ value: item.id!, label: item.title }))]}
                  onChange={setProduct} />
                {product.description && <Text type="supporting" maxLines={4}>{product.description}</Text>}
                {!id && <Selector label={page ? t("Site") : t("Documentation space")} options={targets} value={destination}
                  isDisabled={Boolean(busy)} onChange={setParent} />}
                {!id && current && <TextInput label={t("URL slug")} value={slug} onChange={setSlug}
                  status={!/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(slug) ? { type: "error", message: t("Use lowercase letters, numbers and hyphens.") } : undefined} />}
                <Divider />
                {turns.length > 0 && <VStack ref={history} xstyle={styles.history}>
                  <ChatMessageList>
                    {turns.flatMap(({ instruction, result }, index) => [
                      <ChatMessage key={"user" + index} sender="user"><ChatMessageBubble>{instruction}</ChatMessageBubble></ChatMessage>,
                      <ChatMessage key={"answer" + index} sender="assistant"><ChatMessageBubble>{result.title}</ChatMessageBubble></ChatMessage>,
                    ])}
                  </ChatMessageList>
                </VStack>}
                {Boolean(problem || unavailable) && <Banner status="error" title={problem || unavailable} />}
                {!current && !busy && <Button variant="ghost" size="sm" label={t("Use an example")} onClick={() => setPrompt(example)} />}
                <ChatComposer value={prompt} onChange={setPrompt} onSubmit={value => void submit(value)}
                  isDisabled={loading || !model || !!busy} placeholder={current ? t("What should change?") : t("Describe the audience and what to create…")} />
                {busy === "writing" && <HStack gap={2} vAlign="center"><Spinner /><Text type="body">{t("Writing draft…")}</Text>
                  <Button size="sm" variant="ghost" label={t("Stop")} onClick={() => pending.current?.abort()} /></HStack>}
                {turns.length > 0 && <Button variant="ghost" size="sm" label={t("Undo last revision")} isDisabled={!!busy}
                  onClick={() => setTurns(turns.slice(0, -1))} />}
              </VStack>
              <VStack padding={5} gap={4} xstyle={[styles.pane, styles.paper]}>
                <Text type="supporting" weight="semibold">{t("Preview")}</Text>
                {current ? (
                  <VStack padding={5} gap={4} xstyle={styles.canvas}>
                    {page ? <Theme theme={platformPublicTheme} mode={mode}>
                      <VStack gap={5}>
                        {current.blocks.map(block => (
                          <PublicSectionBlock key={block.id} preview pageSlug={slug} section={{
                            ...block, media: block.media && productItems.find(item => item.media?.assetId === block.media?.assetId)?.media,
                          }} />
                        ))}
                      </VStack>
                    </Theme> : <>
                      <Heading level={2}>{current.title}</Heading>
                      {current.summary && <Text type="body" color="secondary">{current.summary}</Text>}
                      <Markdown contentWidth="100%">{current.body}</Markdown>
                    </>}
                  </VStack>
                ) : <VStack gap={4} paddingBlock={8} xstyle={styles.sample}>
                  <Heading level={2} type="display-3">{page ? t("Who is this page for?") : t("What should readers learn?")}</Heading>
                  <Text type="large" color="secondary">{example}</Text>
                </VStack>}
              </VStack>
            </VStack>
          </LayoutContent>}
          footer={<LayoutFooter hasDivider padding={4}>
            <HStack gap={3} vAlign="center" wrap="wrap">
              <Text type="supporting">{t("Review before saving. Nothing is published automatically.")}</Text>
              <StackItem size="fill" />
              <Button variant="secondary" label={t("Cancel")} isDisabled={busy === "saving"} onClick={close} />
              <Button variant="primary" label={id ? t("Apply to draft") : t("Create draft")} isDisabled={!canSave} onClick={() => void save()} />
            </HStack>
          </LayoutFooter>}
        />
      </VStack>
    </Dialog>
  );
}

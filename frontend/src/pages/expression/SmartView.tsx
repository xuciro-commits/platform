import { Button } from "@astryxdesign/core/Button";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { ScrollableArea } from "@astryxdesign/core/ScrollableArea";
import { Tab, TabList } from "@astryxdesign/core/TabList";
import { Text } from "@astryxdesign/core/Text";
import { BookmarkIcon, PlusIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type ReactNode, useId, useMemo, useState } from "react";
import { type Api, useRead, useSession } from "../../host";
import { type Plan, canCompose, restorePlan, validatePlan } from "../../host/viewPlan";
import { t } from "../../i18n";
import { useGutter } from "../frame";
import { Composer } from "./Composer";
import { builtinViews, type Field, type Surface } from "./data";
import { Feedback, useFeedback } from "./feedback";
import { Hierarchy } from "./Hierarchy";
import { PlanPanel } from "./PlanPanel";
import type { SavedLayout } from "./useComposer";

type Page = { total: number; loaded: number; hasMore: boolean; loading: boolean; loadMore: () => void };
type Props = Surface & { page?: Page; ledger?: ReactNode };
type Draft = { id: string; seed?: Plan; from: string; source?: string };

const styles = stylex.create({
  tabs: { minWidth: 0 },
  button: { flexShrink: 0, whiteSpace: "nowrap" },
});

export function SmartView(props: Props) {
  const session = useSession();
  const me = useRead<Api.MeView>("/v1/me");
  const views = useRead<Api.SavedView[]>("/v1/views");
  const principal = me.status === "ready" ? me.data.principalId : "";
  const prefix = principal ? "smart:" + encodeURIComponent(principal) + "@" + props.described.type : "";
  const allowed = views.status === "ready" && Boolean(principal);
  const saved = views.status === "ready" && prefix ? views.data.filter(v =>
    (v.id === prefix || v.id.startsWith(prefix + ":")) && v.owner === principal && v.entity === props.described.type &&
    (!v.share || v.share === "self") && !v.archived,
  ) : [];
  const local = props.described.table;
  const fields = local.filter(canCompose).slice(0, 36);
  const scope = JSON.stringify([session?.tenant, props.described.type]);
  return <Workspace {...props} key={scope} local={local} fields={fields} prefix={prefix} saved={saved} allowed={allowed} />;
}

function Workspace(props: Props & { local: Field[]; fields: Field[]; prefix: string; saved: SavedLayout[]; allowed: boolean }) {
  const { page, fields, local, rows, described, ledger, prefix } = props;
  const gutter = useGutter();
  const panelId = useId();
  const { play, controls } = useFeedback();
  const interaction = {
    onSelect: (id: string) => { play("select"); props.onSelect(id); },
    projection: {
      ...props.projection,
      actions: (row: Record<string, unknown>) => props.projection.actions?.(row, () => play("confirm"), () => props.onSelect(String(row.id))),
      editCell: (id: string, field: string) => props.projection.editCell?.(id, field, () => play("confirm")),
    },
  };
  const [active, setActive] = useState("overview");
  const [pending, setDraft] = useState<Draft>();
  const draft = prefix && pending?.id.startsWith(prefix + ":") ? pending : undefined;
  const [accepted, accept] = useState<Record<string, SavedLayout>>({});
  const builtins = useMemo(() => builtinViews(props, local, Boolean(ledger)), [local, described, rows, Boolean(ledger)]);
  const byId = new Map(props.saved.map(v => [v.id, v]));
  for (const v of Object.values(accepted)) {
    if (prefix && (v.id === prefix || v.id.startsWith(prefix + ":")) && (byId.get(v.id)?.revision ?? 0) < v.revision) byId.set(v.id, v);
  }
  const saved = byId.get(active);
  const working = fields.length > 0 && (active === draft?.id || Boolean(saved));
  const builtin = builtins.find(b => b.id === active);
  const chosen = working || builtin ? active : "overview";
  const shown = builtin ?? builtins[0];
  const tabs = [
    ...builtins.map(b => ({ id: b.id, title: b.title })),
    ...Array.from(byId.values(), v => ({ id: v.id, title: v.title })),
    ...(draft ? [{ id: draft.id, title: t("New view draft") }] : []),
  ];

  function start() {
    if (draft) { setActive(draft.id); return; }
    if (!prefix) return;
    const from = saved ? restorePlan(saved.state, fields) : shown.plan;
    const seed = from && validatePlan(from, fields);
    const id = prefix + ":" + crypto.randomUUID();
    setDraft({ id, seed, from: chosen, source: seed ? saved?.title ?? shown.title : undefined });
    setActive(id);
  }

  function savedLayout(v: SavedLayout) {
    play("confirm");
    accept(prev => ({ ...prev, [v.id]: v }));
    setDraft(prev => v.id === prev?.id ? undefined : prev);
  }

  const scope = (working || shown.id !== "ledger") && (
    <>
      <Text type="supporting" color="secondary" hasTabularNumbers>{props.projection.loading ? t("Loading…") : t("Visible records only") + " · " + rows.length}</Text>
      {controls}
      {page?.hasMore && <Button size="sm" variant="secondary" label={t("Load more")} isDisabled={page.loading} onClick={page.loadMore} />}
    </>
  );
  return (
    <ScrollableArea axis="block" role="region" label={t("Smart view")} height="100%">
      <VStack gap={2} paddingInline={gutter} paddingBlockEnd={gutter} minHeight="100%">
        <HStack vAlign="center" gap={2}>
          <StackItem size="fill" xstyle={styles.tabs}>
            <TabList size="sm" role="tablist" aria-label={t("Smart view tabs")} hasDivider value={chosen} onChange={id => { play("select"); setActive(id); }}>
              {tabs.map((tab, i) => (
                <Tab key={tab.id} id={panelId + "-" + i} value={tab.id} label={tab.title} panelId={panelId}
                  endContent={byId.has(tab.id) ? <Icon icon={BookmarkIcon} size="sm" /> : undefined} />
              ))}
            </TabList>
          </StackItem>
          {!!fields.length && (draft && active === draft.id ?
            <Button size="sm" variant="ghost" label={t("Discard draft")} xstyle={styles.button}
              onClick={() => { setDraft(undefined); setActive(draft.from); }} /> :
            <Button size="sm" variant="secondary" icon={draft ? undefined : <Icon icon={PlusIcon} size="sm" />}
              label={draft ? t("Resume draft") : t("New smart view")} xstyle={styles.button} isDisabled={!prefix} onClick={start} />
          )}
        </HStack>
        <VStack id={panelId} role="tabpanel" aria-labelledby={panelId + "-" + tabs.findIndex(tab => tab.id === chosen)} gap={4}>
          {!working && (
            <HStack vAlign="center" gap={2} wrap="wrap">
              <Text type="supporting" color="secondary">{t("Built-in view")}{shown.id === "workbench" && " · " + t("Uses current filters")}</Text>
              <StackItem size="fill" />
              {scope}
            </HStack>
          )}
          <Feedback value={play}>
            {working ? (
              <Composer key={chosen} {...props} {...interaction} id={chosen} fields={fields} cacheKey={chosen} saved={saved} seed={active === draft?.id ? draft.seed : undefined}
                sourceTitle={active === draft?.id ? draft.source : undefined} scope={scope} canLoad={props.allowed} onSaved={savedLayout} />
            ) : shown.parent ? (
              <Hierarchy key={shown.id} {...props} {...interaction} parent={shown.parent} />
            ) : shown.id === "ledger" ? ledger : (
              <PlanPanel key={shown.id} {...props} {...interaction} fields={local} plan={shown.plan ?? []} />
            )}
          </Feedback>
        </VStack>
      </VStack>
    </ScrollableArea>
  );
}

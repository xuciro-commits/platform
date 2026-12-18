import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { DropdownMenu } from "@astryxdesign/core/DropdownMenu";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { ArrowsPointingOutIcon, LinkIcon, PlusIcon, ViewColumnsIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useMemo, useState } from "react";
import { type Api, type Read, reasonOf, reread, send, useRead } from "../host";
import { currentCurrency, t } from "../i18n";
import { usePeek } from "../peekScope";
import { useRecordHref } from "../recordRoutes";
import { navigate } from "../router";
import {
  ChoiceValue,
  isDeadlineFieldName,
  isPercentField,
  isTerminalRecordState,
  MoneyValue,
  PercentValue,
  PersonValue,
  ReferenceValue,
  resolveBuiltinIdentityName,
  resolveDeadlineUrgency,
  StatusValue,
  TemporalValue,
  toneToDot,
  usePersonDirectory,
} from "../semantic";
import { ActionDialog } from "./ActionDialog";
import {
  buildInlineRapidSpec,
  findCreatableAction,
  inheritParentContext,
  type InlineRapidComposerSpec,
  resolveConnectedWorkspaceSets,
  resolveInverseFieldName,
} from "./connectedModel";
import { describe, type Described, type Values } from "./describe";
import { DotMark } from "./DotMark";
import { iconOf } from "./icons";
import { QuickCompleteToggle, resolveQuickCompletion } from "./quickComplete";
import { shown } from "./values";

const PRIORITY_RE = /^(?:priority|urgency|severity)$/i;
const PROGRESS_RE = /(?:^|_)(?:progress|completion|complete_pct|fulfill_pct|checklistprogress)(?:$|_)/i;
const MONEY_PREF_RE = /(?:total|amount|receivable|payable|net|balance|value)/i;
const MEMBER_PREF_RE = /(?:assignee|owner|lead|reviewer|handler|member)/i;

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
  row: {
    borderBlockEndColor: colorVars["--color-border"],
    borderBlockEndStyle: "solid",
    borderBlockEndWidth: borderVars["--border-width"],
    ":last-child": {
      borderBlockEndWidth: 0,
    },
  },
  composerBar: {
    borderBlockStartColor: colorVars["--color-border"],
    borderBlockStartStyle: "solid",
    borderBlockStartWidth: borderVars["--border-width"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  titleWrap: {
    minWidth: 0,
    flex: 1,
  },
  completedTitle: {
    opacity: 0.56,
    textDecoration: "line-through",
  },
  metaStrip: {
    flexShrink: 0,
  },
});

export function ConnectedStreamCard({
  group,
  type,
  described,
  route,
  domain,
  limit,
  alwaysShowAll,
  panelHref,
  people,
  onQuickCreate,
  inlineComposer,
}: {
  group: NonNullable<Api.RecordSectionView["related"]>[number];
  type?: Api.EntityInfo;
  described?: Described;
  route: string;
  domain: unknown[];
  limit: number;
  alwaysShowAll?: boolean;
  panelHref?: string;
  people?: Record<string, string>;
  onQuickCreate?: () => void;
  inlineComposer?: InlineRapidComposerSpec;
}) {
  const peek = usePeek();
  const toast = useToast();
  const directory = usePersonDirectory();
  const [draftTitle, setDraftTitle] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const rows = group.records as (Values & { id: string; revision?: number })[];
  const showViewAll = alwaysShowAll || group.total > limit;
  const fields = type?.fields ?? [];
  const lifecycle = type?.lifecycle;
  const displayField = fields.find((f) => f.name === type?.display);
  const isMemberDisplay = displayField?.type === "member";
  const siblingRefField = fields.find((f) => f.type === "reference" && f.ref && f.name !== group.field && f.name !== type?.display);
  const progressField = fields.find((f) => isPercentField(f) || PROGRESS_RE.test(f.name));
  const moneyFields = fields.filter((f) => f.type === "money");
  const moneyField = moneyFields.find((f) => MONEY_PREF_RE.test(f.name)) ?? moneyFields[0];
  const prioField = fields.find((f) => f.type === "choice" && PRIORITY_RE.test(f.name));
  const roleChoiceField = !lifecycle
    ? fields.find((f) => f.type === "choice" && f.name !== prioField?.name && f.name !== type?.display)
    : undefined;
  const subtitleTextField = isMemberDisplay
    ? fields.find((f) => f.type === "text" && f.name !== type?.display)
    : undefined;
  const dateFields = fields.filter((f) => f.type === "date");
  const dateField = dateFields.find((f) => isDeadlineFieldName(f.name)) ?? dateFields[0];
  const memberFields = !isMemberDisplay ? fields.filter((f) => f.type === "member") : [];
  const memberField = memberFields.find((f) => MEMBER_PREF_RE.test(f.name)) ?? memberFields[0];

  const submitInline = async () => {
    const clean = draftTitle.trim();
    if (!inlineComposer || !clean || submitting) return;
    setSubmitting(true);
    try {
      const payload: Values = {};
      for (const [key, val] of Object.entries(inlineComposer.basePayload)) {
        if (val != null && val !== "") payload[key] = val;
      }
      payload[inlineComposer.displayField] = clean;
      const autoNamed = Boolean(inlineComposer.childEntity.naming) && inlineComposer.action.schema === `${inlineComposer.childEntity.type}.create`;
      const target = autoNamed ? "" : `${inlineComposer.action.idPrefix ?? ""}${crypto.randomUUID()}`;
      await send(inlineComposer.action, target, payload, 0);
      setDraftTitle("");
      reread();
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Card padding={0}>
      <HStack gap={2} vAlign="center" paddingInline={4} paddingBlock={3} xstyle={styles.header}>
        <HStack xstyle={styles.tile}>
          <Icon icon={iconOf(type?.icon, LinkIcon)} size="sm" />
        </HStack>
        <Heading level={3} accessibilityLevel={2}>{t(type?.plural || group.title)}</Heading>
        <Badge variant="neutral" label={String(group.total)} />
        <StackItem size="fill" />
        {panelHref && (
          <IconButton
            variant="ghost"
            size="sm"
            label={t("Open board & views")}
            tooltip={t("Open board & views")}
            icon={<Icon icon={ViewColumnsIcon} size="sm" />}
            onClick={() => void navigate(panelHref)}
          />
        )}
        {showViewAll && (
          <Button
            label={t("View all")}
            variant="ghost"
            size="sm"
            href={`${route}?${new URLSearchParams({ domain: JSON.stringify(domain) })}`}
          />
        )}
        {onQuickCreate && (
          <Button
            label={inlineComposer ? t("Full form") : t("New")}
            variant={inlineComposer ? "ghost" : "secondary"}
            size="sm"
            icon={inlineComposer ? undefined : <Icon icon={PlusIcon} size="sm" />}
            onClick={() => (inlineComposer ? inlineComposer.onOpenFullForm(draftTitle) : onQuickCreate())}
          />
        )}
      </HStack>
      {rows.length === 0 && !inlineComposer ? (
        <HStack paddingInline={4} paddingBlock={3} vAlign="center">
          <Text type="supporting" color="secondary">
            {t("No {items} yet").replace("{items}", t(type?.plural || group.title))}
          </Text>
        </HStack>
      ) : (
        rows.length > 0 && (
          <VStack gap={0}>
            {rows.slice(0, limit).map((row) => {
              const quickSpec = resolveQuickCompletion(described, row);
              const rawState = lifecycle ? String(row[lifecycle.field] ?? "") : "";
              const stateSpec = lifecycle?.states.find((entry) => entry.name === rawState);
              const terminalDone = Boolean(quickSpec?.done || isTerminalRecordState(rawState));
              const rawDisplay = type ? shown(row[type.display]) : "";
              const memberId = isMemberDisplay ? String(row[type!.display] ?? "") : "";
              const resolvedMember = memberId
                ? directory.resolve(memberId, people?.[memberId])?.name ??
                  resolveBuiltinIdentityName(memberId) ??
                  people?.[memberId] ??
                  memberId
                : "";
              const displayLabel = (isMemberDisplay ? resolvedMember : rawDisplay) || row.id;
              const subtitle = subtitleTextField ? shown(row[subtitleTextField.name]) : "";
              const rowHref = `${route}/${encodeURIComponent(row.id)}`;
              const siblingId = siblingRefField ? String(row[siblingRefField.name] ?? "") : "";
              const progressVal = progressField ? row[progressField.name] : undefined;
              const moneyVal = moneyField ? row[moneyField.name] : undefined;
              const currencyCode = String(row.currency || currentCurrency() || "");
              const prioVal = prioField ? row[prioField.name] : undefined;
              const roleVal = roleChoiceField ? row[roleChoiceField.name] : undefined;
              const dateVal = dateField ? row[dateField.name] : undefined;
              const dateUrgency =
                dateField && dateVal && isDeadlineFieldName(dateField.name) && !terminalDone
                  ? resolveDeadlineUrgency(String(dateVal), false)
                  : "none";
              const ownerId = memberField ? String(row[memberField.name] ?? "") : "";

              return (
                <HStack key={row.id} gap={3} vAlign="center" paddingInline={4} paddingBlock={2} xstyle={styles.row}>
                  {quickSpec && <QuickCompleteToggle spec={quickSpec} id={row.id} revision={row.revision} />}
                  {!isMemberDisplay && stateSpec ? (
                    <DotMark dot={toneToDot(stateSpec.tone)} label={t(stateSpec.title)} decorative />
                  ) : null}
                  <VStack gap={0} xstyle={[styles.titleWrap, quickSpec?.done ? styles.completedTitle : undefined]}>
                    <Link href={rowHref}>
                      {isMemberDisplay && memberId ? (
                        <PersonValue id={memberId} name={resolvedMember} size="sm" card={false} />
                      ) : (
                        displayLabel
                      )}
                    </Link>
                    {subtitle && (
                      <Text type="supporting" color="secondary" maxLines={1}>
                        {subtitle}
                      </Text>
                    )}
                  </VStack>
                  <HStack gap={2} vAlign="center" xstyle={styles.metaStrip}>
                    {siblingRefField?.ref && siblingId && (
                      <ReferenceValue type={siblingRefField.ref} id={siblingId} size="sm" />
                    )}
                    {!quickSpec && stateSpec && (
                      <StatusValue label={t(stateSpec.title)} tone={stateSpec.tone} size="xs" appearance="pill" />
                    )}
                    {roleChoiceField && roleVal != null && roleVal !== "" && (
                      <ChoiceValue field={roleChoiceField} value={roleVal} rawKey={String(roleVal)} size="xs" />
                    )}
                    {progressField && progressVal != null && progressVal !== "" && (
                      <PercentValue value={progressVal} size="xs" color="secondary" bar />
                    )}
                    {moneyField && moneyVal != null && moneyVal !== "" && (
                      <MoneyValue value={moneyVal} currency={currencyCode} size="sm" weight="medium" />
                    )}
                    {prioField && prioVal != null && prioVal !== "" && (
                      <ChoiceValue field={prioField} value={prioVal} rawKey={String(prioVal)} size="sm" iconOnly />
                    )}
                    {dateField && dateVal != null && dateVal !== "" && (
                      <TemporalValue
                        value={dateVal}
                        kind="date"
                        size="xs"
                        surface="card"
                        urgency={dateUrgency === "none" ? undefined : dateUrgency}
                      />
                    )}
                    {ownerId && (
                      <PersonValue
                        id={ownerId}
                        name={people?.[ownerId]}
                        size="xs"
                        color="secondary"
                      />
                    )}
                    {peek && (
                      <IconButton
                        variant="ghost"
                        size="sm"
                        label={t("Expand details")}
                        tooltip={t("Expand details")}
                        icon={<Icon icon={ArrowsPointingOutIcon} size="sm" />}
                        onClick={() => peek.expand({ type: group.type, id: row.id, name: displayLabel })}
                      />
                    )}
                  </HStack>
                </HStack>
              );
            })}
          </VStack>
        )
      )}
      {inlineComposer && (
        <HStack gap={2} vAlign="center" paddingInline={4} paddingBlock={2} xstyle={rows.length > 0 ? styles.composerBar : undefined}>
          <Icon icon={PlusIcon} size="sm" color="secondary" />
          <StackItem size="fill">
            <TextInput
              label={t(type?.title || group.title)}
              isLabelHidden
              placeholder={t("Add {item} and press Enter…").replace("{item}", t(type?.title || group.title))}
              value={draftTitle}
              isDisabled={submitting}
              onChange={setDraftTitle}
              onEnter={() => void submitInline()}
            />
          </StackItem>
          {draftTitle.trim() && (
            <Button
              label={t("Create")}
              variant="primary"
              size="sm"
              isLoading={submitting}
              onClick={() => void submitInline()}
            />
          )}
        </HStack>
      )}
    </Card>
  );
}

type PendingCreate = {
  childEntity: Api.EntityInfo;
  action: Api.Action;
  initial: Values;
  fixed: Values;
  fullForm?: boolean;
};

export function ConnectedDownstreamSection({
  read,
  parentEntity,
  id,
  values,
  baseHref,
  archived,
  entities,
  catalog,
  inlineTypes,
  people,
}: {
  read: Read<Api.RecordSectionView>;
  parentEntity?: Api.EntityInfo;
  id: string;
  values?: Values;
  baseHref?: string;
  archived?: boolean;
  entities: Api.EntityInfo[];
  catalog: Api.Action[];
  inlineTypes: ReadonlySet<string>;
  people?: Record<string, string>;
}) {
  const href = useRecordHref();
  const me = useRead<Api.MeView>("/v1/me");
  const meView = me.status === "ready" ? me.data : undefined;
  const [creating, setCreating] = useState<PendingCreate | null>(null);

  const workspaceSets = useMemo(
    () => resolveConnectedWorkspaceSets(parentEntity, entities),
    [parentEntity, entities],
  );

  const describedCache = useMemo(() => {
    const map = new Map<string, Described>();
    for (const entity of entities) {
      map.set(entity.type, describe(entity, catalog));
    }
    return map;
  }, [entities, catalog]);

  if (read.status !== "ready") return null;

  const declaredKeyOrder = new Map<string, number>();
  workspaceSets.forEach((ws, idx) => {
    if (!inlineTypes.has(ws.childEntity.type)) {
      declaredKeyOrder.set(`${ws.childEntity.type}:${ws.linkField}`, idx);
    }
  });
  (parentEntity?.sets ?? []).forEach((set, idx) => {
    if (set.direction === "inverse" && !inlineTypes.has(set.object) && parentEntity) {
      const child = entities.find((entry) => entry.type === set.object);
      const linkField = resolveInverseFieldName(parentEntity.type, set, child);
      const key = linkField ? `${set.object}:${linkField}` : "";
      if (key && !declaredKeyOrder.has(key)) declaredKeyOrder.set(key, workspaceSets.length + idx);
    }
  });

  const existingGroups = [...(read.data.related ?? []), ...(read.data.linked ?? [])].filter(
    (group) => !inlineTypes.has(group.type),
  );
  const existingKeySet = new Set(existingGroups.map((g) => `${g.type}:${g.field}`));
  const synthesizedGroups: NonNullable<Api.RecordSectionView["related"]> = !archived
    ? workspaceSets
        .filter((ws) => !inlineTypes.has(ws.childEntity.type) && !existingKeySet.has(`${ws.childEntity.type}:${ws.linkField}`))
        .filter((ws) => Boolean(findCreatableAction(catalog, ws.childEntity, ws.linkField)) || (parentEntity?.sets ?? []).some((s) => s.object === ws.childEntity.type))
        .map((ws) => ({
          type: ws.childEntity.type,
          field: ws.linkField,
          title: ws.childEntity.plural,
          total: 0,
          records: [],
        }))
    : [];
  const rawGroups = [...existingGroups, ...synthesizedGroups];

  const primaryGroups = rawGroups
    .filter((group) => {
      if (group.total > 0) return true;
      const key = `${group.type}:${group.field}`;
      if (declaredKeyOrder.has(key)) return true;
      return Boolean(group.relation && group.type !== parentEntity?.type);
    })
    .sort((left, right) => {
      const leftIdx = declaredKeyOrder.get(`${left.type}:${left.field}`) ?? 999;
      const rightIdx = declaredKeyOrder.get(`${right.type}:${right.field}`) ?? 999;
      if (leftIdx !== rightIdx) return leftIdx - rightIdx;
      return right.total - left.total;
    });

  const shownKeys = new Set(primaryGroups.map((group) => `${group.type}:${group.field}`));
  const extraLaunchers = !archived
    ? rawGroups
        .filter((group) => {
          const key = `${group.type}:${group.field}`;
          if (shownKeys.has(key) || group.type === parentEntity?.type) return false;
          const child = entities.find((entry) => entry.type === group.type);
          if (!child) return false;
          const statesCount = child.lifecycle?.states?.length ?? 0;
          if (statesCount <= 1 && !child.ledger) return false;
          return Boolean(findCreatableAction(catalog, child, group.field));
        })
        .slice(0, 8)
    : [];

  if (primaryGroups.length === 0 && extraLaunchers.length === 0) return null;

  const openQuickCreate = (childEntity: Api.EntityInfo, action: Api.Action, linkField: string, draftText = "", fullForm = false) => {
    const initial = inheritParentContext(parentEntity, id, values, childEntity, linkField);
    if (draftText.trim()) initial[childEntity.display] = draftText.trim();
    setCreating({
      childEntity,
      action,
      initial,
      fixed: { [linkField]: id },
      fullForm,
    });
  };

  const addMenu = extraLaunchers.length > 0 && (
    <DropdownMenu
      placement="below"
      alignment="end"
      items={extraLaunchers.map((group) => {
        const child = entities.find((entry) => entry.type === group.type)!;
        const action = findCreatableAction(catalog, child, group.field)!;
        return {
          label: t("Create {item}").replace("{item}", t(child.title)),
          onClick: () => openQuickCreate(child, action, group.field),
        };
      })}
      renderTrigger={(props) => (
        <Button
          {...props}
          size="sm"
          variant="secondary"
          icon={<Icon icon={PlusIcon} size="sm" />}
          label={t("Add record")}
        />
      )}
    />
  );

  return (
    <VStack gap={4}>
      {primaryGroups.length > 0 ? (
        <HStack gap={2} vAlign="center">
          <Heading level={3} accessibilityLevel={2}>{t("Downstream documents")}</Heading>
          <StackItem size="fill" />
          {addMenu}
        </HStack>
      ) : (
        <HStack gap={2} vAlign="center">
          <Text type="supporting" color="secondary">{t("Connected workspaces")}</Text>
          <StackItem size="fill" />
          {addMenu}
        </HStack>
      )}
      {primaryGroups.map((group) => {
        const type = entities.find((entity) => entity.type === group.type);
        const rows = group.records as (Values & { id: string })[];
        const linked = (read.data.linked ?? []).includes(group);
        const refField = type?.fields.find((f) => f.name === group.field);
        const domain = linked
          ? [["id", "in", rows.map((row) => row.id)]]
          : refField?.refType
            ? [[refField.refType, "=", rows[0]?.[refField.refType] ?? ""], [group.field, "=", id]]
            : [[group.field, "=", id]];
        const wsSet = workspaceSets.find(
          (entry) => entry.childEntity.type === group.type && entry.linkField === group.field,
        );
        const panelHref = wsSet && baseHref ? `${baseHref}/${wsSet.panelValue}` : undefined;
        const createAction = !archived && !linked ? findCreatableAction(catalog, type, group.field) : undefined;
        const inherited = type && createAction ? inheritParentContext(parentEntity, id, values, type, group.field) : {};
        const fixed = { [group.field]: id };
        const inlineSpec =
          type && createAction
            ? buildInlineRapidSpec(createAction, type, inherited, fixed, meView, (draft) =>
                openQuickCreate(type, createAction, group.field, draft, true),
              )
            : undefined;
        return (
          <ConnectedStreamCard
            key={`${group.type}/${group.field}/${linked}`}
            group={group}
            type={type}
            described={type ? describedCache.get(type.type) : undefined}
            route={href(group.type)}
            domain={domain}
            limit={10}
            panelHref={panelHref}
            people={read.data.people ?? people}
            onQuickCreate={type && createAction ? () => openQuickCreate(type, createAction, group.field) : undefined}
            inlineComposer={inlineSpec}
          />
        );
      })}
      {creating && (
        <ActionDialog
          action={creating.action}
          described={creating.childEntity}
          heading={t(creating.action.title)}
          confirm={t("Create")}
          revision={0}
          initial={creating.initial}
          fixed={creating.fixed}
          quick={!creating.fullForm}
          onClose={() => setCreating(null)}
          onDone={() => {
            setCreating(null);
            reread();
          }}
        />
      )}
    </VStack>
  );
}

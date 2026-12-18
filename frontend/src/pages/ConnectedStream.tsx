import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { DropdownMenu } from "@astryxdesign/core/DropdownMenu";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Heading, Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { ArrowsPointingOutIcon, LinkIcon, PlusIcon, ViewColumnsIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type ReactNode, useMemo, useState } from "react";
import { type Api, type Read, reread } from "../host";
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
import type { RecordPanel } from "./RecordPage";
import { describe, type Described, type Values } from "./describe";
import { DotMark } from "./DotMark";
import { enterable } from "./fieldRules";
import { iconOf } from "./icons";
import { QuickCompleteToggle, resolveQuickCompletion } from "./quickComplete";
import { shown } from "./values";

const PRIORITY_RE = /^(?:priority|urgency|severity)$/i;
const PROGRESS_RE = /(?:^|_)(?:progress|completion|complete_pct|fulfill_pct|checklistprogress)(?:$|_)/i;
const MONEY_PREF_RE = /(?:total|amount|receivable|payable|net|balance|value)/i;
const MEMBER_PREF_RE = /(?:assignee|owner|lead|reviewer|handler|member)/i;
const SKIP_INHERIT_RE = /^(?:id|state|status|stage|priority|urgency|severity|description|notes|body|summary|title|name)$/i;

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

export type ConnectedWorkspaceSet = {
  panelValue: string;
  setName: string;
  linkField: string;
  childEntity: Api.EntityInfo;
  defaultLayout?: "table" | "board" | "calendar" | "gantt";
};

function resolveInverseFieldName(
  parentType: string,
  set: Api.RecordSet,
  childEntity: Api.EntityInfo | undefined,
): string | undefined {
  if (!childEntity) return undefined;
  const match =
    childEntity.fields.find(
      (f) => f.type === "reference" && f.ref === parentType && (f.inverse === set.from || f.inverse === set.name),
    ) ??
    childEntity.fields.find((f) => f.type === "reference" && f.ref === parentType && f.name === set.from) ??
    childEntity.fields.find((f) => f.type === "reference" && f.ref === parentType);
  return match?.name;
}

export function resolveConnectedWorkspaceSets(
  entity: Api.EntityInfo | undefined,
  entities: Api.EntityInfo[],
): ConnectedWorkspaceSet[] {
  if (!entity || entity.type.startsWith("build.") || entity.type.startsWith("platform.")) return [];
  const out: ConnectedWorkspaceSet[] = [];
  const seen = new Set<string>();
  for (const set of entity.sets ?? []) {
    if (set.direction !== "inverse" || !set.from || set.object === entity.type) continue;
    if (set.path && set.path.length > 1) continue;
    const childEntity = entities.find((entry) => entry.type === set.object);
    const linkField = resolveInverseFieldName(entity.type, set, childEntity);
    if (!childEntity || !linkField) continue;
    const statesCount = childEntity.lifecycle?.states?.length ?? 0;
    if (statesCount <= 1 && !childEntity.ledger) continue;
    const panelValue = `set-${set.name}`;
    if (seen.has(panelValue)) continue;
    seen.add(panelValue);
    const viewSpec = childEntity.view as { layout?: string; board?: unknown; lanes?: string } | undefined;
    const defaultLayout =
      viewSpec?.layout === "board" || viewSpec?.layout === "calendar" || viewSpec?.layout === "gantt"
        ? viewSpec.layout
        : viewSpec?.board || (viewSpec?.lanes && statesCount >= 4)
          ? "board"
          : undefined;
    out.push({ panelValue, setName: set.name, linkField, childEntity, defaultLayout });
    if (out.length >= 4) break;
  }
  return out;
}

export function inheritParentContext(
  parentEntity: Api.EntityInfo | undefined,
  parentId: string,
  parentValues: Values | undefined,
  childEntity: Api.EntityInfo | undefined,
  linkField: string,
): Values {
  const initial: Values = { [linkField]: parentId };
  if (!parentEntity || !parentValues || !childEntity) return initial;
  for (const field of childEntity.fields) {
    if (field.name === linkField || field.readOnly || field.name === childEntity.display) continue;
    if (field.name === childEntity.lifecycle?.field || SKIP_INHERIT_RE.test(field.name)) continue;
    const match = parentEntity.fields.find((candidate) => candidate.name === field.name);
    if (!match || match.type !== field.type) continue;
    if (field.ref && match.ref !== field.ref) continue;
    const raw = parentValues[field.name];
    if (raw !== undefined && raw !== null && raw !== "") {
      initial[field.name] = raw;
    }
  }
  return initial;
}

function findCreatableAction(
  catalog: Api.Action[],
  childEntity: Api.EntityInfo | undefined,
  linkField: string,
): Api.Action | undefined {
  if (!childEntity || !linkField || linkField === "link") return undefined;
  const action = catalog.find((entry) => entry.target === childEntity.type && entry.schema === `${childEntity.type}.create`);
  if (!action) return undefined;
  const acceptsLink = action.payload.some((param) => param.name === linkField && enterable(param));
  return acceptsLink ? action : undefined;
}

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
}) {
  const peek = usePeek();
  const directory = usePersonDirectory();
  const rows = group.records as (Values & { id: string; revision?: number })[];
  const showViewAll = alwaysShowAll || group.total > limit;
  const fields = type?.fields ?? [];
  const lifecycle = type?.lifecycle;
  const displayField = fields.find((f) => f.name === type?.display);
  const isMemberDisplay = displayField?.type === "member";
  const siblingRefField = fields.find((f) => f.type === "reference" && f.ref && f.name !== group.field && f.name !== type?.display);
  const progressField = fields.find(
    (f) => isPercentField(f) || PROGRESS_RE.test(f.name),
  );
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
            label={t("New")}
            variant="secondary"
            size="sm"
            icon={<Icon icon={PlusIcon} size="sm" />}
            onClick={onQuickCreate}
          />
        )}
      </HStack>
      {rows.length === 0 ? (
        <HStack paddingInline={4} paddingBlock={3} vAlign="center">
          <Text type="supporting" color="secondary">
            {t("No {items} yet").replace("{items}", t(type?.plural || group.title))}
          </Text>
        </HStack>
      ) : (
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
                {isMemberDisplay && memberId ? (
                  <PersonValue id={memberId} name={resolvedMember} variant="avatar-only" size="sm" card={false} />
                ) : stateSpec ? (
                  <DotMark dot={toneToDot(stateSpec.tone)} label={t(stateSpec.title)} decorative />
                ) : null}
                <VStack gap={0} xstyle={[styles.titleWrap, quickSpec?.done ? styles.completedTitle : undefined]}>
                  <Link href={rowHref}>{displayLabel}</Link>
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
                      variant="avatar-only"
                      size="xs"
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
      )}
    </Card>
  );
}

type PendingCreate = {
  childEntity: Api.EntityInfo;
  action: Api.Action;
  initial: Values;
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
  (parentEntity?.sets ?? []).forEach((set, idx) => {
    if (set.direction === "inverse" && !inlineTypes.has(set.object) && parentEntity) {
      const child = entities.find((entry) => entry.type === set.object);
      const linkField = resolveInverseFieldName(parentEntity.type, set, child);
      if (linkField) declaredKeyOrder.set(`${set.object}:${linkField}`, idx);
    }
  });

  const rawGroups = [...(read.data.related ?? []), ...(read.data.linked ?? [])].filter(
    (group) => !inlineTypes.has(group.type),
  );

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

  const openQuickCreate = (childEntity: Api.EntityInfo, action: Api.Action, linkField: string) => {
    setCreating({
      childEntity,
      action,
      initial: inheritParentContext(parentEntity, id, values, childEntity, linkField),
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
          quick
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

export type EmbeddedSetRenderArgs = {
  type: string;
  about: string;
  scopedDomain: unknown[][];
  scopedDefaults: Values;
  defaultLayout?: "table" | "board" | "calendar" | "gantt";
};

export function buildWorkspaceSetPanels(
  entity: Api.EntityInfo | undefined,
  entities: Api.EntityInfo[],
  existingValues: ReadonlySet<string>,
  renderSet: (args: EmbeddedSetRenderArgs) => ReactNode,
): RecordPanel[] {
  return resolveConnectedWorkspaceSets(entity, entities)
    .filter((ws) => !existingValues.has(ws.panelValue))
    .map((ws): RecordPanel => ({
      value: ws.panelValue,
      label: ws.childEntity.plural,
      render: ({ id: recId, values: recValues }) =>
        renderSet({
          type: ws.childEntity.type,
          about: ws.childEntity.description || ws.childEntity.plural,
          scopedDomain: [[ws.linkField, "=", recId]],
          scopedDefaults: inheritParentContext(entity, recId, recValues, ws.childEntity, ws.linkField),
          defaultLayout: ws.defaultLayout,
        }),
    }));
}

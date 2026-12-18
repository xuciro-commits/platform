import { Divider } from "@astryxdesign/core/Divider";
import { HoverCard } from "@astryxdesign/core/HoverCard";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Heading, Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { borderVars, colorVars, radiusVars, spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import { ArrowsPointingOutIcon, BuildingOffice2Icon, CubeIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type SyntheticEvent, useEffect, useRef, useState } from "react";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import { elementType } from "../pages/enterprise";
import { iconOf } from "../pages/icons";
import { usePeek } from "../peekScope";
import { isCodeField, isPercentField, isUrlField, parseQuantity, unwrapPlain } from "./format";
import { MoneyValue, NumberValue, PercentValue, QuantityValue } from "./MoneyValue";
import { type CategoricalHue, pickSummaryFields, resolveDeadlineUrgency, resolveEntityHue } from "./palette";
import { PersonValue } from "./PersonValue";
import { ChoiceValue, StatusValue, TagListValue } from "./StatusAndTags";
import { BooleanValue, CodeValue, TemporalValue, UrlValue } from "./TemporalAndScalar";
import { iconSizeOf, type SemanticSize, textTypeOf, tokenSizeOf } from "./types";

const styles = stylex.create({
  trigger: {
    minWidth: 0,
    maxWidth: "100%",
  },
  cardBadge: (hue: CategoricalHue) => ({
    width: 24,
    height: 24,
    borderRadius: radiusVars["--radius-inner"],
    backgroundColor: `var(--color-background-${hue})`,
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: `var(--color-border-${hue})`,
    color: `var(--color-icon-${hue})`,
    flexShrink: 0,
  }),
  hoverLabel: {
    textDecorationLine: { default: "none", ":hover": "underline" },
    textDecorationStyle: "solid",
    textDecorationColor: colorVars["--color-border-emphasized"],
    textUnderlineOffset: spacingVars["--spacing-1"],
  },
  card: {
    minWidth: 280,
    maxWidth: 348,
  },
  titleWrap: {
    minWidth: 0,
  },
});

export function EntityIconBadge({ type, icon, hue }: { type?: string; icon?: string; hue?: CategoricalHue }) {
  const resolvedHue = hue ?? resolveEntityHue(type);
  const Glyph = iconOf(icon, type === elementType ? BuildingOffice2Icon : CubeIcon);
  return (
    <HStack hAlign="center" vAlign="center" xstyle={styles.cardBadge(resolvedHue)}>
      <Icon icon={Glyph} size="sm" />
    </HStack>
  );
}

function stopEvent(event: SyntheticEvent) {
  event.stopPropagation();
}

function useExpandableHoverCard() {
  const peek = usePeek();
  const [open, setOpen] = useState(false);
  const [expanding, setExpanding] = useState(false);
  const [restored, setRestored] = useState(false);
  const cardRef = useRef<HTMLElement>(null);

  useEffect(() => {
    if (!restored) return;
    const onPointerDown = (event: PointerEvent) => {
      if (event.target instanceof Node && cardRef.current?.contains(event.target)) return;
      setRestored(false);
    };
    document.addEventListener("pointerdown", onPointerDown, true);
    return () => document.removeEventListener("pointerdown", onPointerDown, true);
  }, [restored]);

  const controlledOpen = expanding ? false : restored ? true : undefined;

  const onOpenChange = (next: boolean) => {
    setOpen(next);
    if (!next) setRestored(false);
  };

  const expand = (type: string, id: string, name?: string) => {
    if (!peek) return;
    setExpanding(true);
    setRestored(false);
    peek.expand({
      type,
      id,
      name,
      onCollapse: () => {
        setExpanding(false);
        setRestored(true);
      },
      onDismiss: () => {
        setExpanding(false);
        setRestored(false);
      },
    });
  };

  return {
    canExpand: Boolean(peek),
    active: open || restored,
    controlledOpen,
    cardRef,
    onOpenChange,
    onMouseLeave: () => {
      if (restored) setRestored(false);
    },
    expand,
  };
}

function SummaryFieldValue({ field, value, refs }: { field: Api.FieldInfo; value: unknown; refs?: Record<string, string> }) {
  const given = unwrapPlain(value);
  if (given == null || given === "") return null;
  if (field.type === "member") return <PersonValue id={String(given)} name={refs?.[String(given)]} size="xs" card={false} />;
  if (field.type === "money") return <MoneyValue value={given} size="xs" weight="medium" />;
  if (isPercentField(field)) return <PercentValue value={given} size="xs" />;
  if (field.type === "integer" || field.type === "decimal" || field.type === "float") {
    return <NumberValue value={given} integer={field.type === "integer"} size="xs" />;
  }
  if (parseQuantity(given)) return <QuantityValue value={given} size="xs" />;
  if (field.type === "choice") return <ChoiceValue field={field} value={given} size="xs" />;
  if (field.type === "tags" && Array.isArray(given)) return <TagListValue items={given.map(String)} size="xs" max={2} />;
  if (field.type === "boolean") return <BooleanValue value={given} size="xs" surface="detail" />;
  if (field.type === "date" || field.type === "datetime") {
    return <TemporalValue value={given} kind={field.type} size="xs" surface="detail" urgency={resolveDeadlineUrgency(field.name, given)} />;
  }
  if (field.type === "reference") {
    const label = refs?.[String(given)] ?? String(given);
    return <Text type="supporting" maxLines={1}>{label}</Text>;
  }
  if (isUrlField(field, given)) return <UrlValue value={given} size="xs" surface="card" interactive={false} />;
  if (isCodeField(field)) return <CodeValue value={given} size="xs" />;
  return <Text type="supporting" maxLines={1}>{Array.isArray(given) ? given.join(", ") : String(given)}</Text>;
}

function ElementReferenceValue({
  id,
  name,
  size = "md",
  showIcon = true,
  color,
  interactive = true,
}: {
  id: string;
  name: string;
  size?: SemanticSize;
  showIcon?: boolean;
  color?: "primary" | "secondary" | "accent";
  interactive?: boolean;
}) {
  const hover = useExpandableHoverCard();
  const resolved = useRead<Api.EnterpriseQueryResult>(interactive && hover.active ? `/v1/enterprise-resolve?ids=${encodeURIComponent(id)}` : null);
  const element = resolved.status === "ready" ? resolved.data.elements.find((item) => item.id === id) : undefined;
  const displayTitle = element?.name || name;
  const hasMetadata = Boolean(element && (element.kind || element.shortName || element.closed));
  const labelNode = (
    <Text type={textTypeOf(size)} color={color} maxLines={1} xstyle={interactive ? styles.hoverLabel : undefined}>
      {name}
    </Text>
  );
  const trigger = showIcon ? (
    <HStack gap={1.5} vAlign="center" xstyle={styles.trigger}>
      <Icon icon={BuildingOffice2Icon} size={iconSizeOf(size)} color="secondary" />
      {labelNode}
    </HStack>
  ) : labelNode;

  if (!interactive) return trigger;

  return (
    <HoverCard
      isOpen={hover.controlledOpen}
      onOpenChange={hover.onOpenChange}
      placement="below"
      alignment="start"
      xstyle={styles.card}
      content={
        <VStack
          ref={hover.cardRef}
          gap={2}
          onClick={stopEvent}
          onPointerDown={stopEvent}
          onMouseUp={stopEvent}
          onMouseLeave={hover.onMouseLeave}
        >
          <HStack gap={2} vAlign="center">
            <StackItem size="fill" xstyle={styles.titleWrap}>
              <HStack gap={2} vAlign="center">
                <EntityIconBadge type={elementType} hue="blue" />
                <Heading level={4} maxLines={1}>{displayTitle}</Heading>
              </HStack>
            </StackItem>
            {hover.canExpand && (
              <IconButton
                variant="ghost"
                size="sm"
                icon={<Icon icon={ArrowsPointingOutIcon} size="sm" />}
                label={t("Expand details")}
                tooltip={t("Expand details")}
                onClick={() => hover.expand(elementType, id, displayTitle)}
              />
            )}
          </HStack>
          <HStack gap={1.5} vAlign="center" wrap="wrap">
            <Text type="supporting" color="secondary">{element?.kind ? t(element.kind) : t("Organization element")}</Text>
            {id !== displayTitle && <CodeValue value={id} size="xs" />}
          </HStack>
          {hasMetadata && element && (
            <>
              <Divider />
              <MetadataList>
                {element.kind && <MetadataListItem label={t("Type")}>{t(element.kind)}</MetadataListItem>}
                {element.shortName && <MetadataListItem label={t("Code")}>{element.shortName}</MetadataListItem>}
                {element.closed && <MetadataListItem label={t("State")}>{t("Closed")}</MetadataListItem>}
              </MetadataList>
            </>
          )}
        </VStack>
      }
    >
      {trigger}
    </HoverCard>
  );
}

export function ReferenceValue({
  type,
  id,
  name,
  href,
  size = "md",
  showIcon = true,
  color,
  interactive = true,
}: {
  type: string;
  id: string;
  name?: string;
  href?: string;
  size?: SemanticSize;
  showIcon?: boolean;
  color?: "primary" | "secondary" | "accent";
  interactive?: boolean;
}) {
  const hover = useExpandableHoverCard();
  const types = useRead<Api.EntityInfo[]>("/v1/entities");
  const target = types.status === "ready" ? types.data.find((item) => item.type === type) : undefined;
  const needsName = Boolean(id && !name);
  const read = useRead<Api.RecordView>((interactive && hover.active) || needsName ? `/v1/records/${encodeURIComponent(type)}/${encodeURIComponent(id)}` : null);

  if (!id) return null;
  if (type === elementType) {
    return <ElementReferenceValue id={id} name={name || id} size={size} showIcon={showIcon} color={color} interactive={interactive} />;
  }

  const values = read.status === "ready" ? read.data.values : undefined;
  const resolvedDisplay =
    name ||
    (target?.display && values?.[target.display] != null ? String(unwrapPlain(values[target.display])) : undefined) ||
    id;
  const EntityIcon = iconOf(target?.icon, CubeIcon);
  const lifecycle = target?.lifecycle;
  const state = lifecycle?.states?.find((candidate) => candidate.name === values?.[lifecycle.field]);
  const previewFields = pickSummaryFields(target, values, {
    restricted: read.status === "ready" && read.data.restricted ? new Set(read.data.restricted) : undefined,
    refs: read.status === "ready" ? read.data.refs : undefined,
    max: 4,
  });

  const labelNode = href ? (
    <Link href={href} type={textTypeOf(size)} color={color} maxLines={1}>
      {resolvedDisplay}
    </Link>
  ) : (
    <Text type={textTypeOf(size)} color={color} maxLines={1} xstyle={interactive ? styles.hoverLabel : undefined}>
      {resolvedDisplay}
    </Text>
  );

  const trigger = showIcon ? (
    <HStack gap={1.5} vAlign="center" xstyle={styles.trigger}>
      <Icon icon={EntityIcon} size={iconSizeOf(size)} color="secondary" />
      {labelNode}
    </HStack>
  ) : labelNode;

  if (!interactive) return trigger;

  return (
    <HoverCard
      isOpen={hover.controlledOpen}
      onOpenChange={hover.onOpenChange}
      placement="below"
      alignment="start"
      xstyle={styles.card}
      content={
        <VStack
          ref={hover.cardRef}
          gap={2}
          onClick={stopEvent}
          onPointerDown={stopEvent}
          onMouseUp={stopEvent}
          onMouseLeave={hover.onMouseLeave}
        >
          <HStack gap={2} vAlign="center">
            <StackItem size="fill" xstyle={styles.titleWrap}>
              <HStack gap={2} vAlign="center">
                <EntityIconBadge type={type} icon={target?.icon} />
                <Heading level={4} maxLines={1}>{resolvedDisplay}</Heading>
              </HStack>
            </StackItem>
            {hover.canExpand && (
              <IconButton
                variant="ghost"
                size="sm"
                icon={<Icon icon={ArrowsPointingOutIcon} size="sm" />}
                label={t("Expand details")}
                tooltip={t("Expand details")}
                onClick={() => hover.expand(type, id, resolvedDisplay)}
              />
            )}
          </HStack>
          <HStack gap={1.5} vAlign="center" wrap="wrap">
            <Text type="supporting" color="secondary">{target ? t(target.title) : type}</Text>
            {id !== resolvedDisplay && <CodeValue value={id} size="xs" />}
            {state && <StatusValue label={t(state.title)} tone={state.tone} size="xs" appearance="pill" />}
          </HStack>
          {previewFields.length > 0 && (
            <>
              <Divider />
              <MetadataList>
                {previewFields.map((field) => (
                  <MetadataListItem key={field.name} label={t(field.title)}>
                    <SummaryFieldValue field={field} value={values?.[field.name]} refs={read.status === "ready" ? read.data.refs?.[field.name] : undefined} />
                  </MetadataListItem>
                ))}
              </MetadataList>
            </>
          )}
        </VStack>
      }
    >
      {trigger}
    </HoverCard>
  );
}

export function ReferenceListValue({
  type,
  ids,
  names,
  max = 2,
  size = "sm",
  interactive = true,
}: {
  type: string;
  ids: string[];
  names?: Record<string, string>;
  max?: number;
  size?: SemanticSize;
  interactive?: boolean;
}) {
  const clean = ids.map((id) => id.trim()).filter(Boolean);
  if (clean.length === 0) return null;
  const limit = clean.length <= max + 1 ? clean.length : max;
  const shown = clean.slice(0, limit);
  const hidden = clean.slice(limit);
  return (
    <HStack gap={2} vAlign="center" wrap={size === "md" ? "wrap" : "nowrap"}>
      {shown.map((id) => (
        <ReferenceValue key={id} type={type} id={id} name={names?.[id]} size={size} interactive={interactive} />
      ))}
      {hidden.length > 0 && (
        interactive ? (
          <HoverCard
            placement="below"
            content={
              <VStack gap={1.5} onClick={stopEvent} onPointerDown={stopEvent} onMouseUp={stopEvent}>
                {hidden.map((id) => (
                  <ReferenceValue key={id} type={type} id={id} name={names?.[id]} size="xs" />
                ))}
              </VStack>
            }
          >
            <Token size={tokenSizeOf(size)} color="gray" label={`+${hidden.length}`} />
          </HoverCard>
        ) : (
          <Token size={tokenSizeOf(size)} color="gray" label={`+${hidden.length}`} />
        )
      )}
    </HStack>
  );
}

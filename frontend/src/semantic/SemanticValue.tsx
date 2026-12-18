import { Icon } from "@astryxdesign/core/Icon";
import { HStack } from "@astryxdesign/core/Layout";
import { Markdown } from "@astryxdesign/core/Markdown";
import { Text } from "@astryxdesign/core/Text";
import type { Api } from "../host";
import { dateText, dayText, t } from "../i18n";
import { iconField, icons } from "../pages/icons";
import type { Dot } from "../pages/Transitions";
import {
  extractUrlDisplay,
  formatMoneyValue,
  formatQuantityValue,
  formatTenantNumber,
  isCodeField,
  isEmailField,
  isExactDecimalText,
  isPercentField,
  isPhoneField,
  isUrlField,
  unwrapPlain,
} from "./format";
import { MoneyValue, NumberValue, PercentValue, QuantityValue } from "./MoneyValue";
import { personName, PersonStack, PersonValue, useMentionInlinePlugins } from "./PersonValue";
import { ReferenceListValue, ReferenceValue } from "./ReferenceValue";
import { resolveDeadlineUrgency } from "./palette";
import { ChoiceValue, StatusValue, TagListValue } from "./StatusAndTags";
import { AttachmentValue, BooleanValue, CodeValue, ContactValue, parseAttachment, TemporalValue, UrlValue } from "./TemporalAndScalar";
import { iconSizeOf, type SemanticSize, type SemanticSurface, textTypeOf } from "./types";

export function shownPlain(value: unknown): string {
  const given = unwrapPlain(value);
  if (given == null) return "";
  if (typeof given === "number") return formatTenantNumber(given, { maximumFractionDigits: 6 });
  if (Array.isArray(given)) return given.map((entry) => shownPlain(entry)).filter(Boolean).join(", ");
  const money = formatMoneyValue(given);
  if (money) return money.text;
  const qty = formatQuantityValue(given);
  if (qty) return qty.text;
  const attachment = parseAttachment(given);
  if (attachment?.item) return `${attachment.item.slice(0, 10)}…`;
  if (typeof given === "object") return JSON.stringify(given);
  return String(given);
}

export function formatSemanticText(field: Api.FieldInfo, value: unknown, name?: string): string {
  const given = unwrapPlain(value);
  if (given == null || given === "") return "";
  if (name) return name;
  if (field.type === "member") {
    const str = String(given);
    return personName(str) ?? t("Unnamed member");
  }
  if (field.type === "choice" && typeof given === "string") {
    const idx = field.choices?.indexOf(given) ?? -1;
    return t(idx >= 0 ? (field.choiceTitles?.[idx] ?? given) : given);
  }
  if (field.type === "boolean" && typeof given === "boolean") {
    return given ? t("Yes") : t("No");
  }
  if (field.type === "date" && typeof given === "string") {
    return dayText(given);
  }
  if (field.type === "datetime" && typeof given === "string") {
    return dateText(given);
  }
  if (field.type === "money") {
    return formatMoneyValue(given)?.text ?? "";
  }
  if (isPercentField(field)) {
    if (isExactDecimalText(given)) return `${formatTenantNumber(given, { maximumFractionDigits: 2 })}%`;
    const num = Number(given);
    return Number.isFinite(num) ? `${formatTenantNumber(num, { maximumFractionDigits: 2 })}%` : "";
  }
  if (field.type === "integer" || field.type === "decimal" || field.type === "float") {
    if (isExactDecimalText(given)) {
      return formatTenantNumber(given, { maximumFractionDigits: field.type === "integer" ? 0 : 6 });
    }
    const num = Number(given);
    return Number.isFinite(num)
      ? formatTenantNumber(num, { maximumFractionDigits: field.type === "integer" ? 0 : 6 })
      : String(given);
  }
  if (field.type === "tags" && Array.isArray(given)) {
    return given.map((entry) => t(String(entry))).join(", ");
  }
  if (isUrlField(field, given) && typeof given === "string") {
    return extractUrlDisplay(given);
  }
  const qty = formatQuantityValue(given);
  if (qty) return qty.text;
  const attachment = parseAttachment(given);
  if (attachment?.item) return `${attachment.item.slice(0, 10)}…`;
  return shownPlain(given);
}

export function SemanticValue({
  field,
  value,
  name,
  refs,
  dot,
  tone,
  size = "md",
  surface = "detail",
  align = "start",
  compactMoney = false,
  interactive = true,
  editable = false,
  dynamicRefType,
  recordType,
  recordId,
  recordRevision,
}: {
  field: Api.FieldInfo;
  value: unknown;
  name?: string;
  refs?: Record<string, string>;
  dot?: Dot;
  tone?: string;
  size?: SemanticSize;
  surface?: SemanticSurface;
  align?: "start" | "end";
  compactMoney?: boolean;
  interactive?: boolean;
  editable?: boolean;
  dynamicRefType?: string;
  recordType?: string;
  recordId?: string;
  recordRevision?: number;
}) {
  const given = unwrapPlain(value);
  if (given == null || given === "") return null;

  if (field.type === "member") {
    if (Array.isArray(given)) {
      return <PersonStack items={given.map((id) => ({ id: String(id), name: refs?.[String(id)] }))} size={size === "md" ? "sm" : "xs"} />;
    }
    const memberId = String(given);
    return <PersonValue id={memberId} name={name ?? refs?.[memberId]} size={size} card={interactive} />;
  }

  if (iconField(field.name, field.type) && icons[String(given)]) {
    return (
      <HStack gap={2} vAlign="center">
        <Icon icon={icons[String(given)]} size={iconSizeOf(size)} />
        <Text type={textTypeOf(size)} maxLines={1}>{String(given)}</Text>
      </HStack>
    );
  }

  if (dot) {
    const label = name ?? formatSemanticText(field, given);
    return <StatusValue label={label} dot={dot} tone={tone} size={size} appearance={surface === "header" ? "pill" : "dot"} />;
  }

  const resolvedRef = (field.type === "reference" ? field.ref : undefined) || dynamicRefType;
  if (resolvedRef) {
    const targetId = String(given);
    return <ReferenceValue type={resolvedRef} id={targetId} name={name ?? refs?.[targetId]} size={size} interactive={interactive} />;
  }

  if (field.type === "references" && field.ref && Array.isArray(given)) {
    return <ReferenceListValue type={field.ref} ids={given.map(String)} names={refs} size={size} max={surface === "cell" || surface === "card" ? 2 : 4} interactive={interactive} />;
  }

  if (field.type === "money") {
    return <MoneyValue value={given} size={size} compact={compactMoney} align={align} weight={surface === "card" ? "medium" : undefined} />;
  }

  if (isPercentField(field)) {
    return <PercentValue value={given} size={size} align={align} />;
  }

  if (field.type === "integer" || field.type === "decimal" || field.type === "float") {
    return <NumberValue value={given} integer={field.type === "integer"} size={size} compact={compactMoney} align={align} />;
  }

  const quantity = formatQuantityValue(given);
  if (quantity) {
    return <QuantityValue value={given} size={size} align={align} />;
  }

  if (field.type === "choice") {
    return <ChoiceValue field={field} value={given} tone={tone} size={size} />;
  }

  if (field.type === "tags" && Array.isArray(given)) {
    return <TagListValue items={given.map(String)} size={size} max={surface === "cell" ? 2 : 6} />;
  }

  if (field.type === "boolean") {
    return <BooleanValue value={given} size={size} surface={surface} />;
  }

  if (field.type === "date" || field.type === "datetime") {
    return <TemporalValue value={given} kind={field.type} size={size} surface={surface} urgency={resolveDeadlineUrgency(field.name, given)} />;
  }

  if (field.type === "attachment" || parseAttachment(given)) {
    return <AttachmentValue value={given} size={size} surface={surface} />;
  }

  if (isEmailField(field)) {
    return (
      <ContactValue
        kind="email"
        value={given}
        size={size}
        surface={surface}
        interactive={interactive && !editable}
      />
    );
  }

  if (isPhoneField(field)) {
    return (
      <ContactValue
        kind="phone"
        value={given}
        size={size}
        surface={surface}
        interactive={interactive && !editable}
        recordType={recordType}
        recordId={recordId}
        recordRevision={recordRevision}
      />
    );
  }

  if (isUrlField(field, given)) {
    return <UrlValue value={given} size={size} surface={surface} interactive={interactive && !editable} />;
  }

  if (isCodeField(field)) {
    return <CodeValue value={given} size={size} copyable={interactive && !editable && surface === "detail" && Boolean(field.readOnly)} />;
  }

  const text = formatSemanticText(field, given, name);
  if (!text) return null;
  if (field.type === "longtext" && surface === "detail") {
    return <SemanticLongText text={text} people={refs} />;
  }
  return <Text type={textTypeOf(size)} maxLines={surface === "detail" ? undefined : 1}>{text}</Text>;
}

function SemanticLongText({ text, people }: { text: string; people?: Record<string, string> }) {
  const inlinePlugins = useMentionInlinePlugins({ people });
  return <Markdown density="compact" headingLevelStart={4} inlinePlugins={inlinePlugins}>{text}</Markdown>;
}

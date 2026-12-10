import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { List, ListItem } from "@astryxdesign/core/List";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Switch } from "@astryxdesign/core/Switch";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { Token } from "@astryxdesign/core/Token";
import { colorVars, radiusVars, spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import {
  ChatBubbleLeftIcon,
  ChatBubbleLeftRightIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  DocumentTextIcon,
  NoSymbolIcon,
  PencilSquareIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type KeyboardEvent, useRef, useState } from "react";
import { type Api, type Read, useRead, reasonOf, send } from "../host";
import { t, useLocale } from "../i18n";
import { ActionDialog } from "./ActionDialog";
import { type Described, statusField } from "./describe";
import { PersonAvatar, PersonLabel, TemporalValue } from "../semantic";
import { CallTranscriptCard, parseCallIntelligence } from "./CallTranscriptCard";
import { type FollowUp, FollowUpBody, useFollowUps } from "./RecordFollowUps";
import { plain, present } from "./values";

type Comment = { id: string; text: string; by: string; created: { at: string } };
type Note = { at: string; title: string; text: string; by: string };
type MentionEntry = { id: string; channel: string; channelName?: string; threadRoot?: string; by: string; at: string; body?: string };
type MentionSectionView = Api.RecordSectionView & { mentions?: MentionEntry[] };
type ChangeLine = { field: string; before?: string; after: string };
type ChangeEvent = { kind: "change"; key: string; at: string; by: string; title: string; changes: ChangeLine[]; ai?: Api.AICaller };
type Event =
  | ChangeEvent
  | { kind: "comment"; key: string; at: string; by: string; text: string }
  | { kind: "mention"; key: string; at: string; by: string; channel: string; channelName: string; threadRoot?: string; text: string }
  | { kind: "activity"; key: string; at: string; by: string; title: string; text: string }
  | { kind: "refusal"; key: string; at: string; by: string; title: string; text: string }
  | { kind: "followup"; key: string; at: string; by: string; item: FollowUp };
type TimelineItem =
  | Event
  | { kind: "group"; key: string; at: string; by: string; items: ChangeEvent[] };
type Section = Read<Api.RecordSectionView>;

const styles = stylex.create({
  rail: { width: 28, flexShrink: 0, alignItems: "center" },
  line: { width: 1, flexGrow: 1, minHeight: spacingVars["--spacing-4"], backgroundColor: colorVars["--color-border"] },
  bubble: { backgroundColor: colorVars["--color-background-muted"], borderRadius: radiusVars["--radius-container"], padding: spacingVars["--spacing-3"] },
  body: { minWidth: 0, paddingBlockEnd: spacingVars["--spacing-4"] },
  stamp: { flexShrink: 0, marginInlineStart: "auto" },
});

type Stay = { value: string; label: string; from: string; until?: string; by: string };

function duration(locale: string, from: string, until?: string) {
  const minutes = Math.max(0, (Date.parse(until ?? new Date().toISOString()) - Date.parse(from)) / 60000);
  const [amount, unit] = minutes < 60 ? [minutes, "minute"] : minutes < 48 * 60 ? [minutes / 60, "hour"] : [minutes / 1440, "day"];
  return new Intl.NumberFormat(locale, { style: "unit", unit, unitDisplay: "short", maximumFractionDigits: 0 }).format(Math.floor(amount));
}

function collapse(events: Event[]): TimelineItem[] {
  const result: TimelineItem[] = [];
  for (const event of events) {
    const prev = result.at(-1);
    if (event.kind === "change" && !event.ai && prev && prev.kind === "change" && !prev.ai && prev.by === event.by) {
      result[result.length - 1] = { kind: "group", key: prev.key, at: prev.at, by: prev.by, items: [prev, event] };
      continue;
    }
    if (event.kind === "change" && !event.ai && prev && prev.kind === "group" && prev.by === event.by) {
      prev.items.push(event);
      continue;
    }
    result.push(event);
  }
  return result;
}

function formatAIUsage(locale: string, ai: Api.AICaller): string {
  const num = new Intl.NumberFormat(locale);
  const parts: string[] = [];
  if (typeof ai.input === "number" && ai.input > 0) parts.push(`${t("Input")} ${num.format(ai.input)}`);
  if (typeof ai.output === "number" && ai.output > 0) parts.push(`${t("Output")} ${num.format(ai.output)}`);
  if (typeof ai.cached === "number" && ai.cached > 0) parts.push(`${t("Cached")} ${num.format(ai.cached)}`);
  if (typeof ai.cost === "number" && ai.cost > 0) parts.push(`${t("Cost")} $${ai.cost.toFixed(4)}`);
  return parts.join(" · ");
}

function findMentionToken(value: string, cursor: number): { start: number; end: number; query: string } | null {
  const head = value.slice(0, cursor);
  const match = /(?:^|\s)@([^\s@]*)$/.exec(head);
  if (!match) return null;
  const start = head.lastIndexOf("@");
  return start >= 0 ? { start, end: cursor, query: match[1] } : null;
}

export function RecordActivity({ described, id, comments, catalog, entities }: { described: Described; id: string; comments: Section; catalog: Api.Action[]; entities: Api.EntityInfo[] }) {
  const follow = useFollowUps(described, id, entities, catalog);
  const [only, setOnly] = useState("all");
  const target = `${described.type}/${id}`;
  const root = `/v1/records/${described.type}/${encodeURIComponent(id)}/sections`;
  const activity = useRead<Api.RecordSectionView>(`${root}/activity`);
  const history = useRead<Api.RecordSectionView>(`${root}/history`);
  const mentions = useRead<MentionSectionView>(`${root}/mentions`);
  const refusals = useRead<Api.BusinessRefusalPage>(`/v1/business-refusals?type=${encodeURIComponent(described.type)}&id=${encodeURIComponent(id)}`);
  const comment = catalog.find((action) => action.schema === "platform.comment.add");
  const directory = useRead<Api.MemberOption[]>(comment ? "/v1/member-directory" : null);
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const [text, setText] = useState("");
  const [caret, setCaret] = useState(0);
  const [dismissedAt, setDismissedAt] = useState<number | null>(null);
  const [activeMention, setActiveMention] = useState(0);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set());
  const toggleGroup = (key: string) => setExpanded((previous) => {
    const next = new Set(previous);
    if (!next.delete(key)) next.add(key);
    return next;
  });
  const mention = findMentionToken(text, caret);
  const mentionQuery = mention?.query.trim().toLocaleLowerCase() ?? "";
  const mentionItems = mention && mention.start !== dismissedAt && directory.status === "ready"
    ? directory.data
      .filter((entry) => !mentionQuery || entry.name.toLocaleLowerCase().includes(mentionQuery) || entry.id.toLocaleLowerCase().includes(mentionQuery))
      .slice(0, 6)
    : [];
  const selectedMention = mentionItems.length > 0 ? Math.min(activeMention, mentionItems.length - 1) : 0;
  const insertMention = (member: Api.MemberOption) => {
    if (!mention) return;
    const inserted = `@${member.id} `;
    const after = text.slice(mention.end);
    const nextText = `${text.slice(0, mention.start)}${inserted}${after.startsWith(" ") ? after.slice(1) : after}`;
    const nextCaret = mention.start + inserted.length;
    const node = inputRef.current;
    if (node) {
      node.value = nextText;
      node.focus();
      node.setSelectionRange(nextCaret, nextCaret);
    }
    setText(nextText);
    setCaret(nextCaret);
    setActiveMention(0);
    setDismissedAt(null);
  };
  const post = async () => {
    if (!comment || !text.trim() || busy) return;
    setBusy(true);
    setFailure("");
    try {
      await send(comment, crypto.randomUUID(), { target, text }, 0);
      setText("");
      setCaret(0);
      setDismissedAt(null);
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };
  const submitKey = (event: KeyboardEvent<HTMLElement>) => {
    if (mentionItems.length > 0 && !(event.metaKey || event.ctrlKey)) {
      if (event.key === "ArrowDown") {
        event.preventDefault();
        setActiveMention((selectedMention + 1) % mentionItems.length);
        return;
      }
      if (event.key === "ArrowUp") {
        event.preventDefault();
        setActiveMention((selectedMention - 1 + mentionItems.length) % mentionItems.length);
        return;
      }
      if (event.key === "Enter" || event.key === "Tab") {
        event.preventDefault();
        insertMention(mentionItems[selectedMention]);
        return;
      }
      if (event.key === "Escape") {
        event.preventDefault();
        if (mention) setDismissedAt(mention.start);
        return;
      }
    }
    if ((event.metaKey || event.ctrlKey) && event.key === "Enter") {
      event.preventDefault();
      void post();
    }
  };
  const refs = history.status === "ready" ? history.data.refs : undefined;
  const people = Object.assign({}, follow.people, ...[activity, history, comments, mentions].map((section) => section.status === "ready" ? section.data.people : undefined));
  const say = (field: Api.FieldInfo, value: unknown) => {
    const given = plain(value);
    const name = typeof given === "string" ? refs?.[field.name]?.[given] : undefined;
    if (name) return name;
    return field.name === described.lifecycle?.field ? t(described.state({ [field.name]: given })?.title ?? present(field, given)) : present(field, given);
  };
  const person = (member: string) => people[member] ?? t("Unnamed member");
  const locale = useLocale();
  const status = statusField(described);
  const stays: Stay[] = [];
  if (history.status === "ready" && status) {
    const ordered = [...(history.data.history ?? [])].sort((a, b) => Date.parse(a.at) - Date.parse(b.at));
    for (const change of ordered) {
      const entry = change.fields.find((candidate) => candidate.field === status.name);
      if (!entry || entry.after == null) continue;
      const previous = stays.at(-1);
      if (previous) previous.until = change.at;
      stays.push({ value: String(plain(entry.after)), label: say(status, entry.after), from: change.at, by: change.by });
    }
  }
  const events: Event[] = [];
  if (history.status === "ready") {
    const aiByChange = history.data.ai ?? {};
    for (const change of history.data.history ?? []) {
      events.push({
        kind: "change", key: change.change, at: change.at, by: change.by, title: t(described.action(change.schema)?.title ?? "Changed"),
        ai: aiByChange[change.change],
        changes: change.fields.flatMap((entry) => {
          const field = described.field(entry.field);
          if (!field) return [];
          const after = say(field, entry.after);
          return [{ field: t(field.title), before: entry.before === undefined ? undefined : say(field, entry.before), after }];
        }),
      });
    }
  }
  if (activity.status === "ready") {
    for (const [index, note] of ((activity.data.activity ?? []) as Note[]).entries()) {
      events.push({ kind: "activity", key: `activity-${index}`, at: note.at, by: note.by, title: t(note.title), text: note.text });
    }
  }
  if (refusals.status === "ready") {
    for (const refusal of refusals.data.records) {
      events.push({ kind: "refusal", key: `refusal-${refusal.key}`, at: refusal.at, by: refusal.member, title: t(described.action(refusal.action)?.title ?? "Changed"), text: t(refusal.message) });
    }
  }
  if (comments.status === "ready") {
    const rawComments = [...((comments.data.comments ?? []) as Comment[])].sort(
      (a, b) => Date.parse(b.created.at) - Date.parse(a.created.at),
    );
    const seenIntelKeys = new Set<string>();
    for (const message of rawComments) {
      const parsed = parseCallIntelligence(message.text);
      if (parsed) {
        const intelKey = `${parsed.kind}:${parsed.summary.slice(0, 64)}:${parsed.transcript.length}`;
        if (seenIntelKeys.has(intelKey)) continue;
        seenIntelKeys.add(intelKey);
      }
      events.push({ kind: "comment", key: message.id, at: message.created.at, by: message.by, text: message.text });
    }
  }
  if (mentions.status === "ready") {
    for (const entry of mentions.data.mentions ?? []) {
      events.push({
        kind: "mention",
        key: `mention-${entry.id}`,
        at: entry.at,
        by: entry.by,
        channel: entry.channel,
        channelName: entry.channelName || entry.channel,
        threadRoot: entry.threadRoot,
        text: entry.body ?? "",
      });
    }
  }
  const hasMentions = mentions.status === "ready" && (mentions.data.mentions?.length ?? 0) > 0;
  const pinned = follow.items.filter((item) => item.pinned && (only === "all" || only === item.type));
  for (const item of follow.items) if (!item.pinned) events.push({ kind: "followup", key: item.key, at: item.at, by: item.by, item });
  events.sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
  const sort = (event: Event) => event.kind === "followup" ? event.item.type : event.kind === "comment" || event.kind === "mention" ? "comments" : "changes";
  const items = collapse(only === "all" ? events : events.filter((event) => sort(event) === only));
  const filters = [
    { value: "all", label: t("All") },
    ...follow.kinds,
    { value: "changes", label: t("Changes") },
    ...(comments.status === "ready" || hasMentions ? [{ value: "comments", label: t("Comments") }] : []),
  ];
  const sources = [activity, history, comments];
  const unavailable = sources.find((entry) => entry.status === "error" || entry.status === "refused");
  const loading = sources.some((entry) => entry.status === "loading") || follow.loading;
  const renderChanges = (lines: ChangeLine[]) => (
    <VStack gap={1} role="list">
      {lines.map((line, index) => (
        <HStack key={index} gap={1} vAlign="center" wrap="wrap" role="listitem"
          aria-label={`${line.field}: ${line.before === undefined ? line.after : `${line.before} → ${line.after}`}`}>
          <Text type="supporting" color="secondary">{line.field}</Text>
          {line.before !== undefined && (
            <>
              <Text type="supporting" weight="medium" maxLines={1}>{line.before}</Text>
              <Text type="supporting" color="secondary">{"→"}</Text>
            </>
          )}
          <Text type="supporting" weight="medium" maxLines={1}>{line.after}</Text>
        </HStack>
      ))}
    </VStack>
  );
  return (
    <VStack gap={5}>
      {comment && comments.status === "ready" && (
        <VStack gap={2} onKeyDown={submitKey}>
          <TextArea
            ref={inputRef}
            label={t("Write a comment")}
            value={text}
            onChange={(nextValue, event) => {
              setText(nextValue);
              setCaret(event.target.selectionStart ?? nextValue.length);
              setActiveMention(0);
              setDismissedAt(null);
            }}
            isDisabled={busy}
            status={failure ? { type: "error", message: failure } : undefined}
          />
          {mentionItems.length > 0 && (
            <Card padding={2}>
              <List density="compact" edge="bleed" header={<Text type="supporting" color="secondary">{t("Mention a member")}</Text>}>
                {mentionItems.map((entry, index) => (
                  <ListItem
                    key={entry.id}
                    label={entry.name}
                    description={`@${entry.id}`}
                    startContent={<PersonAvatar id={entry.id} name={entry.name} size="xs" />}
                    isSelected={index === selectedMention}
                    onClick={() => insertMention(entry)}
                  />
                ))}
              </List>
            </Card>
          )}
          <HStack hAlign="end"><Button label={t("Post comment")} variant="primary" isDisabled={!text.trim() || busy} onClick={post} /></HStack>
        </VStack>
      )}
      {follow.adders.length > 0 && <HStack gap={2} wrap="wrap">{follow.adders}</HStack>}
      {follow.kinds.length > 0 && (
        <SegmentedControl size="sm" label={t("Show")} value={only} onChange={setOnly}>
          {filters.map((filter) => <SegmentedControlItem key={filter.value} value={filter.value} label={filter.label} />)}
        </SegmentedControl>
      )}
      {pinned.length > 0 && (
        <VStack gap={2} role="list" aria-label={t("Pinned")}>
          <Text type="label" color="secondary">{t("Pinned")}</Text>
          {pinned.map((item) => (
            <Card key={item.key} padding={3}>
              <VStack gap={2} role="listitem">
                <Text type="supporting" color="secondary">{item.kind}</Text>
                <FollowUpBody item={item} />
              </VStack>
            </Card>
          ))}
        </VStack>
      )}
      {follow.failure && <Banner status="error" title={t("Not done")} description={follow.failure} />}
      {follow.element}
      {stays.length > 0 && (
        <VStack gap={2}>
          <Text type="label" color="secondary">{t("Time in each state")}</Text>
          <HStack gap={4} wrap="wrap" role="list" aria-label={t("Time in each state")}>
            {stays.map((stay) => (
              <VStack key={stay.from} gap={0} role="listitem" aria-label={`${stay.label}: ${duration(locale, stay.from, stay.until)}`}>
                <Text type="body" weight="medium">{stay.label}</Text>
                <HStack gap={1} vAlign="center">
                  <Text type="supporting" color="secondary">{`${duration(locale, stay.from, stay.until)} ·`}</Text>
                  <PersonLabel id={stay.by} name={person(stay.by)} size="xsm" color="secondary" />
                </HStack>
              </VStack>
            ))}
          </HStack>
        </VStack>
      )}
      {unavailable && <Banner status="warning" title={t("Some activity is unavailable")} description={unavailable.reason} />}
      {loading && <Text type="supporting">{t("Loading…")}</Text>}
      {!loading && !unavailable && !items.length && <Text type="supporting">{t("No activity yet")}</Text>}
      <VStack gap={0}>
        {items.map((item, position) => {
          const last = position === items.length - 1;
          const actor = person(item.by);
          const glyph = item.kind === "comment" ? ChatBubbleLeftIcon : item.kind === "mention" ? ChatBubbleLeftRightIcon : item.kind === "activity" ? DocumentTextIcon : item.kind === "refusal" ? NoSymbolIcon : item.kind === "followup" ? item.item.icon : PencilSquareIcon;
          const open = (item.kind === "group" || (item.kind === "change" && Boolean(item.ai))) && expanded.has(item.key);
          const ai = item.kind === "change" ? item.ai : undefined;
          const aiUsage = ai ? formatAIUsage(locale, ai) : "";
          const aiKind = ai ? (ai.kind === "delegation" ? t("Delegation") : ai.kind === "mcp" ? t("MCP client") : ai.kind === "token" ? t("Personal token") : ai.kind === "assistant" ? t("Assistant") : ai.kind) : "";
          const aiCallerText = ai ? [actor, aiKind, ai.name ? `${ai.name}${ai.version ? ` v${ai.version}` : ""}` : ""].filter(Boolean).join(" · ") : "";
          return (
            <HStack key={item.key} id={item.key} gap={3} vAlign="stretch">
              <VStack gap={1} xstyle={styles.rail}>
                {item.kind === "comment" ? <PersonAvatar id={item.by} name={actor} size="sm" /> : <Icon icon={glyph} size="sm" color="secondary" />}
                {!last && <VStack xstyle={styles.line} />}
              </VStack>
              <StackItem size="fill" xstyle={styles.body}>
                <VStack gap={2}>
                  <HStack gap={2} vAlign="center" wrap="wrap">
                    <HStack gap={1} vAlign="center" wrap="wrap">
                      {item.kind === "comment" ? <Text type="body" weight="medium">{actor}</Text> : <PersonLabel id={item.by} name={actor} size="xsm" weight="medium" />}
                      <Text type="body" color="secondary">{item.kind === "comment" ? t("Commented") : item.kind === "mention" ? t("Mentioned in conversation") : item.kind === "group" ? item.items[0].title : item.kind === "followup" ? item.item.kind : item.title}</Text>
                      {item.kind === "mention" && (
                        <Link
                          href={"/messages/channels?" + new URLSearchParams({
                            channel: item.channel,
                            ...(item.threadRoot ? { thread: item.threadRoot } : { focus: item.key.slice("mention-".length) }),
                          }).toString()}
                          type="supporting"
                        >
                          {`#${item.channelName}`}
                        </Link>
                      )}
                      {ai && <Token size="sm" color="blue" label={t("AI")} />}
                      {item.kind === "refusal" && <Token size="sm" color="red" label={t("Refused")} />}
                    </HStack>
                    <HStack xstyle={styles.stamp}>
                      <TemporalValue value={item.at} kind="datetime" mode="relative" size="xs" surface="inline" />
                    </HStack>
                  </HStack>
                  {item.kind === "change" && item.changes.length > 0 && renderChanges(item.changes)}
                  {ai && (
                    <HStack>
                      <Button variant="ghost" size="sm" label={t("Provenance")}
                        icon={<Icon icon={open ? ChevronDownIcon : ChevronRightIcon} size="sm" />} onClick={() => toggleGroup(item.key)} />
                    </HStack>
                  )}
                  {ai && open && (
                    <Card padding={3}>
                      <MetadataList>
                        <MetadataListItem label={t("Caller")}>
                          <Text type="supporting">{aiCallerText}</Text>
                        </MetadataListItem>
                        {ai.approvedBy && (
                          <MetadataListItem label={t("Approved by")}>
                            <Text type="supporting">{person(ai.approvedBy)}</Text>
                          </MetadataListItem>
                        )}
                        {ai.tool && (
                          <MetadataListItem label={t("Tool")}>
                            <Text type="supporting">{ai.tool}</Text>
                          </MetadataListItem>
                        )}
                        {ai.model && (
                          <MetadataListItem label={t("Model")}>
                            <Text type="supporting">{ai.model}</Text>
                          </MetadataListItem>
                        )}
                        {ai.event && (
                          <MetadataListItem label={t("Trigger event")}>
                            <Text type="supporting">{ai.event}</Text>
                          </MetadataListItem>
                        )}
                        {ai.run && (
                          <MetadataListItem label={t("Turn")}>
                            <Text type="supporting">{ai.run}</Text>
                          </MetadataListItem>
                        )}
                        {aiUsage && (
                          <MetadataListItem label={t("Usage")}>
                            <Text type="supporting">{aiUsage}</Text>
                          </MetadataListItem>
                        )}
                      </MetadataList>
                    </Card>
                  )}
                  {item.kind === "group" && item.items[0].changes.length > 0 && renderChanges(item.items[0].changes)}
                  {item.kind === "group" && (
                    <HStack>
                      <Button variant="ghost" size="sm" label={`${item.items.length - 1} ${t(item.items.length === 2 ? "earlier change" : "earlier changes")}`}
                        icon={<Icon icon={open ? ChevronDownIcon : ChevronRightIcon} size="sm" />} onClick={() => toggleGroup(item.key)} />
                    </HStack>
                  )}
                  {item.kind === "group" && open && (
                    <VStack gap={3}>
                      {item.items.slice(1).map((entry) => (
                        <VStack key={entry.key} id={entry.key} gap={1}>
                          <HStack gap={2} vAlign="center">
                            <Text type="supporting" color="secondary">{entry.title}</Text>
                            <TemporalValue value={entry.at} kind="datetime" mode="relative" size="xs" surface="inline" />
                          </HStack>
                          {entry.changes.length > 0 && renderChanges(entry.changes)}
                        </VStack>
                      ))}
                    </VStack>
                  )}
                  {item.kind === "followup" && <FollowUpBody item={item.item} />}
                  {(item.kind === "comment" || item.kind === "mention") && item.text && (() => {
                    const parsedCall = item.kind === "comment" ? parseCallIntelligence(item.text) : null;
                    if (parsedCall) {
                      return <CallTranscriptCard parsed={parsedCall} agentId={item.by} agentName={actor} />;
                    }
                    return (
                      <VStack xstyle={styles.bubble}>
                        <Text type="body">{item.text}</Text>
                      </VStack>
                    );
                  })()}
                  {(item.kind === "activity" || item.kind === "refusal") && item.text && (
                    <Card padding={3}>
                      <Text type="body">{item.text}</Text>
                    </Card>
                  )}
                </VStack>
              </StackItem>
            </HStack>
          );
        })}
      </VStack>
    </VStack>
  );
}

export function Collaboration({ target, comments, catalog, entities }: { target: string; comments: Section; catalog: Api.Action[]; entities: Api.EntityInfo[] }) {
  const following = comments.status === "ready" && Boolean(comments.data.following);
  const follow = catalog.find((action) => action.schema === "platform.follow.add");
  const unfollow = catalog.find((action) => action.schema === "platform.follow.remove");
  const assign = catalog.find((action) => action.schema === "work.task.create");
  const task = entities.find((type) => type.type === assign?.target);
  const me = useRead<Api.MeView>(follow && unfollow ? "/v1/me" : null);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const [assigning, setAssigning] = useState(false);
  const toggle = async (on: boolean) => {
    const action = on ? follow : unfollow;
    if (!action || me.status !== "ready" || busy) return;
    setBusy(true);
    setFailure("");
    try {
      const id = `${me.data.principalId}@${target.replaceAll("/", "~")}`;
      await send(action, id, on ? { target } : {});
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };
  return (
    <VStack gap={2}>
      {failure && <Banner status="error" title={t("Not done")} description={failure} />}
      {comments.status === "ready" && follow && unfollow && me.status === "ready" &&
        <Switch label={t("Follow")} value={following} onChange={toggle} isDisabled={busy} />}
      {assign && task && <Button label={t("Assign work")} variant="secondary" onClick={() => setAssigning(true)} />}
      {assigning && assign && task && (
        <ActionDialog action={assign} described={task} heading={t("Assign work")} confirm={t("Create")} revision={0}
          fixed={{ ref: target }} onClose={() => setAssigning(false)} onDone={() => setAssigning(false)} />
      )}
    </VStack>
  );
}

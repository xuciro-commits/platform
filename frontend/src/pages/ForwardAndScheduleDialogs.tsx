import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { DateInput } from "@astryxdesign/core/DateInput";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutFooter, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Token } from "@astryxdesign/core/Token";
import { type ComponentProps, useMemo, useState } from "react";
import { type Api, reasonOf } from "../host";
import { t } from "../i18n";
import { formatMentionsText, TemporalValue } from "../semantic";
import { AttachmentGallery } from "./AttachmentGallery";
import {
  type AsyncDone,
  type ChannelNavItem,
  directChannelIdFor,
  type DirectNavItem,
  type MessageAttachment,
  type MessageItemView,
  type ObjectCardItem,
  type ScheduledMessageView,
  toPlatformAttachment,
  useCommunicableDirectory,
} from "./messagesModel";
import { formatRecordChipLabel } from "./useRecordSuggestions";

function toLocalDateInput(d: Date): string {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

function toLocalTimeInput(d: Date): string {
  const h = String(d.getHours()).padStart(2, "0");
  const m = String(d.getMinutes()).padStart(2, "0");
  return `${h}:${m}`;
}

export function ScheduleMessageDialog({
  initialBody,
  initialRefs = [],
  initialAttachments = [],
  entities,
  actions,
  cards,
  onClose,
  onSubmit,
}: {
  initialBody: string;
  initialRefs?: string[];
  initialAttachments?: MessageAttachment[];
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  cards?: Record<string, ObjectCardItem>;
  onClose: () => void;
  onSubmit: (payload: { body: string; refs: string[]; attachments: MessageAttachment[]; sendAt: string }) => AsyncDone;
}) {
  const [body, setBody] = useState(initialBody);
  const [refs, setRefs] = useState<string[]>(initialRefs);
  const [attachments, setAttachments] = useState<MessageAttachment[]>(initialAttachments);
  const [dateValue, setDateValue] = useState(() => toLocalDateInput(new Date(Date.now() + 86400_000)));
  const [timeValue, setTimeValue] = useState("09:00");
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const applyPreset = (kind: "hour" | "tomorrow" | "monday") => {
    const now = new Date();
    if (kind === "hour") {
      const target = new Date(now.getTime() + 3600_000);
      setDateValue(toLocalDateInput(target));
      setTimeValue(toLocalTimeInput(target));
      return;
    }
    if (kind === "tomorrow") {
      const target = new Date(now);
      target.setDate(target.getDate() + 1);
      target.setHours(9, 0, 0, 0);
      setDateValue(toLocalDateInput(target));
      setTimeValue("09:00");
      return;
    }
    const target = new Date(now);
    const dayOfWeek = target.getDay();
    const daysUntilMonday = ((8 - dayOfWeek) % 7) || 7;
    target.setDate(target.getDate() + daysUntilMonday);
    target.setHours(9, 0, 0, 0);
    setDateValue(toLocalDateInput(target));
    setTimeValue("09:00");
  };

  const hasContent = Boolean(body.trim()) || refs.length > 0 || attachments.length > 0;

  const submit = async () => {
    const trimmed = body.trim();
    if (!hasContent || !dateValue || busy) return;
    const parsed = Date.parse(`${dateValue}T${timeValue || "09:00"}:00`);
    if (!Number.isFinite(parsed) || parsed <= Date.now()) {
      setFailure(t("Choose a future date and time."));
      return;
    }
    setBusy(true);
    setFailure("");
    try {
      await onSubmit({
        body: trimmed,
        refs,
        attachments: attachments.map(({ localUrl: _omit, ...rest }) => rest),
        sendAt: new Date(parsed).toISOString(),
      });
      onClose();
    } catch (problem) {
      setFailure(reasonOf(problem));
      setBusy(false);
    }
  };

  const galleryItems = useMemo(
    () => attachments.map((att, idx) => toPlatformAttachment(att, idx)),
    [attachments],
  );

  return (
    <Dialog isOpen onOpenChange={onClose} width={500} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("Schedule message")} onOpenChange={onClose} />}
        content={
          <LayoutContent>
            <FormLayout defaultOptionality="optional">
              {failure && <Banner status="error" title={t("Not done")} description={failure} />}
              <HStack gap={1.5} wrap="wrap">
                <Button size="sm" variant="secondary" label={t("In 1 hour")} onClick={() => applyPreset("hour")} />
                <Button size="sm" variant="secondary" label={t("Tomorrow 09:00")} onClick={() => applyPreset("tomorrow")} />
                <Button size="sm" variant="secondary" label={t("Next Monday 09:00")} onClick={() => applyPreset("monday")} />
              </HStack>
              <TextArea label={t("Message")} rows={3} value={body} onChange={setBody} />
              {(refs.length > 0 || galleryItems.length > 0) && (
                <VStack gap={1.5}>
                  {refs.length > 0 && (
                    <HStack gap={1} wrap="wrap">
                      {refs.map((ref) => (
                        <Token
                          key={ref}
                          size="sm"
                          color="blue"
                          label={formatRecordChipLabel(ref, cards?.[ref], entities, actions)}
                          onRemove={() => setRefs((prev) => prev.filter((item) => item !== ref))}
                        />
                      ))}
                    </HStack>
                  )}
                  {galleryItems.length > 0 && (
                    <AttachmentGallery
                      items={galleryItems}
                      scale="sm"
                      onRemove={(idx) => setAttachments((prev) => prev.filter((_, i) => i !== idx))}
                    />
                  )}
                </VStack>
              )}
              <DateInput
                label={t("Delivery date")}
                aria-label={t("Delivery date")}
                isRequired
                format="date"
                value={dateValue ? (dateValue as ComponentProps<typeof DateInput>["value"]) : undefined}
                onChange={(next) => setDateValue(next ?? "")}
              />
              <TextInput
                label={t("Delivery time (HH:MM)")}
                isRequired
                value={timeValue}
                onChange={setTimeValue}
              />
            </FormLayout>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} hAlign="end">
              <Button label={t("Cancel")} variant="secondary" onClick={onClose} />
              <Button
                label={t("Schedule message")}
                variant="primary"
                isDisabled={!hasContent || !dateValue || busy}
                isLoading={busy}
                onClick={() => void submit()}
              />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}

export function ScheduledMessagesDialog({
  items,
  people,
  entities,
  actions,
  cards,
  onClose,
  onCancelItem,
  onRestoreToDraft,
}: {
  items: ScheduledMessageView[];
  people?: Record<string, string>;
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  cards?: Record<string, ObjectCardItem>;
  onClose: () => void;
  onCancelItem: (scheduledId: string) => AsyncDone;
  onRestoreToDraft: (item: ScheduledMessageView) => AsyncDone;
}) {
  const [busyId, setBusyId] = useState("");
  const [failure, setFailure] = useState("");

  const handleCancel = async (id: string) => {
    if (busyId) return;
    setBusyId(id);
    setFailure("");
    try {
      await onCancelItem(id);
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusyId("");
    }
  };

  const handleRestore = async (item: ScheduledMessageView) => {
    if (busyId) return;
    setBusyId(item.id);
    setFailure("");
    try {
      await onRestoreToDraft(item);
      onClose();
    } catch (problem) {
      setFailure(reasonOf(problem));
      setBusyId("");
    }
  };

  return (
    <Dialog isOpen onOpenChange={onClose} width={540}>
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("Scheduled messages")} onOpenChange={onClose} />}
        content={
          <LayoutContent isScrollable>
            <VStack gap={3}>
              {failure && <Banner status="error" title={t("Not done")} description={failure} />}
              {items.length === 0 ? (
                <EmptyState
                  headingLevel={3}
                  title={t("No scheduled messages")}
                  description={t("Messages scheduled for future delivery in this conversation appear here.")}
                />
              ) : (
                items.map((item) => {
                  const gallery = (item.attachments ?? []).map((att, idx) => toPlatformAttachment(att, idx));
                  return (
                    <Card key={item.id} padding={3}>
                      <VStack gap={2}>
                        <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
                          <TemporalValue value={item.sendAt} kind="datetime" mode="absolute" size="sm" weight="semibold" />
                          <HStack gap={1.5}>
                            <Button
                              size="sm"
                              variant="secondary"
                              label={t("Restore to draft")}
                              isLoading={busyId === item.id}
                              isDisabled={Boolean(busyId)}
                              onClick={() => void handleRestore(item)}
                            />
                            <Button
                              size="sm"
                              variant="ghost"
                              label={t("Cancel scheduled message")}
                              isLoading={busyId === item.id}
                              isDisabled={Boolean(busyId)}
                              onClick={() => void handleCancel(item.id)}
                            />
                          </HStack>
                        </HStack>
                        {item.body && <Text type="body">{formatMentionsText(item.body, people)}</Text>}
                        {(item.refs ?? []).length > 0 && (
                          <HStack gap={1} wrap="wrap">
                            {(item.refs ?? []).map((ref) => (
                              <Token
                                key={ref}
                                size="sm"
                                color="blue"
                                label={formatRecordChipLabel(ref, cards?.[ref], entities, actions)}
                              />
                            ))}
                          </HStack>
                        )}
                        {gallery.length > 0 && <AttachmentGallery items={gallery} scale="sm" />}
                      </VStack>
                    </Card>
                  );
                })
              )}
            </VStack>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack hAlign="end">
              <Button label={t("Close")} variant="secondary" onClick={onClose} />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}

export function ForwardMessageDialog({
  message,
  people,
  channels,
  directs,
  selfChannelId,
  principalId,
  onClose,
  onForward,
}: {
  message: MessageItemView;
  people?: Record<string, string>;
  channels: ChannelNavItem[];
  directs: DirectNavItem[];
  selfChannelId: string;
  principalId: string;
  onClose: () => void;
  onForward: (payload: { destination: string; createDirectPeer?: string; comment: string }) => AsyncDone;
}) {
  const communicable = useCommunicableDirectory([principalId]);
  const [targetKey, setTargetKey] = useState("");
  const [comment, setComment] = useState("");
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const options = useMemo(() => {
    const out: { value: string; label: string; description?: string }[] = [];
    const writableChannels = channels.filter((ch) => !ch.archived && (ch.joined || ch.kind === "open"));
    for (const ch of writableChannels) {
      out.push({
        value: `ch:${ch.id}`,
        label: `#${ch.name}`,
        description: ch.kind === "private" ? t("Private channel") : t("Public channel"),
      });
    }
    const directPeers = new Set<string>();
    for (const dm of directs) {
      if (!dm.isGroup && dm.memberId) directPeers.add(dm.memberId);
      out.push({
        value: `ch:${dm.channelId}`,
        label: dm.name,
        description: dm.isGroup ? t("Group conversation") : dm.agent ? t("AI Agent") : t("Direct messages"),
      });
    }
    for (const peer of communicable) {
      if (directPeers.has(peer.id)) continue;
      out.push({
        value: `peer:${peer.id}`,
        label: peer.name,
        description: peer.agent ? `${t("AI Agent")} · @${peer.id}` : `@${peer.id}`,
      });
    }
    if (selfChannelId) {
      out.push({
        value: `ch:${selfChannelId}`,
        label: t("Saved messages"),
        description: t("Your personal space"),
      });
    }
    return out;
  }, [channels, directs, communicable, selfChannelId]);

  const submit = async () => {
    if (!targetKey || busy) return;
    setBusy(true);
    setFailure("");
    try {
      if (targetKey.startsWith("peer:")) {
        const peerId = targetKey.slice("peer:".length);
        const dmChannelId = directChannelIdFor(principalId, peerId);
        await onForward({ destination: dmChannelId, createDirectPeer: peerId, comment: comment.trim() });
      } else {
        const dstChannel = targetKey.slice("ch:".length);
        await onForward({ destination: dstChannel, comment: comment.trim() });
      }
      onClose();
    } catch (problem) {
      setFailure(reasonOf(problem));
      setBusy(false);
    }
  };

  const author = people?.[message.by] ?? message.by;
  const preview = formatMentionsText(message.body, people) || t("Shared an attachment or record");

  return (
    <Dialog isOpen onOpenChange={onClose} width={500} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("Forward message")} onOpenChange={onClose} />}
        content={
          <LayoutContent>
            <FormLayout defaultOptionality="optional">
              {failure && <Banner status="error" title={t("Not done")} description={failure} />}
              <Card padding={3}>
                <VStack gap={1}>
                  <Text weight="medium" size="sm">{author}</Text>
                  <Text type="supporting" color="secondary" maxLines={3}>{preview}</Text>
                </VStack>
              </Card>
              <Selector
                label={t("Destination")}
                isRequired
                hasSearch
                placeholder={t("Select…")}
                searchPlaceholder={t("Search")}
                value={targetKey}
                onChange={setTargetKey}
                options={options}
              />
              <TextArea
                label={t("Add a note")}
                rows={3}
                value={comment}
                onChange={setComment}
              />
            </FormLayout>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} hAlign="end">
              <Button label={t("Cancel")} variant="secondary" onClick={onClose} />
              <Button
                label={t("Forward")}
                variant="primary"
                isDisabled={!targetKey || busy}
                isLoading={busy}
                onClick={() => void submit()}
              />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}

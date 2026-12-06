import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { DateInput } from "@astryxdesign/core/DateInput";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { NumberInput } from "@astryxdesign/core/NumberInput";
import { Selector } from "@astryxdesign/core/Selector";
import { Switch } from "@astryxdesign/core/Switch";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { type ComponentProps, useEffect, useMemo, useState } from "react";
import { type Api, reasonOf, request, reread, send } from "../host";
import { t } from "../i18n";
import { ActionDialog } from "./ActionDialog";
import { enterable } from "./fieldRules";
import type { AsyncDone, MessageAttachment, MessageItemView } from "./messagesModel";

export function CreatePollDialog({
  onClose,
  onSubmit,
}: {
  onClose: () => void;
  onSubmit: (payload: { question: string; options: string[]; maxChoices: number; anonymous: boolean }) => AsyncDone;
}) {
  const [question, setQuestion] = useState("");
  const [options, setOptions] = useState<string[]>(["", ""]);
  const [maxChoices, setMaxChoices] = useState(1);
  const [anonymous, setAnonymous] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const filledOptions = options.map((opt) => opt.trim()).filter(Boolean);
  const canCreate = Boolean(question.trim()) && filledOptions.length >= 2 && !busy;

  const submit = async () => {
    if (!canCreate) return;
    setBusy(true);
    setFailure("");
    try {
      await onSubmit({
        question: question.trim(),
        options: filledOptions,
        maxChoices: Math.max(1, Math.min(maxChoices, filledOptions.length)),
        anonymous,
      });
      onClose();
    } catch (problem) {
      setFailure(reasonOf(problem));
      setBusy(false);
    }
  };

  return (
    <Dialog isOpen onOpenChange={onClose} width={500} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("Create poll")} onOpenChange={onClose} />}
        content={
          <LayoutContent>
            <FormLayout defaultOptionality="optional">
              {failure && <Banner status="error" title={t("Not done")} description={failure} />}
              <TextInput
                label={t("Question")}
                isRequired
                hasAutoFocus
                value={question}
                onChange={setQuestion}
              />
              <VStack gap={2}>
                {options.map((opt, idx) => (
                  <HStack key={idx} gap={2} vAlign="end">
                    <StackItem size="fill">
                      <TextInput
                        label={t("Poll option {index}").replace("{index}", String(idx + 1))}
                        isRequired={idx < 2}
                        value={opt}
                        onChange={(val) => setOptions((prev) => prev.map((entry, i) => (i === idx ? val : entry)))}
                      />
                    </StackItem>
                    {options.length > 2 && (
                      <Button
                        size="sm"
                        variant="ghost"
                        label={t("Remove")}
                        onClick={() => setOptions((prev) => prev.filter((_, i) => i !== idx))}
                      />
                    )}
                  </HStack>
                ))}
                {options.length < 10 && (
                  <HStack>
                    <Button
                      size="sm"
                      variant="secondary"
                      label={t("Add poll option")}
                      onClick={() => setOptions((prev) => [...prev, ""])}
                    />
                  </HStack>
                )}
              </VStack>
              <NumberInput
                label={t("Maximum choices")}
                isIntegerOnly
                value={maxChoices}
                onChange={(val) => setMaxChoices(typeof val === "number" && Number.isFinite(val) ? Math.max(1, val) : 1)}
              />
              <Switch label={t("Anonymous poll")} value={anonymous} onChange={setAnonymous} />
            </FormLayout>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} hAlign="end">
              <Button label={t("Cancel")} variant="secondary" onClick={onClose} />
              <Button label={t("Create poll")} variant="primary" isDisabled={!canCreate} isLoading={busy} onClick={() => void submit()} />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}

export function ScheduleMessageDialog({
  initialBody,
  onClose,
  onSubmit,
}: {
  initialBody: string;
  onClose: () => void;
  onSubmit: (payload: { body: string; sendAt: string }) => AsyncDone;
}) {
  const [body, setBody] = useState(initialBody);
  const [dateValue, setDateValue] = useState(() => {
    const tomorrow = new Date(Date.now() + 86400_000);
    return tomorrow.toISOString().slice(0, 10);
  });
  const [timeValue, setTimeValue] = useState("09:00");
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const submit = async () => {
    const trimmed = body.trim();
    if (!trimmed || !dateValue || busy) return;
    const parsed = Date.parse(`${dateValue}T${timeValue || "09:00"}:00`);
    if (!Number.isFinite(parsed) || parsed <= Date.now()) {
      setFailure(t("Choose a future date and time."));
      return;
    }
    setBusy(true);
    setFailure("");
    try {
      await onSubmit({ body: trimmed, sendAt: new Date(parsed).toISOString() });
      onClose();
    } catch (problem) {
      setFailure(reasonOf(problem));
      setBusy(false);
    }
  };

  return (
    <Dialog isOpen onOpenChange={onClose} width={480} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("Schedule message")} onOpenChange={onClose} />}
        content={
          <LayoutContent>
            <FormLayout defaultOptionality="optional">
              {failure && <Banner status="error" title={t("Not done")} description={failure} />}
              <TextArea label={t("Message")} isRequired rows={3} value={body} onChange={setBody} />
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
                isDisabled={!body.trim() || !dateValue || busy}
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

export function MessageToRecordDialog({
  message,
  entities,
  actions,
  onClose,
  onCreated,
}: {
  message: MessageItemView;
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  onClose: () => void;
  onCreated: (type: string, id: string) => void;
}) {
  const [selectedType, setSelectedType] = useState("");
  const creatable = useMemo(() => {
    const bySchema = new Map(actions.map((a) => [a.schema, a]));
    return entities.flatMap((entity) => {
      if (entity.type.startsWith("platform.") || entity.type.startsWith("work.") || entity.type.startsWith("build.") || entity.type.startsWith("files.")) {
        return [];
      }
      const action = bySchema.get(`${entity.type}.create`);
      if (!action || action.confirmationOnly) return [];
      if (action.payload.some((p) => p.required && !enterable(p))) return [];
      return [{ entity, action }];
    });
  }, [entities, actions]);

  const picked = creatable.find((entry) => entry.entity.type === selectedType);

  if (picked) {
    const rawBody = (message.body ?? "").trim();
    const firstLine = rawBody.split("\n")[0]?.slice(0, 120) ?? "";
    const initial: Record<string, unknown> = {};
    const displayField = picked.action.payload.find((p) => p.name === picked.entity.display && (p.type === "string" || p.type === "text"));
    if (displayField && firstLine) initial[displayField.name] = firstLine;
    const notesField = picked.action.payload.find(
      (p) => p.name !== displayField?.name && (p.type === "longtext" || p.name === "description" || p.name === "notes" || p.name === "summary"),
    );
    if (notesField && rawBody) initial[notesField.name] = rawBody;
    return (
      <ActionDialog
        action={picked.action}
        described={picked.entity}
        heading={t("New record from message")}
        confirm={t("Create")}
        revision={0}
        initial={initial}
        onClose={onClose}
        onDone={(id) => onCreated(picked.entity.type, id)}
      />
    );
  }

  return (
    <Dialog isOpen onOpenChange={onClose} width={460} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("New record from message")} onOpenChange={onClose} />}
        content={
          <LayoutContent>
            <FormLayout defaultOptionality="optional">
              <Selector
                label={t("Record type")}
                isRequired
                hasSearch
                placeholder={t("Select…")}
                searchPlaceholder={t("Search")}
                value={selectedType}
                onChange={setSelectedType}
                options={creatable.map((entry) => ({
                  value: entry.entity.type,
                  label: t(entry.entity.title),
                  description: entry.entity.type,
                }))}
              />
            </FormLayout>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} hAlign="end">
              <Button label={t("Cancel")} variant="secondary" onClick={onClose} />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}

export function AttachFileToRecordDialog({
  attachment,
  actions,
  onClose,
  onAttached,
}: {
  attachment: MessageAttachment;
  actions: Api.Action[];
  onClose: () => void;
  onAttached: (target: string) => void;
}) {
  const [query, setQuery] = useState("");
  const [hits, setHits] = useState<Api.Hit[]>([]);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const attachAction = actions.find((entry) => entry.schema === "files.file.attach");
  const hash = attachment.hash || attachment.id || attachment.item || "";

  useEffect(() => {
    const trimmed = query.trim();
    if (!trimmed) {
      setHits([]);
      return;
    }
    const controller = new AbortController();
    request<Api.Hit[]>(`/v1/search?q=${encodeURIComponent(trimmed)}`, { signal: controller.signal })
      .then((list) => {
        if (!controller.signal.aborted) {
          setHits(list.filter((h) => h.id && h.group !== "member" && !h.type.startsWith("work.") && !h.type.startsWith("platform.")).slice(0, 10));
        }
      })
      .catch(() => undefined);
    return () => controller.abort();
  }, [query]);

  const attachTo = async (hit: Api.Hit) => {
    if (!attachAction || !hash || busy) return;
    setBusy(true);
    setFailure("");
    const target = `${hit.type}/${hit.id}`;
    try {
      await send(attachAction, crypto.randomUUID(), {
        hash,
        name: attachment.name,
        contentType: attachment.mime,
        size: attachment.size,
        target,
      }, 0);
      reread();
      onAttached(target);
    } catch (problem) {
      setFailure(reasonOf(problem));
      setBusy(false);
    }
  };

  return (
    <Dialog isOpen onOpenChange={onClose} width={500} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("Attach file to record")} onOpenChange={onClose} />}
        content={
          <LayoutContent>
            <VStack gap={3}>
              {failure && <Banner status="error" title={t("Not done")} description={failure} />}
              <Text type="supporting" color="secondary">{attachment.name}</Text>
              <TextInput
                label={t("Find target record")}
                placeholder={t("Search records…")}
                hasAutoFocus
                value={query}
                onChange={setQuery}
              />
              {hits.length > 0 && (
                <List density="compact">
                  {hits.map((hit) => (
                    <ListItem
                      key={`${hit.type}/${hit.id}`}
                      label={hit.title || hit.id}
                      description={hit.typeTitle ? `${t(hit.typeTitle)} · ${hit.id}` : `${hit.type}/${hit.id}`}
                      endContent={
                        <Button
                          size="sm"
                          variant="secondary"
                          label={t("Attach")}
                          isDisabled={!attachAction || !hash || busy}
                          onClick={() => void attachTo(hit)}
                        />
                      }
                    />
                  ))}
                </List>
              )}
            </VStack>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} hAlign="end">
              <Button label={t("Cancel")} variant="secondary" onClick={onClose} />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}

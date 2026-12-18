import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CheckboxInput } from "@astryxdesign/core/CheckboxInput";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { MultiSelector } from "@astryxdesign/core/MultiSelector";
import { Selector } from "@astryxdesign/core/Selector";
import { Heading, Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { InboxIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useEffect, useMemo, useState } from "react";
import { type Api, reasonOf, reread, send } from "../host";
import { t } from "../i18n";
import type { Values } from "./describe";

type InboxConfig = {
  member?: string;
  due?: string;
  open?: Record<string, string[]>;
};

type ScopeConfig = {
  owner?: string;
  unit?: string;
  structure?: string;
  assigned?: boolean;
};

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
});

function parseViewObject(raw: unknown): Record<string, unknown> {
  if (!raw) return {};
  if (typeof raw === "string") {
    try {
      const parsed = JSON.parse(raw) as unknown;
      return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? (parsed as Record<string, unknown>) : {};
    } catch {
      return {};
    }
  }
  if (typeof raw === "object" && !Array.isArray(raw)) return { ...(raw as Record<string, unknown>) };
  return {};
}

function parseScopeObject(raw: unknown): ScopeConfig {
  if (!raw) return {};
  if (typeof raw === "string") {
    try {
      const parsed = JSON.parse(raw) as unknown;
      return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? (parsed as ScopeConfig) : {};
    } catch {
      return {};
    }
  }
  if (typeof raw === "object" && !Array.isArray(raw)) return { ...(raw as ScopeConfig) };
  return {};
}

export function ObjectInboxCard({
  source,
  fields,
  states,
  editAction,
  objectId,
  revision,
  refreshing,
  onAccepted,
}: {
  source: Values;
  fields: Values[];
  states: Values[];
  editAction?: Api.Action;
  objectId: string;
  revision: number;
  refreshing: boolean;
  onAccepted: (revision: number) => void;
}) {
  const toast = useToast();
  const canWriteView = Boolean(editAction?.payload.some((param) => param.name === "view"));
  const canWriteScope = Boolean(editAction?.payload.some((param) => param.name === "scope"));
  const canWrite = canWriteView || canWriteScope;

  const memberOptions = useMemo(
    () =>
      fields
        .filter((f) => f.name && f.type === "member")
        .map((f) => ({ value: String(f.name), label: t(String(f.title ?? f.name)) })),
    [fields],
  );
  const unitOptions = useMemo(
    () =>
      fields
        .filter((f) => f.name && (f.type === "reference" || f.type === "text"))
        .map((f) => ({ value: String(f.name), label: t(String(f.title ?? f.name)) })),
    [fields],
  );
  const dueOptions = useMemo(
    () =>
      fields
        .filter((f) => f.name && (f.type === "date" || f.type === "datetime"))
        .map((f) => ({ value: String(f.name), label: t(String(f.title ?? f.name)) })),
    [fields],
  );
  const stateOptions = useMemo(
    () =>
      states
        .filter((s) => s.name)
        .map((s) => ({ value: String(s.name), label: t(String(s.title ?? s.name)) })),
    [states],
  );
  const defaultOpenStates = useMemo(
    () =>
      states
        .filter((s) => s.name && s.tone !== "success" && !/^(?:cancelled|canceled|archived|closed|rejected)$/i.test(String(s.name)))
        .map((s) => String(s.name)),
    [states],
  );

  const currentView = useMemo(() => parseViewObject(source.view), [source.view]);
  const existingInbox = (currentView.inbox && typeof currentView.inbox === "object" ? currentView.inbox : undefined) as InboxConfig | undefined;
  const currentScope = useMemo(() => parseScopeObject(source.scope), [source.scope]);

  const [primaryHub, setPrimaryHub] = useState(() => Boolean(currentView.primaryHub));
  const [scopeOwner, setScopeOwner] = useState(() => String(currentScope.owner ?? ""));
  const [scopeUnit, setScopeUnit] = useState(() => String(currentScope.unit ?? ""));
  const [enabled, setEnabled] = useState(() => Boolean(existingInbox?.member));
  const [member, setMember] = useState(() => String(existingInbox?.member ?? memberOptions[0]?.value ?? ""));
  const [due, setDue] = useState(() => String(existingInbox?.due ?? dueOptions[0]?.value ?? ""));
  const [openStates, setOpenStates] = useState<string[]>(() => existingInbox?.open?.state ?? defaultOpenStates);
  const [saving, setSaving] = useState(false);
  const [failure, setFailure] = useState("");

  useEffect(() => {
    const parsedView = parseViewObject(source.view);
    const inbox = (parsedView.inbox ?? undefined) as InboxConfig | undefined;
    const scope = parseScopeObject(source.scope);
    setPrimaryHub(Boolean(parsedView.primaryHub));
    setScopeOwner(String(scope.owner ?? ""));
    setScopeUnit(String(scope.unit ?? ""));
    setEnabled(Boolean(inbox?.member));
    setMember(String(inbox?.member ?? memberOptions[0]?.value ?? ""));
    setDue(String(inbox?.due ?? ""));
    setOpenStates(inbox?.open?.state ?? defaultOpenStates);
  }, [source.view, source.scope, memberOptions, defaultOpenStates]);

  const hasMember = memberOptions.length > 0;
  const dirty = useMemo(() => {
    if (primaryHub !== Boolean(currentView.primaryHub)) return true;
    if (scopeOwner !== String(currentScope.owner ?? "") || scopeUnit !== String(currentScope.unit ?? "")) return true;
    const wasEnabled = Boolean(existingInbox?.member);
    if (enabled !== wasEnabled) return true;
    if (!enabled) return false;
    const prevOpen = (existingInbox?.open?.state ?? []).join(",");
    return member !== String(existingInbox?.member ?? "") || due !== String(existingInbox?.due ?? "") || openStates.join(",") !== prevOpen;
  }, [primaryHub, currentView.primaryHub, scopeOwner, scopeUnit, currentScope, enabled, existingInbox, member, due, openStates]);

  const invalidInbox = enabled && (!member || (!due && stateOptions.length === 0) || (stateOptions.length > 0 && openStates.length === 0));

  const saveConfig = async () => {
    if (!editAction || !canWrite || saving || refreshing || invalidInbox) return;
    setSaving(true);
    setFailure("");
    try {
      const payload: Record<string, unknown> = {};
      if (canWriteScope) {
        const nextScope: ScopeConfig = { ...currentScope };
        if (scopeOwner) nextScope.owner = scopeOwner;
        else delete nextScope.owner;
        if (scopeUnit) nextScope.unit = scopeUnit;
        else delete nextScope.unit;
        payload.scope = Object.keys(nextScope).length > 0 ? nextScope : null;
      }
      if (canWriteView) {
        const nextView: Record<string, unknown> = {
          version: 1,
          layout: "table",
          columns: fields.flatMap((f) => (f.name ? [String(f.name)] : [])).slice(0, 8),
          ...currentView,
        };
        if (primaryHub) nextView.primaryHub = true;
        else delete nextView.primaryHub;
        if (enabled && member) {
          if (!nextView.lanes && stateOptions.length > 0) nextView.lanes = "state";
          if (!nextView.dates && due) nextView.dates = due;
          nextView.inbox = {
            member,
            ...(due ? { due } : {}),
            ...(stateOptions.length > 0 && openStates.length > 0 ? { open: { state: openStates } } : {}),
          };
        } else {
          delete nextView.inbox;
        }
        payload.view = nextView;
      }
      const accepted = await send(editAction, objectId, payload, revision);
      onAccepted(accepted.revision);
      reread();
      toast({ body: t("Draft updated.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Card padding={0}>
      <HStack gap={2} vAlign="center" paddingInline={4} paddingBlock={3} xstyle={styles.header}>
        <HStack xstyle={styles.tile}>
          <Icon icon={InboxIcon} size="sm" />
        </HStack>
        <Heading level={3}>{t("Ownership, inbox and workbench")}</Heading>
        <StackItem size="fill" />
        {canWrite && dirty && (
          <Button
            size="sm"
            variant="secondary"
            label={t("Save")}
            isLoading={saving}
            isDisabled={saving || refreshing || invalidInbox}
            onClick={() => void saveConfig()}
          />
        )}
      </HStack>
      <VStack gap={3} padding={4}>
        {failure && <Banner status="error" title={t("Not saved")} description={failure} />}
        <Text type="supporting" color="secondary">
          {t("Separate data visibility (who can view or step in) from active duty (whose to-do queue receives open records).")}
        </Text>
        {canWriteView && (
          <CheckboxInput
            label={t("Set as primary sidebar hub for its application")}
            value={primaryHub}
            isDisabled={saving || refreshing}
            onChange={setPrimaryHub}
          />
        )}
        {(memberOptions.length > 0 || unitOptions.length > 0) && canWriteScope && (
          <HStack gap={3} wrap="wrap" vAlign="end">
            {memberOptions.length > 0 && (
              <StackItem size="fill">
                <Selector
                  label={t("Record owner field")}
                  placeholder={t("Creator (default)")}
                  hasClear
                  options={memberOptions}
                  value={scopeOwner || null}
                  isDisabled={!canWrite || saving || refreshing}
                  onChange={(val) => setScopeOwner(val ?? "")}
                />
              </StackItem>
            )}
            {unitOptions.length > 0 && (
              <StackItem size="fill">
                <Selector
                  label={t("Organization unit field")}
                  placeholder={t("Not set")}
                  hasClear
                  options={unitOptions}
                  value={scopeUnit || null}
                  isDisabled={!canWrite || saving || refreshing}
                  onChange={(val) => setScopeUnit(val ?? "")}
                />
              </StackItem>
            )}
          </HStack>
        )}
        {!hasMember ? (
          <Text type="supporting" color="secondary">
            {t("Add at least one member field and one date field above to enable personal to-dos and the smart workbench.")}
          </Text>
        ) : (
          <>
            <CheckboxInput
              label={t("Enable inbox and workbench")}
              value={enabled}
              isDisabled={!canWriteView || saving || refreshing}
              onChange={setEnabled}
            />
            {enabled && (
              <HStack gap={3} wrap="wrap" vAlign="end">
                <StackItem size="fill">
                  <Selector
                    label={t("Responsible member")}
                    options={memberOptions}
                    value={member}
                    isDisabled={!canWriteView || saving || refreshing}
                    onChange={setMember}
                  />
                </StackItem>
                <StackItem size="fill">
                  <Selector
                    label={t("Due date field")}
                    placeholder={t("Immediate when open")}
                    hasClear
                    options={dueOptions}
                    value={due || null}
                    isDisabled={!canWriteView || saving || refreshing}
                    onChange={(val) => setDue(val ?? "")}
                  />
                </StackItem>
                {stateOptions.length > 0 && (
                  <StackItem size="fill">
                    <MultiSelector
                      label={t("Open states")}
                      options={stateOptions}
                      value={openStates}
                      isDisabled={!canWriteView || saving || refreshing}
                      onChange={setOpenStates}
                    />
                  </StackItem>
                )}
              </HStack>
            )}
          </>
        )}
      </VStack>
    </Card>
  );
}

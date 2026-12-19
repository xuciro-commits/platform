import { Badge } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CheckboxInput } from "@astryxdesign/core/CheckboxInput";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, Layout, LayoutContent, LayoutFooter, VStack } from "@astryxdesign/core/Layout";
import { MultiSelector } from "@astryxdesign/core/MultiSelector";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Selector } from "@astryxdesign/core/Selector";
import { Tab, TabList } from "@astryxdesign/core/TabList";
import { Table, type TableColumn, pixel, proportional } from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { AdjustmentsHorizontalIcon } from "@heroicons/react/24/outline";
import { useEffect, useMemo, useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import { t } from "../i18n";
import { usePath } from "../router";
import type { Described } from "./describe";
import {
  type ApprovalPolicyRecord,
  type InboxPolicyRecord,
  isGovernableBusinessObject,
  readEffectiveInbox,
  type TransitionRow,
  workRuleActions,
} from "./objectGovernanceModel";
import { roleTitle } from "./rebac/shared";

export function ObjectGovernanceButton({
  described,
  catalog,
}: {
  described: Described;
  catalog: Api.Action[];
}) {
  const permissions = workRuleActions(catalog);
  const canRoute = Boolean(permissions.saveInbox || permissions.removeInbox);
  const canApprove = Boolean((permissions.saveApproval || permissions.removeApproval) && described.lifecycle?.transitions.length);
  const [open, setOpen] = useState(false);
  if (!isGovernableBusinessObject(described.type) || (!canRoute && !canApprove)) return null;
  return (
    <>
      <Button
        variant="secondary"
        icon={<Icon icon={AdjustmentsHorizontalIcon} size="sm" />}
        label={t("Work settings")}
        onClick={() => setOpen(true)}
      />
      {open && (
        <ObjectGovernanceDialog
          described={described}
          catalog={catalog}
          onClose={() => setOpen(false)}
        />
      )}
    </>
  );
}

export function ObjectGovernanceDialog({
  described,
  catalog,
  onClose,
}: {
  described: Described;
  catalog: Api.Action[];
  onClose: () => void;
}) {
  const toast = useToast();
  const currentPath = usePath();
  const routeApp = currentPath.split("/")[1] || "";
  const objectPrefix = described.type.includes(".") ? described.type.split(".")[0] : described.entity.app;

  const appsInfoRead = useRead<Api.AppInfo[]>("/v1/apps");
  const {
    saveInbox: saveInboxAction, removeInbox: removeInboxAction,
    saveApproval: saveApprovalPolicyAction, removeApproval: removeApprovalPolicyAction,
  } = workRuleActions(catalog);
  const canRoute = Boolean(saveInboxAction || removeInboxAction);
  const canApprove = Boolean((saveApprovalPolicyAction || removeApprovalPolicyAction) && described.lifecycle?.transitions.length);
  const inboxPoliciesRead = useRead<Api.RecordPage>(canRoute ? "/v1/records/work.inbox.policy?limit=200" : null);
  const approvalPoliciesRead = useRead<Api.RecordPage>(canApprove ? "/v1/records/work.approval.policy?limit=200" : null);
  const [tab, setTab] = useState<string>(canRoute ? "inbox" : "workflow");

  const existingInboxPolicy = useMemo<InboxPolicyRecord | undefined>(() => {
    if (inboxPoliciesRead.status !== "ready") return undefined;
    return (inboxPoliciesRead.data.records as InboxPolicyRecord[]).find((r) => r.object === described.type);
  }, [inboxPoliciesRead, described.type]);

  const effectiveInbox = useMemo(() => readEffectiveInbox(described.entity.view), [described.entity.view]);
  const stateField = described.lifecycle?.field || "state";
  const memberOptions = useMemo(
    () => described.entity.fields.filter((f) => f.type === "member").map((f) => ({ value: f.name, label: t(f.title) })),
    [described.entity.fields],
  );
  const dueOptions = useMemo(
    () => described.entity.fields.filter((f) => f.type === "date" || f.type === "datetime").map((f) => ({ value: f.name, label: t(f.title) })),
    [described.entity.fields],
  );
  const stateOptions = useMemo(
    () => (described.lifecycle?.states ?? []).map((s) => ({ value: s.name, label: t(s.title) })),
    [described.lifecycle],
  );
  const roleOptions = useMemo(() => {
    const roles = new Set<string>();
    if (appsInfoRead.status === "ready") {
      for (const app of appsInfoRead.data) {
        if (app.id === routeApp || app.id === objectPrefix || app.id === described.entity.app) {
          for (const r of app.roles) if (r && r !== "*") roles.add(r);
        }
      }
    }
    for (const r of effectiveInbox.roles ?? []) roles.add(r);
    for (const r of existingInboxPolicy?.roles ?? []) roles.add(r);
    return Array.from(roles).map((r) => ({ value: r, label: roleTitle(r) }));
  }, [appsInfoRead, routeApp, objectPrefix, described.entity.app, effectiveInbox.roles, existingInboxPolicy]);

  const initialEnabled = existingInboxPolicy ? existingInboxPolicy.enabled : !effectiveInbox.disabled && Boolean(effectiveInbox.member || effectiveInbox.roles?.length);
  const initialMode: "member" | "roles" = (existingInboxPolicy?.member || (!existingInboxPolicy?.roles?.length && effectiveInbox.member))
    ? "member"
    : memberOptions.length > 0 && roleOptions.length === 0 ? "member" : "roles";

  const [inboxEnabled, setInboxEnabled] = useState<boolean>(initialEnabled);
  const [routingMode, setRoutingMode] = useState<"member" | "roles">(initialMode);
  const [memberField, setMemberField] = useState<string>(() => existingInboxPolicy?.member || effectiveInbox.member || "");
  const [dutyRoles, setDutyRoles] = useState<string[]>(() => existingInboxPolicy?.roles ?? effectiveInbox.roles ?? []);
  const [dueField, setDueField] = useState<string>(() => existingInboxPolicy?.due || effectiveInbox.due || "");
  const [openStates, setOpenStates] = useState<string[]>(() => existingInboxPolicy?.openStates ?? effectiveInbox.open?.[stateField] ?? []);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  useEffect(() => {
    const nextEnabled = existingInboxPolicy ? existingInboxPolicy.enabled : !effectiveInbox.disabled && Boolean(effectiveInbox.member || effectiveInbox.roles?.length);
    const nextMode: "member" | "roles" = (existingInboxPolicy?.member || (!existingInboxPolicy?.roles?.length && effectiveInbox.member))
      ? "member"
      : memberOptions.length > 0 && roleOptions.length === 0 ? "member" : "roles";
    setInboxEnabled(nextEnabled);
    setRoutingMode(nextMode);
    setMemberField(existingInboxPolicy?.member || effectiveInbox.member || "");
    setDutyRoles(existingInboxPolicy?.roles ?? effectiveInbox.roles ?? []);
    setDueField(existingInboxPolicy?.due || effectiveInbox.due || "");
    setOpenStates(existingInboxPolicy?.openStates ?? effectiveInbox.open?.[stateField] ?? []);
  }, [existingInboxPolicy, effectiveInbox, memberOptions.length, roleOptions.length, stateField]);

  const targetAppScope = routeApp || objectPrefix || described.entity.app || "build";
  const invalidInbox = inboxEnabled && ((routingMode === "member" && !memberField) || (routingMode === "roles" && dutyRoles.length === 0) || (stateOptions.length > 0 && openStates.length === 0) || (stateOptions.length === 0 && !dueField));

  const saveInboxPolicy = async () => {
    if (!saveInboxAction || invalidInbox || busy) return;
    setBusy(true);
    setFailure("");
    try {
      const policyId = existingInboxPolicy?.id || `inbox-${described.type.replace(/[^a-zA-Z0-9_-]/g, "-")}`;
      await send(
        saveInboxAction,
        policyId,
        {
          app: existingInboxPolicy?.app || targetAppScope,
          object: described.type,
          enabled: inboxEnabled,
          member: inboxEnabled && routingMode === "member" ? memberField : "",
          roles: inboxEnabled && routingMode === "roles" ? dutyRoles : [],
          due: inboxEnabled ? dueField : "",
          openStates: inboxEnabled ? openStates : [],
        },
        existingInboxPolicy?.revision ?? 0,
      );
      reread();
      toast({ body: t("To-do routing saved and applied immediately.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const resetInboxPolicy = async () => {
    if (!removeInboxAction || !existingInboxPolicy || busy) return;
    setBusy(true);
    setFailure("");
    try {
      await send(removeInboxAction, existingInboxPolicy.id, {}, existingInboxPolicy.revision ?? 0);
      reread();
      toast({ body: t("Returned to default to-do routing.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const approvalPolicies = useMemo<ApprovalPolicyRecord[]>(
    () => (approvalPoliciesRead.status === "ready" ? (approvalPoliciesRead.data.records as ApprovalPolicyRecord[]) : []),
    [approvalPoliciesRead],
  );

  const transitionRows = useMemo<TransitionRow[]>(() => {
    if (!described.lifecycle) return [];
    const stateTitle = (name: string) => t(described.lifecycle?.states.find((s) => s.name === name)?.title ?? name);
    return described.lifecycle.transitions.map((tr) => {
      const act = catalog.find((a) => a.schema === tr.schema);
      return {
        key: tr.schema,
        schema: tr.schema,
        title: t(tr.title),
        routeText: `${tr.from.map(stateTitle).join(" / ")} → ${tr.to.map(stateTitle).join(" / ")}`,
        needsApproval: Boolean(act?.needsApproval),
        policy: approvalPolicies.find((p) => p.schema === tr.schema),
      };
    });
  }, [described.lifecycle, catalog, approvalPolicies]);

  const updateApprovalCount = async (row: TransitionRow, countText: string) => {
    const count = Number(countText);
    if (busy) return;
    setBusy(true);
    setFailure("");
    try {
      if (count <= 1 && row.policy && removeApprovalPolicyAction) {
        await send(removeApprovalPolicyAction, row.policy.id, {}, row.policy.revision ?? 0);
      } else if (count > 1 && saveApprovalPolicyAction) {
        const id = row.policy?.id || `appr-${row.schema.replace(/[^a-zA-Z0-9_-]/g, "-")}`;
        const ownerApp = row.schema.startsWith("build.") ? "build" : (described.entity.app || targetAppScope);
        await send(saveApprovalPolicyAction, id, { app: ownerApp, schema: row.schema, approvals: count, title: row.title }, row.policy?.revision ?? 0);
      }
      reread();
      toast({ body: t("Approval requirement saved.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const transitionColumns: TableColumn<TransitionRow>[] = useMemo(
    () => [
      {
        key: "title",
        header: t("Action"),
        width: proportional(2, { minWidth: 150 }),
        renderCell: (row) => (
          <HStack gap={2} vAlign="center">
            <Text weight="medium">{row.title}</Text>
            {row.needsApproval && <Badge variant="neutral" label={t("Approval")} />}
          </HStack>
        ),
      },
      {
        key: "route",
        header: t("States"),
        width: proportional(2, { minWidth: 180 }),
        renderCell: (row) => <Text type="supporting" color="secondary">{row.routeText}</Text>,
      },
      {
        key: "cosign",
        header: t("Approvals needed"),
        width: pixel(190),
        renderCell: (row) =>
          row.needsApproval && saveApprovalPolicyAction ? (
            <Selector
              label={t("Approvals needed")}
              isLabelHidden
              value={String(row.policy?.approvals ?? 1)}
              isDisabled={busy}
              options={[
                { value: "1", label: t("1 approver (default)") },
                { value: "2", label: t("2 distinct approvers") },
                { value: "3", label: t("3 distinct approvers") },
              ]}
              onChange={(val) => void updateApprovalCount(row, val)}
            />
          ) : (
            <Text type="supporting" color="secondary">{t("Direct execution")}</Text>
          ),
      },
    ],
    [busy, saveApprovalPolicyAction],
  );

  return (
    <Dialog isOpen onOpenChange={(open) => !open && !busy && onClose()} width={780}>
      <Layout
        height="fill"
        header={<DialogHeader title={`${t(described.entity.title)} · ${t("Work settings")}`} onOpenChange={(open) => !open && !busy && onClose()} />}
        content={
          <LayoutContent padding={4}>
            <VStack gap={4}>
              {failure && <Banner status="error" title={t("Not saved")} description={failure} />}
              {canRoute && canApprove && (
                <TabList value={tab} onChange={setTab} size="md" hasDivider>
                  <Tab value="inbox" label={t("To-do routing")} />
                  <Tab value="workflow" label={t("Workflow & co-sign")} />
                </TabList>
              )}

              {canRoute && (tab === "inbox" || !canApprove) && (
                <Card padding={4}>
                  <VStack gap={4}>
                    <HStack hAlign="between" vAlign="center" wrap="wrap" gap={2}>
                      <Text type="supporting" color="secondary">
                        {t("Choose who receives this work. This does not grant permission to view or act on records.")}
                      </Text>
                      <Text type="supporting" color="secondary">{existingInboxPolicy ? t("Custom workspace rule") : initialEnabled ? t("From the installed package") : t("No to-do rule set")}</Text>
                    </HStack>
                    <FormLayout defaultOptionality="optional">
                      <CheckboxInput
                        label={t("Push open records into Needs your action")}
                        value={inboxEnabled}
                        isDisabled={busy || !saveInboxAction}
                        onChange={setInboxEnabled}
                      />
                      {inboxEnabled && (
                        <>
                          {memberOptions.length > 0 && roleOptions.length > 0 && (
                            <SegmentedControl label={t("Duty target")} value={routingMode} onChange={(val) => setRoutingMode(val as "member" | "roles")}>
                              <SegmentedControlItem value="member" label={t("By responsible member field")} />
                              <SegmentedControlItem value="roles" label={t("By duty role")} />
                            </SegmentedControl>
                          )}
                          {routingMode === "member" && memberOptions.length > 0 ? (
                            <Selector label={t("Responsible member")} isRequired options={memberOptions} value={memberField} isDisabled={busy} onChange={setMemberField} />
                          ) : (
                            <MultiSelector label={t("Duty roles")} isRequired options={roleOptions} value={dutyRoles} isDisabled={busy} onChange={setDutyRoles} />
                          )}
                          {dueOptions.length > 0 && (
                            <Selector
                              label={t("Due date field")} description={effectiveInbox.immediate ? t("Used to prioritize open work.") : t("Send dated work when it becomes due.")}
                              placeholder={t("Immediate when open")}
                              hasClear
                              options={dueOptions}
                              value={dueField || null}
                              isDisabled={busy}
                              onChange={(val) => setDueField(val ?? "")}
                            />
                          )}
                          {stateOptions.length > 0 && (
                            <MultiSelector label={t("Open states")} isRequired options={stateOptions} value={openStates} isDisabled={busy} onChange={setOpenStates} />
                          )}
                        </>
                      )}
                    </FormLayout>
                    <HStack gap={2} hAlign="end">
                      {existingInboxPolicy && removeInboxAction && (
                        <Button size="sm" variant="ghost" label={t("Reset to default")} isDisabled={busy} onClick={() => void resetInboxPolicy()} />
                      )}
                      <Button
                        size="sm"
                        variant="primary"
                        label={t("Save to-do rule")}
                        isLoading={busy}
                        isDisabled={busy || invalidInbox || !saveInboxAction}
                        onClick={() => void saveInboxPolicy()}
                      />
                    </HStack>
                  </VStack>
                </Card>
              )}

              {canApprove && (tab === "workflow" || !canRoute) && (
                <VStack gap={3}>
                  <Text type="supporting" color="secondary">
                    {t("Changes apply immediately to new operations; completed records keep their accepted snapshot.")}
                  </Text>
                  <Card padding={0}>
                    <Table data={transitionRows} columns={transitionColumns} idKey="key" density="compact" dividers="rows" textOverflow="truncate" />
                  </Card>
                </VStack>
              )}
            </VStack>
          </LayoutContent>
        }
        footer={
          <LayoutFooter padding={4}>
            <HStack hAlign="end">
              <Button label={t("Close")} variant="secondary" isDisabled={busy} onClick={onClose} />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}

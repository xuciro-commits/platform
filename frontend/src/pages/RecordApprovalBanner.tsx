import { Banner } from "@astryxdesign/core/Banner";
import { VStack } from "@astryxdesign/core/Layout";
import { useMemo } from "react";
import { type Api, useRead, useReads } from "../host";
import { t } from "../i18n";
import type { Described } from "./describe";
import { motionStyles } from "./motion";
import { useMemberDirectoryMap } from "./rebac/shared";
import { ApprovalRowActions, offers, pickBlocked, pickLead } from "./workDeskActions";

type ApprovalRow = Api.ApprovalRequest & { id: string; revision?: number };
type RecordViewList = Api.RecordView[];

const systemPrefixes = ["platform.", "work.", "build.", "monitoring.", "files.", "ai.", "data.", "enterprise."];

function isBusinessType(type: string): boolean {
  return !systemPrefixes.some((prefix) => type.startsWith(prefix));
}

export function RecordApprovalBanner({
  described,
  id,
  values,
  allowed,
  catalog,
  onFailure,
}: {
  described: Described;
  id: string;
  values: Record<string, unknown>;
  allowed?: Api.RecordAction[];
  catalog: Api.Action[];
  onFailure: (reason: string) => void;
}) {
  const enabled = isBusinessType(described.type);
  const targetRef = `${described.type}/${id}`;
  const queryPath = useMemo(() => {
    if (!enabled) return null;
    const domain = JSON.stringify([
      ["target", "=", targetRef],
      ["state", "in", ["pending", "suspended"]],
    ]);
    return `/v1/records/work.approval?${new URLSearchParams({ limit: "10", actions: "1", domain })}`;
  }, [enabled, targetRef]);

  const approvalsPage = useRead<Api.RecordPage>(queryPath);
  const approvalRows = useMemo<ApprovalRow[]>(
    () => (approvalsPage.status === "ready" ? (approvalsPage.data.records as ApprovalRow[]) : []),
    [approvalsPage],
  );
  const detailPaths = useMemo(
    () => approvalRows.map((row) => `/v1/records/work.approval/${encodeURIComponent(row.id)}`),
    [approvalRows],
  );
  const approvalViews = useReads<Api.RecordView>(detailPaths);
  const { nameOf } = useMemberDirectoryMap();

  const blockedNotice = useMemo(() => {
    if (!enabled || !described.lifecycle || !allowed) return undefined;
    const { current, choices } = offers(described, values, allowed);
    const lead = pickLead(described, current, choices);
    const blocked = pickBlocked(described, current, choices);
    if (!blocked?.verdict.reason) return undefined;
    if (lead && blocked.step && lead.step) {
      const blockedTo = described.lifecycle.states.find((s) => s.name === blocked.step!.transition.to[0])?.tone;
      const leadTo = described.lifecycle.states.find((s) => s.name === lead.step!.transition.to[0])?.tone;
      if (blockedTo !== "success" || leadTo === "success") return undefined;
    }
    const label = t(blocked.step?.transition.title ?? blocked.action.title);
    return { label, reason: blocked.verdict.reason };
  }, [enabled, described, values, allowed]);

  const readyViews: RecordViewList = approvalViews.status === "ready" ? approvalViews.data : [];

  if (approvalRows.length === 0 && !blockedNotice) return null;

  return (
    <VStack gap={2} xstyle={motionStyles.bannerEnter}>
      {approvalRows.map((row, idx) => {
        const view = readyViews[idx];
        const step = row.levels?.[row.level ?? 0];
        const needed = step?.all ? (step.approvers?.length ?? 1) : (step?.count && step.count > 0 ? step.count : 1);
        const approvedCount = step?.approved?.length ?? 0;
        const requesterLabel = row.requester ? `${t("Requester")}: ${nameOf(row.requester)}` : "";
        const stepTitle = step?.title ? t(step.title) : "";
        const progressLabel = step ? `${approvedCount} / ${needed}` : "";
        const descParts = [stepTitle, progressLabel, requesterLabel].filter(Boolean);
        return (
          <Banner
            key={row.id}
            status="warning"
            title={`${t("Waiting for approval")} · ${t(row.title || "Approval request")}`}
            description={descParts.join(" · ")}
            endContent={
              view ? (
                <ApprovalRowActions
                  approvalId={row.id}
                  itemTitle={row.title || id}
                  view={view}
                  catalog={catalog}
                  onFailure={onFailure}
                />
              ) : undefined
            }
          />
        );
      })}
      {approvalRows.length === 0 && blockedNotice && (
        <Banner
          status="info"
          title={`${t("Why unavailable")} · ${blockedNotice.label}`}
          description={blockedNotice.reason}
        />
      )}
    </VStack>
  );
}

import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { useMemo, useState } from "react";
import { type Api, applyEditProposal, reasonOf, reread, send, useRead } from "../host";
import { t } from "../i18n";
import { StatusValue } from "../semantic";
import { type Described, describe } from "./describe";
import { compareRecords, RecordComparison } from "./RecordComparison";

type FilterKind = "all" | "conflict" | "create" | "update" | "reverse";

function operationMeta(op?: string): { color: "green" | "blue" | "red"; label: string } {
  if (op === "create") return { color: "green", label: t("New record") };
  if (op === "reverse") return { color: "red", label: t("Red-ink reversal") };
  return { color: "blue", label: t("Field update") };
}

function formatByteSize(bytes?: number): string {
  if (!bytes || bytes <= 0) return "";
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MiB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KiB`;
  return `${bytes} B`;
}

export function InboxBatchProposalSection({ engine, callId }: { engine: string; callId: string }) {
  const proposalRead = useRead<Api.EditProposal>(
    `/v1/capabilities/calls/${encodeURIComponent(engine)}/${encodeURIComponent(callId)}/edits`,
  );
  const entitiesRead = useRead<Api.EntityInfo[]>("/v1/entities");
  const catalogRead = useRead<Api.Action[]>("/v1/actions");
  const toast = useToast();
  const [busy, setBusy] = useState<"apply" | "reject" | "">("");
  const [failure, setFailure] = useState("");
  const [filter, setFilter] = useState<FilterKind>("all");
  const [showAll, setShowAll] = useState(false);

  const describedByType = useMemo(() => {
    const map = new Map<string, Described>();
    if (entitiesRead.status !== "ready" || catalogRead.status !== "ready") return map;
    for (const entity of entitiesRead.data) {
      map.set(entity.type, describe(entity, catalogRead.data));
    }
    return map;
  }, [entitiesRead, catalogRead]);

  if (proposalRead.status === "loading" || entitiesRead.status === "loading" || catalogRead.status === "loading") {
    return (
      <VStack gap={2}>
        <Skeleton height={24} index={0} />
        <Skeleton height={64} index={1} />
      </VStack>
    );
  }

  if (proposalRead.status !== "ready") {
    return (
      <Banner
        status="error"
        title={t("Batch proposal could not be loaded")}
        description={proposalRead.reason || t("Reload the page to try again.")}
      />
    );
  }

  const proposal = proposalRead.data;
  const summary = proposal.summary ?? {
    total: proposal.edits.length,
    creates: proposal.edits.filter((item) => item.operation === "create").length,
    updates: proposal.edits.filter((item) => !item.operation || item.operation === "update").length,
    reversals: proposal.edits.filter((item) => item.operation === "reverse").length,
  };
  const conflicts = proposal.conflicts ?? 0;
  const decision = proposal.decision || "pending";
  const reviewAction = catalogRead.status === "ready"
    ? catalogRead.data.find((entry) => entry.schema === "build.function-call.review")
    : undefined;

  const decisionMeta: Record<string, [string, "warning" | "success" | "danger" | "neutral"]> = {
    pending: ["Pending", "warning"],
    adopted: ["Approved", "success"],
    rejected: ["Rejected", "danger"],
    expired: ["Expired", "neutral"],
  };
  const statusBadge = decisionMeta[decision] ?? [decision, "neutral"];

  const orderedEdits = [...proposal.edits].sort((left, right) => {
    const leftConflict = left.conflict ? 0 : 1;
    const rightConflict = right.conflict ? 0 : 1;
    if (leftConflict !== rightConflict) return leftConflict - rightConflict;
    const rank = (op?: string) => (op === "reverse" ? 0 : op === "update" ? 1 : 2);
    return rank(left.operation) - rank(right.operation);
  });

  const filteredEdits = orderedEdits.filter((item) => {
    if (filter === "conflict") return Boolean(item.conflict);
    if (filter === "create") return item.operation === "create";
    if (filter === "reverse") return item.operation === "reverse";
    if (filter === "update") return !item.operation || item.operation === "update";
    return true;
  });

  const pageLimit = 8;
  const visibleEdits = showAll ? filteredEdits : filteredEdits.slice(0, pageLimit);

  const handleApprove = async () => {
    setBusy("apply");
    setFailure("");
    try {
      await applyEditProposal({ engine, id: callId });
      reread();
      toast({ body: t("Batch proposal applied.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
      reread();
    } finally {
      setBusy("");
    }
  };

  const handleReject = async () => {
    if (!reviewAction) return;
    setBusy("reject");
    setFailure("");
    try {
      await send(reviewAction, callId, { decision: "rejected" });
      reread();
      toast({ body: t("Batch proposal rejected.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy("");
    }
  };

  const filterChoices: { id: FilterKind; label: string; count: number }[] = [
    { id: "all", label: t("All actions"), count: summary.total },
    ...(conflicts > 0 ? [{ id: "conflict" as const, label: t("Revision conflicts"), count: conflicts }] : []),
    ...(summary.creates > 0 ? [{ id: "create" as const, label: t("New records"), count: summary.creates }] : []),
    ...(summary.updates > 0 ? [{ id: "update" as const, label: t("Field updates"), count: summary.updates }] : []),
    ...(summary.reversals > 0 ? [{ id: "reverse" as const, label: t("Reversals"), count: summary.reversals }] : []),
  ];

  return (
    <VStack gap={3}>
      {failure && <Banner status="error" title={t("Not done")} description={failure} />}
      {decision === "pending" && conflicts > 0 && (
        <Banner
          status="warning"
          title={t("Revision conflict detected")}
          description={t("Target records drifted after this solver run. Re-run the solver on the latest state or reject this proposal.")}
        />
      )}
      <MetadataList>
        <MetadataListItem label={t("Status")}>
          <StatusValue appearance="pill" label={t(statusBadge[0])} tone={statusBadge[1]} />
        </MetadataListItem>
        <MetadataListItem label={t("Proposed batch")}>
          <HStack gap={1.5} wrap="wrap" vAlign="center">
            <Token size="sm" label={`${summary.total} ${t("actions")}`} />
            {summary.creates > 0 && <Token size="sm" color="green" label={`+${summary.creates} ${t("New records")}`} />}
            {summary.updates > 0 && <Token size="sm" color="blue" label={`${summary.updates} ${t("Field updates")}`} />}
            {summary.reversals > 0 && <Token size="sm" color="red" label={`${summary.reversals} ${t("Reversals")}`} />}
            {conflicts > 0 && <Token size="sm" color="red" label={`${conflicts} ${t("Revision conflicts")}`} />}
          </HStack>
        </MetadataListItem>
        {proposal.fileRef && (
          <MetadataListItem label={t("Externalized payload")}>
            <HStack gap={1.5} wrap="wrap" vAlign="center">
              <Token size="sm" label={formatByteSize(proposal.size)} />
              {proposal.sha256 && <Text type="code" color="secondary">{`sha256:${proposal.sha256.slice(0, 12)}`}</Text>}
            </HStack>
          </MetadataListItem>
        )}
      </MetadataList>

      {filterChoices.length > 2 && (
        <HStack gap={1.5} wrap="wrap">
          {filterChoices.map((choice) => (
            <Button
              key={choice.id}
              size="sm"
              variant={filter === choice.id ? "primary" : "secondary"}
              label={`${choice.label} (${choice.count})`}
              onClick={() => {
                setFilter(choice.id);
                setShowAll(false);
              }}
            />
          ))}
        </HStack>
      )}

      <VStack gap={2}>
        {visibleEdits.map((edit, idx) => {
          const described = describedByType.get(edit.type);
          const rows = compareRecords(edit.before, edit.after, described, edit.refs);
          const badge = operationMeta(edit.operation);
          const typeLabel = edit.typeTitle ? t(edit.typeTitle) : edit.type;
          const actionLabel = edit.actionTitle ? t(edit.actionTitle) : edit.schema;
          const targetLabel = edit.targetTitle || edit.id;
          const revLabel = edit.operation === "create"
            ? t("New")
            : edit.conflict && edit.currentRevision !== undefined && edit.currentRevision !== edit.revision
              ? `rev ${edit.revision} → ${edit.currentRevision}`
              : `rev ${edit.revision}`;
          return (
            <Card key={`${edit.schema}:${edit.id}:${idx}`} padding={3}>
              <VStack gap={2}>
                <HStack gap={2} vAlign="center" wrap="wrap">
                  <Token size="sm" color={badge.color} label={badge.label} />
                  <Text weight="semibold">{`${typeLabel} · ${targetLabel}`}</Text>
                  <Text type="supporting" color="secondary">{actionLabel}</Text>
                  <Token size="sm" color={edit.conflict ? "red" : "gray"} label={revLabel} />
                </HStack>
                {edit.conflict && (
                  <Banner status="error" title={t("Revision guard mismatch")} description={edit.conflict} />
                )}
                <RecordComparison rows={rows} />
              </VStack>
            </Card>
          );
        })}
      </VStack>

      {filteredEdits.length > pageLimit && (
        <HStack gap={2}>
          <Button
            size="sm"
            variant="ghost"
            label={showAll ? t("Show fewer actions") : `${t("Show all actions")} (${filteredEdits.length})`}
            onClick={() => setShowAll((prev) => !prev)}
          />
        </HStack>
      )}

      {decision === "pending" && (
        <HStack gap={2} wrap="wrap">
          <Button
            label={t("Approve and apply")}
            variant="primary"
            isDisabled={busy !== ""}
            isLoading={busy === "apply"}
            onClick={() => void handleApprove()}
          />
          {reviewAction && (
            <Button
              label={t("Reject proposal")}
              variant="secondary"
              isDisabled={busy !== ""}
              isLoading={busy === "reject"}
              onClick={() => void handleReject()}
            />
          )}
        </HStack>
      )}
    </VStack>
  );
}

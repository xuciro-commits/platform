import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { useState } from "react";
import { type Api, reread, useRead } from "../host";
import { t } from "../i18n";
import { PersonValue, StatusValue } from "../semantic";
import { useAct, isDangerAction } from "./act";
import { RelatedRecord } from "./InboxRelatedRecord";

export function InboxApprovalSection({ id }: { id: string }) {
  const read = useRead<Api.RecordView>("/v1/records/work.approval/" + encodeURIComponent(id));
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const runner = useAct();
  const [failure, setFailure] = useState("");
  if (read.status === "loading" || catalog.status === "loading") return <Skeleton height={24} />;
  if (read.status !== "ready" || catalog.status !== "ready") return <Banner status="error" title={t("Not done")} description={read.status !== "ready" ? read.reason : catalog.status !== "ready" ? catalog.reason : ""} />;
  const values = read.data.values ?? {};
  const states: Record<string, [string, string]> = { pending: ["Pending", "warning"], approved: ["Approved", "success"], rejected: ["Rejected", "danger"], refused: ["Refused when run", "danger"], withdrawn: ["Withdrawn", "neutral"] };
  const state = states[String(values.state)] ?? [String(values.state ?? ""), "neutral"];
  const actions = catalog.data.filter((action) => action.target === "work.approval" && !action.new && read.data.actions?.some((allowed) => allowed.schema === action.schema && allowed.allowed));
  return (
    <VStack gap={3}>
      {failure && <Banner status="error" title={t("Not done")} description={failure} />}
      <MetadataList>
        {typeof values.target === "string" && values.target.includes("/") && <MetadataListItem label={t("Record")}><RelatedRecord reference={values.target} /></MetadataListItem>}
        {typeof values.requester === "string" && <MetadataListItem label={t("Requester")}><PersonValue id={values.requester} /></MetadataListItem>}
        <MetadataListItem label={t("Status")}><StatusValue appearance="pill" label={t(state[0])} tone={state[1]} /></MetadataListItem>
      </MetadataList>
      {actions.length > 0 && <HStack gap={2} wrap="wrap">
        {actions.map((action) => <Button key={action.schema} label={t(action.title)} variant={action.schema === "work.approval.approve" ? "primary" : "secondary"} isDisabled={runner.busy} onClick={() => runner.run({ action, id, revision: (read.data.record as { revision?: number }).revision, label: t(action.title), name: String(values.title ?? t("Approval")), reversible: Boolean(action.reverse), danger: isDangerAction(action), onRefused: setFailure, onDone: reread })} />)}
      </HStack>}
      {runner.element}
    </VStack>
  );
}

import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Token } from "@astryxdesign/core/Token";
import { useMemo, useState } from "react";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import { describe } from "./describe";
import { PageTitle, useGutter } from "./frame";
import { ObjectGovernanceDialog } from "./ObjectGovernanceDialog";
import { type ApprovalPolicyRecord, type InboxPolicyRecord, isGovernableBusinessObject } from "./objectGovernanceModel";

export function ApprovalPoliciesHubPage() {
  const gutter = useGutter();
  const entities = useRead<Api.EntityInfo[]>("/v1/entities");
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const inboxPolicies = useRead<Api.RecordPage>("/v1/records/work.inbox.policy?limit=200");
  const approvalPolicies = useRead<Api.RecordPage>("/v1/records/work.approval.policy?limit=200");

  const [query, setQuery] = useState("");
  const [selectedEntity, setSelectedEntity] = useState<Api.EntityInfo | null>(null);

  const inboxMap = useMemo(() => {
    const map = new Map<string, InboxPolicyRecord>();
    if (inboxPolicies.status === "ready") {
      for (const r of inboxPolicies.data.records as InboxPolicyRecord[]) {
        if (r.object) map.set(r.object, r);
      }
    }
    return map;
  }, [inboxPolicies]);

  const approvalCounts = useMemo(() => {
    const map = new Map<string, number>();
    if (approvalPolicies.status === "ready") {
      for (const r of approvalPolicies.data.records as ApprovalPolicyRecord[]) {
        const parts = (r.schema || "").split(".");
        if (parts.length >= 2) {
          const obj = `${parts[0]}.${parts[1]}`;
          map.set(obj, (map.get(obj) ?? 0) + 1);
        }
      }
    }
    return map;
  }, [approvalPolicies]);

  const governable = useMemo(() => {
    if (entities.status !== "ready") return [];
    const q = query.trim().toLowerCase();
    return entities.data.filter((ent) => {
      if (!isGovernableBusinessObject(ent.type)) return false;
      if (q && !ent.type.toLowerCase().includes(q) && !(ent.title ?? "").toLowerCase().includes(q)) return false;
      return true;
    });
  }, [entities, query]);

  return (
    <Layout
      height="fill"
      header={
        <LayoutHeader padding={gutter} hasDivider>
          <VStack gap={3}>
            <PageTitle title={t("Approval & inbox rules")}>
              <Text type="body" color="secondary">
                {t("Centralized governance over multi-level action approval chains and to-do inbox routing across every business object.")}
              </Text>
            </PageTitle>
            <HStack gap={2} vAlign="center">
              <TextInput label={t("Search")} isLabelHidden value={query} onChange={setQuery} placeholder={t("Filter business objects…")} />
              <Token label={`${governable.length} ${t("Business objects")}`} color="blue" size="sm" />
              <StackItem size="fill" />
            </HStack>
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {entities.status === "loading" && <Skeleton height={180} />}
          {entities.status === "error" && (
            <Banner status="error" title={t("This list could not be loaded")} description={entities.reason} />
          )}
          {entities.status === "ready" && governable.length === 0 && (
            <EmptyState
              headingLevel={2}
              title={t("No matching business objects")}
              description={t("Install a business package or clear your search filter to configure approval and inbox routing rules.")}
            />
          )}
          {entities.status === "ready" && governable.length > 0 && (
            <Card padding={0}>
              <List hasDividers aria-label={t("Approval & inbox rules")}>
                {governable.map((ent) => {
                  const inboxRule = inboxMap.get(ent.type);
                  const approvals = approvalCounts.get(ent.type) ?? 0;
                  return (
                    <ListItem
                      key={ent.type}
                      label={ent.title || ent.type}
                      description={ent.type}
                      onClick={() => setSelectedEntity(ent)}
                      endContent={
                        <HStack gap={2} vAlign="center">
                          {inboxRule && (
                            <Token
                              label={inboxRule.enabled ? t("Custom inbox routing") : t("Inbox muted")}
                              color={inboxRule.enabled ? "blue" : "gray"}
                              size="sm"
                            />
                          )}
                          {approvals > 0 && (
                            <Token label={`${approvals} ${t("Approval gates")}`} color="purple" size="sm" />
                          )}
                          <Button
                            label={t("Configure rules")}
                            variant="secondary"
                            size="sm"
                            onClick={() => setSelectedEntity(ent)}
                          />
                        </HStack>
                      }
                    />
                  );
                })}
              </List>
            </Card>
          )}

          {selectedEntity && catalog.status === "ready" && (
            <ObjectGovernanceDialog
              described={describe(selectedEntity, catalog.data)}
              catalog={catalog.data}
              onClose={() => setSelectedEntity(null)}
            />
          )}
        </LayoutContent>
      }
    />
  );
}

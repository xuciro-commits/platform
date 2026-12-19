import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Drawer, DrawerHeader } from "@astryxdesign/core/Drawer";
import { HStack, Layout, LayoutContent, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { useMemo, useState } from "react";
import { type Api, fetchRecordProvenance, type RecordProvenanceView, reasonOf, reread, send, useRead } from "../host";
import { dateText, t } from "../i18n";

type FollowRecord = { id: string; member?: string; target?: string };

export function RecordFollowAndProvenance({
  type,
  id,
  catalog,
}: {
  type: string;
  id: string;
  catalog: Api.Action[];
}) {
  const toast = useToast();
  const targetRef = `${type}/${id}`;
  const me = useRead<Api.MeView>("/v1/me");
  const follows = useRead<Api.RecordPage>("/v1/records/platform.follow?limit=200");
  const [busyFollow, setBusyFollow] = useState(false);

  const [provOpen, setProvOpen] = useState(false);
  const [provLoading, setProvLoading] = useState(false);
  const [provError, setProvError] = useState("");
  const [provData, setProvData] = useState<RecordProvenanceView | null>(null);

  const followAdd = catalog.find((a) => a.schema === "platform.follow.add");
  const followRemove = catalog.find((a) => a.schema === "platform.follow.remove");
  const principalId = me.status === "ready" ? me.data.principalId : "";

  const activeFollow = useMemo(() => {
    if (follows.status !== "ready") return undefined;
    return (follows.data.records as FollowRecord[]).find(
      (r) => r.target === targetRef && (!principalId || !r.member || r.member === principalId),
    );
  }, [follows, targetRef, principalId]);

  const toggleFollow = async () => {
    if (busyFollow) return;
    setBusyFollow(true);
    try {
      if (activeFollow && followRemove) {
        await send(followRemove, activeFollow.id, {});
        reread();
        toast({ body: t("Unfollowed record.") });
      } else if (!activeFollow && followAdd) {
        await send(followAdd, `flw-${crypto.randomUUID().slice(0, 8)}`, { target: targetRef });
        reread();
        toast({ body: t("Following record updates.") });
      }
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusyFollow(false);
    }
  };

  const openProvenance = async () => {
    setProvOpen(true);
    setProvLoading(true);
    setProvError("");
    try {
      const res = await fetchRecordProvenance(type, id);
      setProvData(res);
    } catch (problem) {
      setProvError(reasonOf(problem));
    } finally {
      setProvLoading(false);
    }
  };

  const fieldEntries = Object.entries(provData?.fields ?? {});

  return (
    <>
      {(followAdd || followRemove) && !type.startsWith("build.") && !type.startsWith("platform.") && (
        <Button
          label={activeFollow ? t("Following") : t("Follow")}
          variant={activeFollow ? "secondary" : "ghost"}
          size="sm"
          isLoading={busyFollow}
          onClick={() => void toggleFollow()}
        />
      )}
      <Button label={t("Provenance")} variant="ghost" size="sm" onClick={() => void openProvenance()} />

      {provOpen && (
        <Drawer isOpen onOpenChange={(open) => !open && setProvOpen(false)} width={520} label={t("Field provenance & lineage")}>
          <Layout
            height="fill"
            padding={4}
            header={<DrawerHeader title={t("Field provenance & lineage")} onOpenChange={(open) => !open && setProvOpen(false)} />}
            content={
              <LayoutContent isScrollable>
                <VStack gap={3}>
                  {provLoading && <Skeleton height={160} />}
                  {provError && <Banner status="error" title={t("Provenance unavailable")} description={provError} />}
                  {!provLoading && !provError && fieldEntries.length > 0 && (
                    <Card padding={0}>
                      <List hasDividers aria-label={t("Field provenance & lineage")}>
                        {fieldEntries.map(([fieldName, meta]) => (
                          <ListItem
                            key={fieldName}
                            label={fieldName}
                            description={[meta.action, meta.by, meta.at ? dateText(meta.at) : ""].filter(Boolean).join(" · ")}
                            endContent={
                              meta.source ? <Token label={meta.source} color="blue" size="sm" /> : undefined
                            }
                          />
                        ))}
                      </List>
                    </Card>
                  )}
                  {!provLoading && !provError && provData && (
                    <CodeBlock
                      code={JSON.stringify(provData, null, 2)}
                      language="json"
                      title={t("Provenance snapshot")}
                      hasCopyButton
                    />
                  )}
                  {!provLoading && !provError && !provData && (
                    <Text type="supporting" color="secondary">{t("No field provenance entries recorded yet.")}</Text>
                  )}
                </VStack>
              </LayoutContent>
            }
          />
        </Drawer>
      )}
    </>
  );
}

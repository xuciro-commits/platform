import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { NumberInput } from "@astryxdesign/core/NumberInput";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Tab, TabList } from "@astryxdesign/core/TabList";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { type ReactNode, useId, useState } from "react";
import { type Api, type Read, reasonOf, reread, request, useRead } from "../host";
import { t } from "../i18n";
import { TemporalValue } from "../semantic";

type Pane = "support" | "migrations" | "artifacts";

function Rows<Row>({ read, empty, row }: { read: Read<Row[]>; empty: string; row: (item: Row, index: number) => ReactNode }) {
  if (read.status === "loading") return <VStack gap={2}>{[0, 1].map((index) => <Skeleton key={index} height={44} index={index} />)}</VStack>;
  if (read.status === "error" || read.status === "refused") return <Banner status="error" title={t("Could not load")} description={read.reason} />;
  if (read.data.length === 0) return <EmptyState headingLevel={3} title={t("Nothing here yet")} description={empty} />;
  return <List>{read.data.map(row)}</List>;
}

function SupportPane({ tenant }: { tenant: string }) {
  const toast = useToast();
  const grants = useRead<Api.SupportGrant[]>(`/v1/host/tenants/${encodeURIComponent(tenant)}/support`);
  const [member, setMember] = useState("");
  const [reason, setReason] = useState("");
  const [minutes, setMinutes] = useState<number | null>(60);
  const [busy, setBusy] = useState(false);
  const ready = member.trim() && reason.trim() && minutes && minutes > 0;
  const open = async () => {
    if (!ready || busy) return;
    setBusy(true);
    try {
      await request<Api.SupportGrant>(`/v1/host/tenants/${encodeURIComponent(tenant)}/support`, { body: { member: member.trim(), reason: reason.trim(), minutes } });
      reread();
      setMember("");
      setReason("");
      toast({ body: t("Support session opened.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusy(false);
    }
  };
  return (
    <VStack gap={4}>
      <VStack gap={3}>
        <HStack gap={3} vAlign="end">
          <StackItem size="fill">
            <TextInput label={t("Member")} value={member} onChange={setMember} placeholder={t("Member ID in this workspace")} />
          </StackItem>
          <NumberInput label={t("Minutes")} value={minutes} onChange={setMinutes} min={1} />
        </HStack>
        <TextInput label={t("Reason")} value={reason} onChange={setReason} placeholder={t("Why you need to act as this member")} />
        <HStack hAlign="end">
          <Button label={t("Open support session")} variant="primary" isDisabled={!ready} isLoading={busy} onClick={() => void open()} />
        </HStack>
      </VStack>
      <Rows read={grants} empty={t("No support session has been opened for this workspace.")} row={(grant) => (
        <ListItem key={grant.id} label={grant.reason} description={`${grant.member} · ${t("{count} uses").replace("{count}", String(grant.uses))}`}
          endContent={<TemporalValue value={grant.expires} kind="datetime" mode="relative" size="xs" surface="inline" />} />
      )} />
    </VStack>
  );
}

export function HostTenantDetail({ tenant, onClose }: { tenant: string; onClose: () => void }) {
  const [pane, setPane] = useState<Pane>("support");
  const panelId = useId();
  const path = `/v1/host/tenants/${encodeURIComponent(tenant)}`;
  const migrations = useRead<Api.MigrationManifest[]>(pane === "migrations" ? `${path}/migrations` : null);
  const artifacts = useRead<Api.HostArtifactView[]>(pane === "artifacts" ? `${path}/artifacts` : null);
  return (
    <Dialog isOpen onOpenChange={(open) => !open && onClose()} width={760} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={tenant} onOpenChange={(open) => !open && onClose()} />}
        content={
          <LayoutContent>
            <VStack gap={3}>
              <TabList value={pane} onChange={(value) => setPane(value as Pane)} role="tablist" hasDivider>
                <Tab id={`${panelId}-support`} value="support" label={t("Support sessions")} panelId={panelId} />
                <Tab id={`${panelId}-migrations`} value="migrations" label={t("Migrations")} panelId={panelId} />
                <Tab id={`${panelId}-artifacts`} value="artifacts" label={t("Artifacts")} panelId={panelId} />
              </TabList>
              <VStack gap={0} id={panelId} role="tabpanel" aria-labelledby={`${panelId}-${pane}`}>
                {pane === "support" && <SupportPane tenant={tenant} />}
                {pane === "migrations" && (
                  <Rows read={migrations} empty={t("Nothing has been moved in or out of this workspace.")} row={(moved, index) => (
                    <ListItem key={`${moved.key}-${index}`} label={`${moved.from} → ${moved.to}`}
                      description={[moved.member, t("{count} types").replace("{count}", String(moved.types.length))].join(" · ")}
                      endContent={<TemporalValue value={moved.at} kind="datetime" mode="relative" size="xs" surface="inline" />} />
                  )} />
                )}
                {pane === "artifacts" && (
                  <Rows read={artifacts} empty={t("This workspace has no trusted releases or saved candidates.")} row={(artifact) => (
                    <ListItem key={artifact.candidate} label={artifact.candidate}
                      description={[t("{count} assets").replace("{count}", String(artifact.assets)), artifact.note].filter(Boolean).join(" · ")}
                      endContent={<StatusDot variant={artifact.verified ? "success" : "warning"} label={artifact.active ? t("Active") : artifact.verified ? t("Verified") : t("Not verified")} />} />
                  )} />
                )}
              </VStack>
            </VStack>
          </LayoutContent>
        }
      />
    </Dialog>
  );
}

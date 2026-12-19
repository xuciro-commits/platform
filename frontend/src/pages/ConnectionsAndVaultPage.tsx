import { Button } from "@astryxdesign/core/Button";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { useState } from "react";
import type { Api } from "../host";
import { t } from "../i18n";
import { usePath } from "../router";
import { useGutter } from "./frame";
import { listPage } from "./ListEntry";
import { recordList } from "./RecordList";

const ConnectionsRecordList = recordList({
  type: "build.connection",
  project: true,
  title: "Connections",
  about: "A connection is an external system this workspace reads from or writes back to: a kind, an address and a sealed credential reference.",
});

const CredentialsVaultList = listPage<Api.CredentialCatalog, Api.CredentialInfo>({
  title: "Credentials",
  about: "A credential is a sealed secret or a deployment reference that connections use; its plaintext value is never shown after sealing.",
  read: "/v1/credentials",
  rows: (answer) => answer.credentials,
  id: (credential) => credential.id,
  columns: [
    { key: "title", header: "Credential", text: (credential) => credential.title },
    { key: "state", header: "State", width: 120, text: (credential) => t(credential.state), value: (credential) => credential.state, dot: (credential) => (credential.state === "active" ? "success" : "neutral") },
    { key: "kind", header: "Kind", width: 120, kind: "code", text: (credential) => credential.kind },
    { key: "source", header: "Source", width: 120, kind: "code", text: (credential) => credential.source },
    { key: "reference", header: "Reference", kind: "code", text: (credential) => credential.reference ?? "" },
    { key: "updated", header: "Updated", width: 140, kind: "time", text: (credential) => credential.updatedAt },
  ],
  groups: [
    { key: "kind", label: "Kind", of: (credential) => credential.kind },
    { key: "state", label: "State", of: (credential) => t(credential.state) },
  ],
  actions: {
    create: "platform.credential.save",
    row: (credential) => [
      {
        schema: "platform.credential.save",
        label: "Edit",
        initial: { title: credential.title, kind: credential.kind, source: credential.source, reference: credential.reference, bindings: credential.bindings },
        fixed: { id: credential.id, expectedVersion: credential.version },
      },
      ...(credential.state === "active" ? [{ schema: "platform.credential.disable", fixed: { expectedVersion: credential.version } }] : []),
    ],
  },
});

export function ConnectionsAndVaultPage() {
  const [tab, setTab] = useState<"connections" | "credentials">("connections");
  const gutter = useGutter();
  if (usePath().split("/")[3]) return <ConnectionsRecordList />;
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("Surface")} value={tab} onChange={(next) => setTab(next as "connections" | "credentials")}>
          <SegmentedControlItem value="connections" label={t("Connections")} />
          <SegmentedControlItem value="credentials" label={t("Sealed credentials")} />
        </SegmentedControl>
        <StackItem size="fill" />
        {tab === "connections" && (
          <Button label={t("Manage sealed credentials")} variant="ghost" size="sm" onClick={() => setTab("credentials")} />
        )}
      </HStack>
      <StackItem size="fill">
        {tab === "connections" ? <ConnectionsRecordList /> : <CredentialsVaultList />}
      </StackItem>
    </VStack>
  );
}

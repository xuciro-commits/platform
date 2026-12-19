import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { useEffect, useState } from "react";
import { type Api, type DevMailMessage, fetchDevMailbox, reasonOf, request, reread, useRead } from "../host";
import { dateText, t } from "../i18n";
import { PageTitle, useGutter } from "./frame";

type ActiveSessionRow = { id: string; current?: boolean; createdAt?: string; lastSeenAt?: string; agent?: string; ip?: string };

export function SsoIdentityPage() {
  const gutter = useGutter();
  const toast = useToast();
  const [tab, setTab] = useState<"posture" | "mailbox">("posture");
  const signIn = useRead<Api.SignIn>("/v1/sign-in");
  const sessions = useRead<ActiveSessionRow[]>("/v1/sessions");
  const [busy, setBusy] = useState(false);

  const [mailTo, setMailTo] = useState("");
  const [mails, setMails] = useState<DevMailMessage[]>([]);
  const [mailLoading, setMailLoading] = useState(false);
  const [mailError, setMailError] = useState("");
  const [selectedMail, setSelectedMail] = useState<DevMailMessage | null>(null);

  const loadMailbox = async (filterTo?: string) => {
    setMailLoading(true);
    setMailError("");
    try {
      const items = await fetchDevMailbox(filterTo);
      const list = Array.isArray(items) ? items : [];
      setMails(list);
      setSelectedMail(list[0] ?? null);
    } catch (problem) {
      setMailError(reasonOf(problem));
    } finally {
      setMailLoading(false);
    }
  };

  useEffect(() => {
    if (tab === "mailbox") void loadMailbox(mailTo);
  }, [tab]);

  const handleEndOthers = async () => {
    setBusy(true);
    try {
      await request<{ ended?: number }>("/v1/sessions/end-others", { body: {} });
      reread();
      toast({ body: t("Other active sessions revoked.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusy(false);
    }
  };

  return (
    <Layout
      height="fill"
      header={
        <LayoutHeader padding={gutter} hasDivider>
          <VStack gap={3}>
            <PageTitle
              title={t("Sign-in & identity")}
              actions={
                tab === "posture" ? (
                  <Button label={t("Revoke other sessions")} variant="secondary" size="sm" isLoading={busy} onClick={() => void handleEndOthers()} />
                ) : (
                  <Button label={t("Refresh mailbox")} variant="secondary" size="sm" isLoading={mailLoading} onClick={() => void loadMailbox(mailTo)} />
                )
              }
            >
              <Text type="body" color="secondary">
                {t("Inspect OpenID Connect (OIDC) federation, local workspace authentication policy, active sessions and captured verification emails.")}
              </Text>
            </PageTitle>
            <HStack gap={2} vAlign="center">
              <SegmentedControl size="sm" label={t("Section")} value={tab} onChange={(next) => setTab(next as "posture" | "mailbox")}>
                <SegmentedControlItem value="posture" label={t("Authentication & sessions")} />
                <SegmentedControlItem value="mailbox" label={t("Verification mailbox")} />
              </SegmentedControl>
              <StackItem size="fill" />
            </HStack>
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {tab === "posture" ? (
            <VStack gap={4}>
              {signIn.status === "loading" && <Skeleton height={140} />}
              {signIn.status === "error" && <Banner status="error" title={t("This list could not be loaded")} description={signIn.reason} />}
              {signIn.status === "ready" && (
                <Card padding={4}>
                  <VStack gap={3}>
                    <HStack justify="between" vAlign="center">
                      <Heading level={3}>{t("Authentication posture")}</Heading>
                      <HStack gap={2}>
                        <Token
                          label={signIn.data.issuer ? t("OIDC SSO enabled") : t("Local authentication")}
                          color={signIn.data.issuer ? "green" : "blue"}
                          size="sm"
                        />
                        {(signIn.data.identities?.length ?? 0) > 0 && (
                          <Token label={t("Development identities active")} color="orange" size="sm" />
                        )}
                      </HStack>
                    </HStack>
                    <MetadataList columns="single" label={{ position: "start", width: 180 }}>
                      <MetadataListItem label={t("OIDC issuer")}>
                        <Text type="code">{signIn.data.issuer || t("Not configured (using local identity store)")}</Text>
                      </MetadataListItem>
                      <MetadataListItem label={t("OIDC client ID")}>
                        <Text type="code">{signIn.data.client || "—"}</Text>
                      </MetadataListItem>
                      <MetadataListItem label={t("Email code sign-in")}>
                        <Text type="body">{signIn.data.localAuth ? t("Enabled") : t("Disabled")}</Text>
                      </MetadataListItem>
                    </MetadataList>
                  </VStack>
                </Card>
              )}

              {sessions.status === "ready" && sessions.data.length > 0 && (
                <Card padding={4}>
                  <VStack gap={3}>
                    <Heading level={3}>{t("Your active sessions")}</Heading>
                    <List hasDividers aria-label={t("Your active sessions")}>
                      {sessions.data.map((sess) => (
                        <ListItem
                          key={sess.id}
                          label={sess.id}
                          description={[sess.ip, sess.lastSeenAt ? dateText(sess.lastSeenAt) : ""].filter(Boolean).join(" · ")}
                          endContent={
                            <Token
                              label={sess.current ? t("Current device") : t("Signed in")}
                              color={sess.current ? "green" : "gray"}
                              size="sm"
                            />
                          }
                        />
                      ))}
                    </List>
                  </VStack>
                </Card>
              )}
            </VStack>
          ) : (
            <VStack gap={4}>
              <HStack gap={2} vAlign="center">
                <StackItem size="fill">
                  <TextInput
                    label={t("Recipient filter")}
                    isLabelHidden
                    value={mailTo}
                    onChange={setMailTo}
                    onEnter={() => void loadMailbox(mailTo)}
                    placeholder={t("Filter by recipient email…")}
                  />
                </StackItem>
                <Button label={t("Filter")} variant="secondary" size="sm" isLoading={mailLoading} onClick={() => void loadMailbox(mailTo)} />
              </HStack>
              {mailError && (
                <Banner
                  status="info"
                  title={t("Loopback development mailbox")}
                  description={mailError}
                />
              )}
              {!mailLoading && !mailError && mails.length === 0 && (
                <EmptyState
                  headingLevel={2}
                  title={t("No captured verification emails")}
                  description={t("One-time sign-in codes and workspace invitation emails captured on loopback development hosts appear here.")}
                />
              )}
              {mails.length > 0 && (
                <Card padding={0}>
                  <List hasDividers aria-label={t("Verification mailbox")}>
                    {mails.map((m) => (
                      <ListItem
                        key={m.id}
                        label={m.subject || m.to}
                        description={`${m.to} · ${m.sentAt ? dateText(m.sentAt) : ""}`}
                        isSelected={selectedMail?.id === m.id}
                        onClick={() => setSelectedMail(m)}
                      />
                    ))}
                  </List>
                </Card>
              )}
              {selectedMail && (
                <Card padding={4}>
                  <VStack gap={3}>
                    <Heading level={3}>{selectedMail.subject}</Heading>
                    <Text type="supporting" color="secondary">{`${selectedMail.from} -> ${selectedMail.to}`}</Text>
                    <CodeBlock code={selectedMail.text} language="plaintext" hasCopyButton />
                  </VStack>
                </Card>
              )}
            </VStack>
          )}
        </LayoutContent>
      }
    />
  );
}

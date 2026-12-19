import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { HStack, Layout, LayoutContent, LayoutHeader, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Heading, Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { useState } from "react";
import { type Api, reasonOf, request, reread, useRead } from "../host";
import { dateText, t } from "../i18n";
import { PageTitle, useGutter } from "./frame";

type ActiveSessionRow = { id: string; current?: boolean; createdAt?: string; lastSeenAt?: string; agent?: string; ip?: string };

export function SsoIdentityPage() {
  const gutter = useGutter();
  const toast = useToast();
  const signIn = useRead<Api.SignIn>("/v1/sign-in");
  const sessions = useRead<ActiveSessionRow[]>("/v1/sessions");
  const [busy, setBusy] = useState(false);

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
          <PageTitle
            title={t("Sign-in & identity")}
            actions={
              <Button label={t("Revoke other sessions")} variant="secondary" size="sm" isLoading={busy} onClick={() => void handleEndOthers()} />
            }
          >
            <Text type="body" color="secondary">
              {t("Inspect OpenID Connect (OIDC) federation, local workspace authentication policy and active credential sessions.")}
            </Text>
          </PageTitle>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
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
        </LayoutContent>
      }
    />
  );
}

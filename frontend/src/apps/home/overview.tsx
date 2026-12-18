import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { Grid } from "@astryxdesign/core/Grid";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, Layout, LayoutContent, VStack } from "@astryxdesign/core/Layout";
import { Heading, Text } from "@astryxdesign/core/Text";
import { installedApps, navigationApps, pathOf } from "../../apps";
import type { Api } from "../../host";
import { useRead } from "../../host";
import { t } from "../../i18n";
import { PageTitle, useGutter } from "../../pages/frame";
import { RequestAccessButton } from "../../pages/rebac/RequestAccessDialog";
import { WorkDesk } from "../../pages/WorkDesk";
import { WorkspaceWelcome } from "../../pages/WorkspaceWelcome";

function HomeOverview() {
  const gutter = useGutter();
  const me = useRead<Api.MeView>("/v1/me");
  const installed = useRead<Api.ApplicationView[]>("/v1/applications");
  const entities = useRead<Api.EntityInfo[]>("/v1/entities");
  const canManage =
    me.status === "ready" &&
    (Boolean(me.data.hostAdmin) ||
      me.data.apps.some((entry) => entry.id === "platform" || (entry.id === "build" && entry.role !== "user")));
  const visible =
    installed.status === "ready"
      ? navigationApps(installedApps(installed.data, entities.status === "ready" ? entities.data : []), canManage)
      : [];

  return (
    <Layout
      height="fill"
      content={
        <LayoutContent role="main" padding={0}>
          <VStack gap={6} padding={gutter} paddingBlockStart={3}>
            <PageTitle title={t("Overview")} actions={<RequestAccessButton variant="secondary" size="sm" />} />
            <WorkDesk apps={visible} hideWhenEmpty={installed.status === "ready" && visible.length === 0} />
            {installed.status === "ready" && visible.length === 0 ? (
              <WorkspaceWelcome canInstall={canManage} />
            ) : (
              <Grid columns={{ minWidth: 280, repeat: "fit" }} gap={4}>
                {visible.map((app) => (
                  <ClickableCard key={app.id} label={t(app.label)} href={pathOf(app)} height="100%">
                    <VStack gap={2}>
                      <HStack gap={2} vAlign="center">
                        <Icon icon={app.icon} size="md" />
                        <Heading level={4} accessibilityLevel={2}>{t(app.label)}</Heading>
                      </HStack>
                      {app.description && (
                        <Text type="supporting" color="secondary" maxLines={2}>{t(app.description)}</Text>
                      )}
                    </VStack>
                  </ClickableCard>
                ))}
              </Grid>
            )}
          </VStack>
        </LayoutContent>
      }
    />
  );
}

export default HomeOverview;

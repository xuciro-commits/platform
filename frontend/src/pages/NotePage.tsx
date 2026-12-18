import { Layout, LayoutContent, LayoutHeader, VStack } from "@astryxdesign/core/Layout";
import { Markdown } from "@astryxdesign/core/Markdown";
import { Text } from "@astryxdesign/core/Text";
import type { MouseEvent } from "react";
import { t } from "../i18n";
import { navigate } from "../router";
import { PageTitle, useGutter } from "./frame";

function followInternalLink(href: string, event: MouseEvent<HTMLAnchorElement>): false | void {
  if (href.startsWith("/")) {
    event.preventDefault();
    void navigate(href);
    return false;
  }
}

export function NotePage({ title, body }: { title: string; body: string }) {
  const gutter = useGutter();
  return (
    <Layout
      height="fill"
      contentWidth={960}
      header={
        <LayoutHeader padding={0} hasDivider>
          <VStack padding={gutter} paddingBlockStart={3} paddingBlockEnd={3}>
            <PageTitle title={t(title)} />
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
          <VStack gap={4}>
            {body ? <Markdown onLinkClick={followInternalLink}>{body}</Markdown> : <Text type="supporting" color="secondary">{t("No content yet")}</Text>}
          </VStack>
        </LayoutContent>
      }
    />
  );
}

import { Banner } from "@astryxdesign/core/Banner";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Heading, Text } from "@astryxdesign/core/Text";
import { useState } from "react";
import { useSession } from "../host";
import { t } from "../i18n";
import { usePath } from "../router";
import { useGutter } from "./frame";
import { recordList } from "./RecordList";

const PackageListingsList = recordList({
  type: "platform.packagelisting",
  title: "Catalog & listings",
  about: "Review, approve or reject frozen SHA-256 package submissions published to this private package directory.",
});

export function CatalogReviewPage() {
  const [tab, setTab] = useState<"listings" | "directory">("listings");
  const gutter = useGutter();
  if (usePath().split("/")[3]) return <PackageListingsList />;
  const session = useSession();
  const origin = typeof window !== "undefined" ? window.location.origin : "";
  const tenant = session?.tenant || "acceptance";
  const catalogUrl = `${origin}/v1/package-catalogs/${encodeURIComponent(tenant)}/catalog.json`;

  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("Surface")} value={tab} onChange={(next) => setTab(next as "listings" | "directory")}>
          <SegmentedControlItem value="listings" label={t("Listing applications")} />
          <SegmentedControlItem value="directory" label={t("Private catalog endpoint")} />
        </SegmentedControl>
        <StackItem size="fill" />
      </HStack>
      <StackItem size="fill">
        {tab === "listings" ? (
          <PackageListingsList />
        ) : (
          <VStack padding={gutter} gap={4}>
            <Banner
              status="info"
              title={t("Private package library feed")}
              description={t("Other workspaces can subscribe to this URL in Marketplace -> Manage library to install approved product versions.")}
            />
            <Card padding={4}>
              <VStack gap={3}>
                <Heading level={3}>{t("Catalog feed URL")}</Heading>
                <CodeBlock code={catalogUrl} language="plaintext" hasCopyButton />
              </VStack>
            </Card>
          </VStack>
        )}
      </StackItem>
    </VStack>
  );
}

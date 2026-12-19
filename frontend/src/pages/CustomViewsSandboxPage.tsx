import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, LayoutHeader, LayoutPanel, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Heading, Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { lazy, Suspense, useState } from "react";
import { useCustomViews } from "../host";
import { t } from "../i18n";
import { PageTitle, useGutter } from "./frame";

const CustomViewCanvasPage = lazy(() =>
  import("./CustomViewSurface").then((mod) => ({ default: mod.CustomViewCanvasPage })),
);

export function CustomViewsSandboxPage() {
  const gutter = useGutter();
  const views = useCustomViews();
  const [selectedKey, setSelectedKey] = useState("");
  const [previewing, setPreviewing] = useState(false);

  const items = views.status === "ready" ? views.data : [];
  const active = items.find((v) => `${v.package}/${v.name}` === selectedKey) ?? items[0];

  return (
    <Layout
      height="fill"
      header={
        <LayoutHeader padding={gutter} hasDivider>
          <PageTitle
            title={t("Custom view sandbox")}
            actions={
              active ? (
                <Button
                  label={previewing ? t("Show metadata") : t("Launch sandbox preview")}
                  variant="primary"
                  size="sm"
                  onClick={() => setPreviewing((v) => !v)}
                />
              ) : undefined
            }
          >
            <Text type="body" color="secondary">
              {t("Inspect digest-locked custom UI views served inside strict Content-Security-Policy (K89) isolation.")}
            </Text>
          </PageTitle>
        </LayoutHeader>
      }
      start={
        items.length > 0 ? (
          <LayoutPanel width={300} hasDivider padding={3}>
            <List density="compact" aria-label={t("Custom view sandbox")}>
              {items.map((v) => {
                const key = `${v.package}/${v.name}`;
                return (
                  <ListItem
                    key={key}
                    label={v.title || v.name}
                    description={`${v.package} · ${v.object || t("Canvas")}`}
                    isSelected={active && `${active.package}/${active.name}` === key}
                    onClick={() => {
                      setSelectedKey(key);
                      setPreviewing(false);
                    }}
                  />
                );
              })}
            </List>
          </LayoutPanel>
        ) : undefined
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {views.status === "loading" && <Skeleton height={180} />}
          {views.status === "error" && (
            <Banner status="error" title={t("This list could not be loaded")} description={views.reason} />
          )}
          {views.status === "ready" && items.length === 0 && (
            <EmptyState
              headingLevel={2}
              title={t("No custom sandbox views active")}
              description={t("Packages declaring digest-locked custom views (canvas, board or 3D twin surfaces) appear here with their SHA-256 verification status.")}
            />
          )}
          {active && !previewing && (
            <Card padding={4}>
              <VStack gap={4}>
                <HStack justify="between" vAlign="center">
                  <Heading level={3}>{active.title || active.name}</Heading>
                  <HStack gap={2}>
                    <Token label={t("CSP isolated")} color="green" size="sm" />
                    <Token label={active.package} color="blue" size="sm" />
                  </HStack>
                </HStack>
                <MetadataList columns="single" label={{ position: "start", width: 160 }}>
                  <MetadataListItem label={t("View name")}>
                    <Text type="code">{active.name}</Text>
                  </MetadataListItem>
                  <MetadataListItem label={t("Bound object")}>
                    <Text type="code">{active.object || t("Standalone canvas")}</Text>
                  </MetadataListItem>
                  <MetadataListItem label={t("SHA-256 digest")}>
                    <Text type="code">{active.digest}</Text>
                  </MetadataListItem>
                </MetadataList>
                <HStack justify="end">
                  <StackItem size="fill" />
                  <Button label={t("Launch sandbox preview")} variant="primary" onClick={() => setPreviewing(true)} />
                </HStack>
              </VStack>
            </Card>
          )}
          {active && previewing && (
            <Suspense fallback={<Skeleton height={420} />}>
              <CustomViewCanvasPage
                packageId={active.package}
                namespace={active.package}
                viewName={active.name}
                title={active.title || active.name}
                object={active.object}
              />
            </Suspense>
          )}
        </LayoutContent>
      }
    />
  );
}

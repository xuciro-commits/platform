import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Grid } from "@astryxdesign/core/Grid";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Layout, LayoutContent, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { pixel, proportional, Table, type TableColumn } from "@astryxdesign/core/Table";
import { Heading, Text } from "@astryxdesign/core/Text";
import { ArrowPathIcon } from "@heroicons/react/24/outline";
import { reread, useRead } from "../host";
import { t } from "../i18n";
import { NumberValue } from "../semantic";
import { PageTitle, useGutter } from "./frame";

type Cells = Record<string, string>;
export type DashboardMetric<Answer> = { title: string; href: string; value: (answer: Answer) => number };
export type DashboardColumn = { key: string; header: string; width?: number };
export type DashboardTable<Answer> = {
  title: string;
  label: string;
  href: string;
  empty?: string;
  columns: DashboardColumn[];
  rows: (answer: Answer) => Cells[];
};
export type DashboardDefinition<Answer> = {
  title: string;
  read: string;
  metrics: DashboardMetric<Answer>[];
  tables: DashboardTable<Answer>[];
};

export function dashboardPage<Answer>(definition: DashboardDefinition<Answer>) {
  return function DashboardEntry({ lead }: { lead?: import("react").ReactNode } = {}) {
    const read = useRead<Answer>(definition.read);
    const gutter = useGutter();
    return (
      <Layout
        height="fill"
        content={
          <LayoutContent role="main" padding={0}>
            <VStack gap={4} padding={gutter} paddingBlockStart={3}>
              <PageTitle
                title={t(definition.title)}
                actions={<IconButton label={t("Refresh")} tooltip={t("Refresh")} variant="ghost" size="sm" icon={<Icon icon={ArrowPathIcon} size="sm" />} onClick={reread} />}
              />
              {lead}
              {read.status === "loading" && (
                <Grid columns={{ minWidth: 200, max: 4 }} gap={3}>
                  {definition.metrics.map((metric, index) => (
                    <Skeleton key={metric.title} height={104} index={index} />
                  ))}
                </Grid>
              )}
              {read.status === "error" && (
                <Banner
                  status="error"
                  title={t("This page could not be loaded")}
                  description={read.reason || t("Reload the page to try again.")}
                  endContent={<Button label={t("Retry")} variant="ghost" size="sm" onClick={reread} />}
                />
              )}
              {read.status === "refused" && (
                <EmptyState
                  headingLevel={2}
                  title={t("You cannot see this page")}
                  description={read.reason || t("Ask an administrator of this workspace for access.")}
                />
              )}
              {read.status === "ready" && (
                <Grid columns={{ minWidth: 200, max: 4 }} gap={3}>
                  {definition.metrics.map((metric) => (
                    <Card key={metric.title}>
                      <VStack gap={1.5}>
                        <Heading level={4} accessibilityLevel={2}>{t(metric.title)}</Heading>
                        <NumberValue value={metric.value(read.data)} size="lg" weight="semibold" />
                        <Link href={metric.href} type="supporting">{t("View all")}</Link>
                      </VStack>
                    </Card>
                  ))}
                </Grid>
              )}
              {read.status === "ready" && (
                <Grid columns={{ minWidth: 320, repeat: "fit" }} gap={4}>
                  {definition.tables.map((table) => {
                    const data = table.rows(read.data);
                    const columns: TableColumn<Cells>[] = table.columns.map((column) => ({
                      key: column.key,
                      header: t(column.header),
                      width: column.width ? pixel(column.width) : proportional(1, { minWidth: 68 }),
                      renderCell: (cells) => (
                        <Text type="body" maxLines={1}>
                          {cells[column.key] ?? ""}
                        </Text>
                      ),
                    }));
                    return (
                      <Card key={table.title}>
                        <VStack gap={3}>
                          <HStack hAlign="between" vAlign="center">
                            <Heading level={4} accessibilityLevel={2}>{t(table.title)}</Heading>
                            <Link href={table.href} type="supporting">{t(table.label)}</Link>
                          </HStack>
                          {data.length === 0 ? (
                            <EmptyState isCompact headingLevel={3} title={t(table.empty ?? "Nothing here yet")} />
                          ) : (
                            <Table<Cells> data={data} columns={columns} idKey="id" density="compact" dividers="grid" hasHover />
                          )}
                        </VStack>
                      </Card>
                    );
                  })}
                </Grid>
              )}
            </VStack>
          </LayoutContent>
        }
      />
    );
  };
}

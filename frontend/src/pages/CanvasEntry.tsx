import { Banner } from "@astryxdesign/core/Banner";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Layout, LayoutContent, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { lazy, Suspense, useMemo } from "react";
import { useRead } from "../host";
import { t } from "../i18n";
import { useRecordHref } from "../recordRoutes";
import type { FlowEdge, FlowNode } from "./FlowCanvas";
import { PageTitle, useGutter } from "./frame";

const FlowCanvas = lazy(() => import("./FlowCanvas"));

export type Graph = { nodes: FlowNode[]; edges: FlowEdge[] };

export type CanvasDefinition<Answer> = {
  title: string;
  about: string;
  read: string;
  graph: (answer: Answer, recordHref: (type: string, id?: string) => string) => Graph;
};

export function canvasPage<Answer>(definition: CanvasDefinition<Answer>) {
  return function CanvasEntry() {
    const gutter = useGutter();
    const answer = useRead<Answer>(definition.read);
    const recordHref = useRecordHref();
    const graph = useMemo(() => (answer.status === "ready" ? definition.graph(answer.data, recordHref) : undefined), [answer, recordHref]);
    return (
      <Layout
        height="fill"
        content={
          <LayoutContent role="main" padding={0}>
            <VStack gap={4} padding={gutter} paddingBlockStart={3} height="100%">
              <PageTitle title={t(definition.title)}>
                <Text type="supporting" color="secondary">{t(definition.about)}</Text>
              </PageTitle>
              <StackItem size="fill">
                {answer.status === "loading" && <Skeleton height={420} />}
                {(answer.status === "error" || answer.status === "refused") && <Banner status="error" title={t("The graph could not be read")} description={answer.reason} />}
                {graph && graph.nodes.length === 0 && <EmptyState headingLevel={2} title={t("Nothing here yet")} description={t(definition.about)} />}
                {graph && graph.nodes.length > 0 && (
                  <Suspense fallback={<Skeleton height={420} />}>
                    <FlowCanvas label={t(definition.title)} nodes={graph.nodes} edges={graph.edges} />
                  </Suspense>
                )}
              </StackItem>
            </VStack>
          </LayoutContent>
        }
      />
    );
  };
}

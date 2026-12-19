import { Banner } from "@astryxdesign/core/Banner";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { useState } from "react";
import { type Api, type KnowledgeIndexStatusView, useRead } from "../host";
import { t } from "../i18n";
import { usePath } from "../router";
import { useGutter } from "./frame";
import { listPage } from "./ListEntry";
import { recordList } from "./RecordList";

const KnowledgeDocumentsList = recordList({
  type: "knowledge.document",
  title: "Knowledge documents",
  about: "Authoritative enterprise documents indexed for retrieval-augmented generation (RAG) and scoped by application visibility.",
});

const PassageSearchList = listPage<Api.Passage[], Api.Passage>({
  title: "Knowledge",
  about: "Search the documents agents can read: each result is a passage, the closest matches first.",
  read: "/v1/knowledge",
  query: "q",
  rows: (answer) => answer,
  id: (passage) => `${passage.document}#${passage.chunk}`,
  columns: [
    { key: "text", header: "Passage", text: (passage) => passage.text },
    { key: "title", header: "Document", width: 220, text: (passage) => passage.title },
    { key: "score", header: "Score", width: 100, kind: "number", text: (passage) => passage.score.toFixed(2), value: (passage) => passage.score },
  ],
});

export function KnowledgeAndIndexPage() {
  const [tab, setTab] = useState<"documents" | "search">("documents");
  const gutter = useGutter();
  if (usePath().split("/")[3]) return <KnowledgeDocumentsList />;
  const indexStatus = useRead<KnowledgeIndexStatusView>("/v1/ai/knowledge-index");

  return (
    <VStack height="100%" gap={0}>
      <VStack paddingInline={gutter} paddingBlockStart={3} gap={2}>
        <HStack gap={2} vAlign="center" wrap="wrap">
          <SegmentedControl size="sm" label={t("Surface")} value={tab} onChange={(next) => setTab(next as "documents" | "search")}>
            <SegmentedControlItem value="documents" label={t("Documents")} />
            <SegmentedControlItem value="search" label={t("Semantic passage retrieval")} />
          </SegmentedControl>
          <StackItem size="fill" />
          {indexStatus.status === "ready" && (
            <HStack gap={2} vAlign="center">
              <Token
                label={indexStatus.data.ready ? t("Vector index ready") : t("Lexical / preparing")}
                color={indexStatus.data.ready ? "green" : "blue"}
                size="sm"
              />
              <Text type="supporting" color="secondary">
                {`${indexStatus.data.completed ?? 0} / ${indexStatus.data.total ?? 0} ${t("Indexed")}`}
              </Text>
            </HStack>
          )}
        </HStack>
        {indexStatus.status === "ready" && indexStatus.data.problem && (
          <Banner status="warning" title={t("Knowledge index status")} description={indexStatus.data.problem} />
        )}
      </VStack>
      <StackItem size="fill">
        {tab === "documents" ? <KnowledgeDocumentsList /> : <PassageSearchList />}
      </StackItem>
    </VStack>
  );
}

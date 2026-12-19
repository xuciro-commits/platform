import { Banner } from "@astryxdesign/core/Banner";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, LayoutHeader, LayoutPanel, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Heading, Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { useState } from "react";
import { type TranscriptRecord, useRead } from "../host";
import { dateText, t } from "../i18n";
import { CallTranscriptCard, parseCallIntelligence } from "./CallTranscriptCard";
import { PageTitle, useGutter } from "./frame";

export function AiTranscriptsPage() {
  const gutter = useGutter();
  const transcripts = useRead<TranscriptRecord[]>("/v1/transcripts");
  const [selectedIdx, setSelectedIdx] = useState(0);

  const rows = transcripts.status === "ready" ? transcripts.data : [];
  const active = rows[selectedIdx] ?? rows[0];
  const rawAnswerText = typeof active?.answer === "string" ? active.answer : JSON.stringify(active?.answer ?? {}, null, 2);
  const parsedIntelligence = active ? parseCallIntelligence(rawAnswerText) : null;

  return (
    <Layout
      height="fill"
      header={
        <LayoutHeader padding={gutter} hasDivider>
          <PageTitle title={t("AI transcripts")}>
            <Text type="body" color="secondary">
              {t("Inspect retained AI gateway prompt/response transcripts, voice call summaries and conversation intelligence cards.")}
            </Text>
          </PageTitle>
        </LayoutHeader>
      }
      start={
        rows.length > 0 ? (
          <LayoutPanel width={320} hasDivider padding={3}>
            <List density="compact" aria-label={t("AI transcripts")}>
              {rows.map((item, idx) => (
                <ListItem
                  key={`${item.at}-${idx}`}
                  label={item.model || t("Model call")}
                  description={`${item.member} · ${dateText(item.at)}`}
                  isSelected={idx === selectedIdx}
                  onClick={() => setSelectedIdx(idx)}
                />
              ))}
            </List>
          </LayoutPanel>
        ) : undefined
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {transcripts.status === "loading" && <Skeleton height={180} />}
          {transcripts.status === "error" && (
            <Banner status="error" title={t("This list could not be loaded")} description={transcripts.reason} />
          )}
          {transcripts.status === "ready" && rows.length === 0 && (
            <EmptyState
              headingLevel={2}
              title={t("No transcripts retained")}
              description={t("Model calls, agent runs and voice transcriptions appear here according to workspace retention settings.")}
            />
          )}
          {active && (
            <VStack gap={4}>
              <Card padding={4}>
                <VStack gap={3}>
                  <HStack justify="between" vAlign="center" wrap="wrap">
                    <Heading level={3}>{active.model}</Heading>
                    <HStack gap={2}>
                      <Token label={active.member} color="blue" size="sm" />
                      {active.outcome && <Token label={t(active.outcome)} color={active.outcome === "ok" ? "green" : "orange"} size="sm" />}
                    </HStack>
                  </HStack>
                  {parsedIntelligence && <CallTranscriptCard parsed={parsedIntelligence} agentId={active.member} agentName={active.member} />}
                  <CodeBlock
                    code={JSON.stringify(active.request ?? {}, null, 2)}
                    language="json"
                    title={t("Model request")}
                    hasCopyButton
                  />
                  <CodeBlock
                    code={rawAnswerText}
                    language="json"
                    title={t("Model answer")}
                    hasCopyButton
                  />
                </VStack>
              </Card>
            </VStack>
          )}
        </LayoutContent>
      }
    />
  );
}

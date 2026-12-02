import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { SemanticValue, StatusValue } from "../semantic";
import { Token } from "@astryxdesign/core/Token";
import { useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import { t } from "../i18n";
import { RelatedRecord } from "./InboxRelatedRecord";

type QuestionValues = {
  action?: string;
  title?: string;
  reason?: string;
  target?: string;
  payload?: string;
  options?: string[];
  optionTitles?: string[];
  recommend?: number;
  state?: string;
  answer?: string;
  outcome?: string;
  caller?: { kind?: string; name?: string; tool?: string; model?: string };
};

function parseParameters(raw: string | undefined, fields: Api.Field[] | undefined): { field: Api.FieldInfo; value: unknown }[] {
  if (!raw || !fields) return [];
  try {
    const parsed = JSON.parse(raw) as Record<string, unknown>;
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return [];
    return fields.flatMap((parameter) => {
      if (!(parameter.name in parsed)) return [];
      const type = parameter.type === "string" ? (parameter.ref ? "reference" : parameter.choices?.length ? "choice" : "text") : parameter.type === "member[]" ? "member" : parameter.type === "string[]" ? "tags" : parameter.type;
      const field = { name: parameter.name, title: parameter.label || parameter.description || parameter.name, type: type as Api.FieldInfo["type"], choices: parameter.choices, ref: parameter.ref, refType: parameter.refType };
      return [{ field, value: parsed[parameter.name] }];
    });
  } catch {
    return [];
  }
}

export function InboxQuestionSection({ questionId }: { questionId: string }) {
  const questionRead = useRead<Api.RecordView>(`/v1/records/work.question/${encodeURIComponent(questionId)}`);
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  if (questionRead.status === "loading" || catalog.status === "loading") {
    return (
      <VStack gap={2}>
        <Skeleton height={24} index={0} />
        <Skeleton height={24} index={1} />
      </VStack>
    );
  }
  if (questionRead.status === "error" || questionRead.status === "refused") {
    return <Banner status="error" title={t("Question could not be loaded")} description={questionRead.reason || t("Reload the page to try again.")} />;
  }
  if (catalog.status !== "ready") return null;

  const values = (questionRead.data.values ?? {}) as QuestionValues;
  const options = values.options ?? ["approve", "reject"];
  const optionTitles = values.optionTitles ?? ["Approve", "Reject"];
  const recommend = typeof values.recommend === "number" && values.recommend >= 0 && values.recommend < options.length ? values.recommend : 0;
  const recommendedTitle = optionTitles[recommend] ?? options[recommend] ?? "";
  const state = values.state ?? "open";
  const targetAction = catalog.data.find((entry) => entry.schema === values.action);
  const answerAction = catalog.data.find((entry) => entry.schema === "work.question.answer");
  const params = parseParameters(values.payload, targetAction?.payload);
  const targetRef = values.target && values.target.includes("/") ? values.target : undefined;
  const callerText = values.caller?.name ? `${values.caller.name}${values.caller.kind ? ` (${values.caller.kind})` : ""}` : values.caller?.kind;

  const stateMeta: Record<string, { color: "orange" | "green" | "red" | "gray"; label: string }> = {
    open: { color: "orange", label: "Open" },
    approved: { color: "green", label: "Approved" },
    answered: { color: "green", label: "Answered" },
    rejected: { color: "red", label: "Rejected" },
    expired: { color: "gray", label: "Expired" },
    refused: { color: "red", label: "Refused when run" },
  };
  const badge = stateMeta[state] ?? { color: "gray" as const, label: state };

  const choose = async (choice: string) => {
    if (!answerAction) return;
    setBusy(true);
    setFailure("");
    try {
      await send(answerAction, questionId, { choice }, (questionRead.data.record as { revision?: number } | undefined)?.revision);
      reread();
      toast({
        body: choice === "approve" ? t("Question approved.") : choice === "reject" ? t("Question rejected.") : t("Question answered."),
      });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <VStack gap={3}>
      {failure && <Banner status="error" title={t("Not done")} description={failure} />}
      <MetadataList>
        {targetRef && (
          <MetadataListItem label={t("Record")}>
            <RelatedRecord reference={targetRef} />
          </MetadataListItem>
        )}
        {callerText && (
          <MetadataListItem label={t("Caller")}>
            <Text type="body">{callerText}</Text>
          </MetadataListItem>
        )}
        {recommendedTitle && (
          <MetadataListItem label={t("Recommended")}>
            <Token size="sm" color="blue" label={t(recommendedTitle)} />
          </MetadataListItem>
        )}
        {state !== "open" && (
          <MetadataListItem label={t("Status")}>
            <StatusValue appearance="pill" tone={badge.color} label={t(badge.label)} />
          </MetadataListItem>
        )}
        {values.answer && (
          <MetadataListItem label={t("Answer")}>
            <Text type="body">{t(optionTitles[options.indexOf(values.answer)] ?? values.answer)}</Text>
          </MetadataListItem>
        )}
        {values.outcome && (
          <MetadataListItem label={t("Outcome")}>
            <Text type="body">{values.outcome}</Text>
          </MetadataListItem>
        )}
        {params.map((param) => (
          <MetadataListItem key={param.field.name} label={param.field.title}>
            <SemanticValue field={param.field} value={param.value} interactive={false} />
          </MetadataListItem>
        ))}
      </MetadataList>
      {state === "open" && answerAction && questionRead.data.actions?.some((action) => action.schema === answerAction.schema && action.allowed) && (
        <HStack gap={2} wrap="wrap">
          {options.map((option, index) => (
            <Button
              key={option}
              label={t(optionTitles[index] ?? option)}
              variant={index === recommend ? "primary" : "secondary"}
              isDisabled={busy}
              isLoading={busy && index === recommend}
              onClick={() => void choose(option)}
            />
          ))}
        </HStack>
      )}
    </VStack>
  );
}

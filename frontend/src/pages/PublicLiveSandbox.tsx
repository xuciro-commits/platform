import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Divider } from "@astryxdesign/core/Divider";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import type { PublicPortalSectionView } from "../host";
import { t } from "../i18n";

const styles = stylex.create({
  lane: {
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-container"],
    backgroundColor: colorVars["--color-background-muted"],
    minWidth: 0,
  },
  tableRowDesktop: {
    display: "grid",
    gridTemplateColumns: "minmax(10rem, 1.15fr) minmax(0, 1.6fr) auto auto minmax(7.5rem, auto)",
    width: "100%",
    alignItems: "center",
  },
  cellEnd: {
    justifySelf: "end",
  },
  minZero: {
    minWidth: 0,
  },
  journalBar: {
    backgroundColor: colorVars["--color-background-muted"],
    borderRadius: radiusVars["--radius-container"],
  },
});

type Receipt = {
  seq: number;
  recordTitle: string;
  fromStage: string;
  toStage: string;
  revision: number;
};

function stageDot(stage: number, total: number): "neutral" | "accent" | "success" {
  if (stage >= total - 1) return "success";
  if (stage > 0) return "accent";
  return "neutral";
}

export function PublicLiveSandbox({ section }: { section: PublicPortalSectionView }) {
  const [mode, setMode] = useState("table");
  const small = useMediaQuery("(max-width: 820px)");
  const { items = [], matrixHeaders: stages = [] } = section;
  const [changes, setChanges] = useState<Record<string, number>>({});
  const [receipts, setReceipts] = useState<Receipt[]>([]);

  const rows = items.map((item, index) => {
    const moved = changes[item.id!] ?? 0;
    return { ...item, moved, stage: (index + moved) % Math.max(stages.length, 1) };
  });
  const [selected, setSelected] = useState(0);
  if (!stages.length || !rows.length) return null;
  const current = rows[selected] ?? rows[0];

  const advance = (row: (typeof rows)[number]) => {
    if (row.stage >= stages.length - 1 || !row.id) return;
    const nextMoved = row.moved + 1;
    const nextRev = 1 + nextMoved;
    setChanges({ ...changes, [row.id]: nextMoved });
    setReceipts((prev) => [
      {
        seq: prev.length + 1,
        recordTitle: row.title,
        fromStage: stages[row.stage],
        toStage: stages[row.stage + 1],
        revision: nextRev,
      },
      ...prev.slice(0, 3),
    ]);
  };

  const resetAll = () => {
    setChanges({});
    setReceipts([]);
  };

  return (
    <Card padding={small ? 4 : 5} width="100%">
      <VStack gap={5} width="100%">
        <HStack gap={3} vAlign="center" wrap="wrap">
          <SegmentedControl label={t("View")} value={mode} onChange={setMode} size="sm">
            <SegmentedControlItem value="table" label={t("Table")} />
            <SegmentedControlItem value="board" label={t("Board")} />
            <SegmentedControlItem value="record" label={t("Record")} />
            {section.code && <SegmentedControlItem value="code" label={t("YAML & MCP")} />}
          </SegmentedControl>
          <StackItem size="fill" />
          <HStack gap={1.5} vAlign="center">
            <StatusDot
              variant="success"
              label={t("{count} accepted outcomes").replace("{count}", String(rows.length + receipts.length))}
            />
            <Text type="supporting" color="secondary" hasTabularNumbers>
              {t("{count} accepted outcomes").replace("{count}", String(rows.length + receipts.length))}
            </Text>
          </HStack>
          {receipts.length > 0 && (
            <Button label={t("Reset")} variant="ghost" size="sm" onClick={resetAll} />
          )}
        </HStack>

        <Divider />

        {mode === "code" ? (
          <CodeBlock
            code={section.code ?? ""}
            language={section.codeLanguage || "yaml"}
            title={section.codeTitle || t("Declarative action & generated MCP tool")}
            isWrapped
            hasCopyButton
            width="100%"
            size="sm"
          />
        ) : mode === "record" ? (
          <VStack gap={4} width="100%">
            <HStack gap={2} vAlign="center" wrap="wrap">
              <HStack gap={1.5} vAlign="center"><StatusDot variant={stageDot(current.stage, stages.length)} label={stages[current.stage]} /><Text type="supporting" weight="semibold">{stages[current.stage]}</Text></HStack>
              <Badge variant="neutral" label={`${t("Revision")} ${1 + current.moved}`} />
              {current.value && <Text type="supporting" weight="semibold">{current.value}</Text>}
            </HStack>
            <Heading level={3} type="display-3" weight="semibold">{current.title}</Heading>
            {current.description && <Text type="body" color="secondary">{current.description}</Text>}
            <HStack gap={2} vAlign="center" wrap="wrap">
              {stages.map((label, idx) => (
                <Badge key={label} variant={idx === current.stage ? "success" : "neutral"} label={`${idx + 1}. ${label}`} />
              ))}
            </HStack>
            <HStack gap={3} vAlign="center" wrap="wrap">
              {current.stage < stages.length - 1 && (
                <Button
                  label={"→ " + stages[current.stage + 1]}
                  size="sm"
                  variant="primary"
                  onClick={() => advance(current)}
                />
              )}
              <Button label={t("Back to list")} size="sm" variant="ghost" onClick={() => setMode("table")} />
            </HStack>
          </VStack>
        ) : mode === "board" ? (
          <Grid columns={small ? 1 : stages.length} gap={4} width="100%">
            {stages.map((label, stage) => {
              const laneRows = rows.filter((r) => r.stage === stage);
              return (
                <VStack key={stage} gap={3} padding={4} xstyle={styles.lane}>
                  <HStack gap={2} vAlign="center">
                    <HStack gap={1.5} vAlign="center"><StatusDot variant={stageDot(stage, stages.length)} label={label} /><Text type="supporting" weight="semibold">{label}</Text></HStack>
                    <StackItem size="fill" />
                    <Badge variant="neutral" label={String(laneRows.length)} />
                  </HStack>
                  <Divider />
                  {laneRows.length === 0 ? (
                    <Text type="supporting" color="secondary">{t("No records in this stage")}</Text>
                  ) : (
                    laneRows.map((row) => {
                      const idx = rows.findIndex((candidate) => candidate.id === row.id);
                      return (
                        <VStack key={row.id} gap={2} width="100%">
                          <HStack gap={2} vAlign="center" wrap="wrap">
                            <Button
                              label={row.title}
                              variant="ghost"
                              size="sm"
                              onClick={() => {
                                setSelected(idx);
                                setMode("record");
                              }}
                            />
                            <StackItem size="fill" />
                            <Text type="supporting" hasTabularNumbers>{t("Revision")} {1 + row.moved}</Text>
                          </HStack>
                          {row.description && (
                            <Text type="supporting" color="secondary" maxLines={2}>{row.description}</Text>
                          )}
                          {row.stage < stages.length - 1 && (
                            <HStack>
                              <Button
                                label={"→ " + stages[row.stage + 1]}
                                size="sm"
                                variant="secondary"
                                onClick={() => advance(row)}
                              />
                            </HStack>
                          )}
                        </VStack>
                      );
                    })
                  )}
                </VStack>
              );
            })}
          </Grid>
        ) : (
          <VStack gap={0} width="100%">
            {rows.map((row, index) => (
              <VStack key={row.id} gap={0} width="100%">
                {index > 0 && <Divider />}
                {small ? (
                  <HStack gap={3} paddingBlock={3} vAlign="center" wrap="wrap">
                    <Button
                      label={row.title}
                      variant="ghost"
                      onClick={() => {
                        setSelected(index);
                        setMode("record");
                      }}
                    />
                    <StackItem size="fill" />
                    <HStack gap={1.5} vAlign="center"><StatusDot variant={stageDot(row.stage, stages.length)} label={stages[row.stage]} /><Text type="supporting">{stages[row.stage]}</Text></HStack>
                    <Text type="supporting" hasTabularNumbers>{t("Revision")} {1 + row.moved}</Text>
                    {row.stage < stages.length - 1 && (
                      <Button
                        label={"→ " + stages[row.stage + 1]}
                        size="sm"
                        variant="secondary"
                        onClick={() => advance(row)}
                      />
                    )}
                  </HStack>
                ) : (
                  <VStack gap={4} paddingBlock={3} xstyle={styles.tableRowDesktop}>
                    <HStack hAlign="start" xstyle={styles.minZero}>
                      <Button
                        label={row.title}
                        variant="ghost"
                        onClick={() => {
                          setSelected(index);
                          setMode("record");
                        }}
                      />
                    </HStack>
                    <VStack xstyle={styles.minZero}>
                      {row.description ? (
                        <Text type="supporting" color="secondary" maxLines={1}>{row.description}</Text>
                      ) : null}
                    </VStack>
                    <HStack gap={1.5} vAlign="center">
                      <StatusDot variant={stageDot(row.stage, stages.length)} label={stages[row.stage]} />
                      <Text type="supporting" weight="medium">{stages[row.stage]}</Text>
                    </HStack>
                    <Badge variant="neutral" label={`${t("Revision")} ${1 + row.moved}`} />
                    <HStack xstyle={styles.cellEnd}>
                      {row.stage < stages.length - 1 ? (
                        <Button
                          label={"→ " + stages[row.stage + 1]}
                          size="sm"
                          variant="secondary"
                          onClick={() => advance(row)}
                        />
                      ) : (
                        <Badge variant="success" label={stages[row.stage]} />
                      )}
                    </HStack>
                  </VStack>
                )}
              </VStack>
            ))}
          </VStack>
        )}

        <VStack gap={2} padding={4} xstyle={styles.journalBar} width="100%">
          <HStack gap={2} vAlign="center" wrap="wrap">
            <Text type="supporting" weight="bold">{t("Single-lane accepted outcome journal")}</Text>
            <StackItem size="fill" />
            <Text type="supporting" color="secondary">{t("Every transition validates expected revision, RBAC, and domain guards")}</Text>
          </HStack>
          {receipts.length === 0 ? (
            <Text type="supporting" color="secondary">
              {t("Trigger a stage transition above to inspect the sealed journal receipt.")}
            </Text>
          ) : (
            receipts.map((entry) => (
              <HStack key={entry.seq} gap={2} vAlign="center" wrap="wrap">
                <Badge variant="success" label={`#${entry.seq}`} />
                <Text type="supporting" weight="semibold">{entry.recordTitle}</Text>
                <Text type="supporting">{`${entry.fromStage} → ${entry.toStage}`}</Text>
                <StackItem size="fill" />
                <Text type="supporting" color="secondary" hasTabularNumbers>{`chg-${100 + entry.seq} · v${entry.revision}`}</Text>
              </HStack>
            ))
          )}
        </VStack>
      </VStack>
    </Card>
  );
}

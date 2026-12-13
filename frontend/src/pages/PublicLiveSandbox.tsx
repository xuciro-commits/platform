import { Button } from "@astryxdesign/core/Button";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Grid } from "@astryxdesign/core/Grid";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Text } from "@astryxdesign/core/Text";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { useState } from "react";
import type { PublicPortalSectionView } from "../host";
import { t } from "../i18n";

export function PublicLiveSandbox({ section }: { section: PublicPortalSectionView }) {
  const [mode, setMode] = useState("table");
  const small = useMediaQuery("(max-width: 760px)");
  const { items = [], matrixHeaders: stages = [] } = section;
  const [changes, setChanges] = useState<Record<string, number>>({});
  const rows = items.map((item, index) => {
    const moved = changes[item.id!] ?? 0;
    return { ...item, moved, stage: (index + moved) % stages.length };
  });
  const [selected, setSelected] = useState(0);
  if (!stages.length || !rows.length) return null;
  const current = rows[selected] ?? rows[0];
  return (
    <VStack gap={5} width="100%">
      <SegmentedControl label={t("View")} value={mode} onChange={setMode} size="sm">
        <SegmentedControlItem value="table" label={t("Table")} />
        <SegmentedControlItem value="board" label={t("Board")} />
        <SegmentedControlItem value="record" label={t("Record")} />
        {section.code && <SegmentedControlItem value="code" label={t("YAML & MCP")} />}
      </SegmentedControl>
      {mode === "code" ? <CodeBlock code={section.code ?? ""} language={section.codeLanguage} isWrapped /> :
        mode === "record" ? (
          <VStack gap={3}>
            <Text type="large" weight="semibold">{current.title}</Text>
            <Text type="body">{current.description}</Text>
            <Text type="supporting">{stages[current.stage]}</Text>
          </VStack>
        ) : (
          <Grid columns={mode === "board" && !small ? stages.length : 1} gap={4} width="100%">
            {(mode === "board" ? stages : [""]).map((label, stage) => (
              <VStack gap={3} key={stage}>
                {label && <Text type="body" weight="semibold">{label}</Text>}
                {rows.map((row, index) => mode === "board" && row.stage !== stage ? null : (
                  <HStack key={row.id} gap={3} vAlign="center" wrap="wrap">
                    <Button label={row.title} variant="ghost" onClick={() => { setSelected(index); setMode("record"); }} />
                    {mode === "table" && <Text type="body">{stages[row.stage]}</Text>}
                    <Text type="supporting">{t("Revision")} {1 + row.moved}</Text>
                    {row.stage < stages.length - 1 && <Button label={"→ " + stages[row.stage + 1]} size="sm" variant="secondary"
                      onClick={() => setChanges({ ...changes, [row.id!]: row.moved + 1 })} />}
                  </HStack>
                ))}
              </VStack>
            ))}
          </Grid>
        )}
    </VStack>
  );
}

import { Button } from "@astryxdesign/core/Button";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import * as stylex from "@stylexjs/stylex";
import { useMemo } from "react";
import { t } from "../../i18n";
import { plain } from "../values";
import { type Surface, type Row, type Field } from "./data";
import { useWindowed } from "./Pager";

type Item = { row: Row; depth: number; context?: string };

function outline(rows: Row[], field: Field) {
  const byId = new Set(rows.map(row => String(row.id)));
  const children = new Map<string, Row[]>();
  for (const row of rows) {
    const parent = String(plain(row[field.name]) ?? "");
    const siblings = children.get(parent) ?? [];
    siblings.push(row);
    children.set(parent, siblings);
  }
  const ordered: Item[] = [];
  const seen = new Set<string>();
  function visit(root: Item) {
    const pending = [root];
    while (pending.length) {
      const item = pending.pop()!;
      const id = String(item.row.id);
      if (seen.has(id)) continue;
      seen.add(id);
      ordered.push(item);
      for (const child of (children.get(id) ?? []).slice().reverse()) {
        pending.push({ row: child, depth: item.depth + 1, context: item.context });
      }
    }
  }
  for (const [parent, childrenOfParent] of children) {
    if (byId.has(parent)) continue;
    for (const row of childrenOfParent) visit({ row, depth: 0, context: parent ? t("Parent not in visible records") : undefined });
  }
  for (const row of rows) {
    if (!seen.has(String(row.id))) visit({ row, depth: 0, context: t("Circular relationship") });
  }
  return ordered;
}

const styles = stylex.create({ indent: (depth: number) => ({ paddingInlineStart: Math.min(7, depth) * 16 }) });

export function Hierarchy({ parent, rows, described, activeId, onSelect }: Surface & { parent: Field }) {
  const ordered = useMemo(() => outline(rows, parent), [rows, parent]);
  const { visible, pager } = useWindowed(ordered, 20, t("Records"));
  return (
    <VStack gap={0.5}>
      {visible.map(({ row, depth, context }) => {
        const id = String(row.id);
        return (
          <HStack key={id} vAlign="center" gap={2} wrap="wrap" xstyle={styles.indent(depth)}>
            <Button size="sm" variant={id === activeId ? "secondary" : "ghost"}
              label={described.name(row, id)} onClick={() => onSelect(id)} />
            {context && <Text type="supporting" color="secondary">{context}</Text>}
          </HStack>
        );
      })}
      {pager}
    </VStack>
  );
}

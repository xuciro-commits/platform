import { Card } from "@astryxdesign/core/Card";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import * as stylex from "@stylexjs/stylex";
import { useMemo } from "react";
import type { Api } from "../host";
import { currentCurrency, t } from "../i18n";
import { isPercentField, MoneyValue, NumberValue, PercentValue } from "../semantic";
import type { Described, Values } from "./describe";

const NUMERIC_TYPES = new Set(["integer", "decimal", "float", "money"]);
const PROGRESS_NAME_RE = /(?:^|_)(?:progress|completion|complete_pct|fulfill_pct|checklistprogress)(?:$|_)/i;

const styles = stylex.create({
  tile: {
    minWidth: 168,
    flexBasis: 180,
    flexGrow: 1,
  },
});

function isRollupMetric(field: Api.FieldInfo): boolean {
  if (!field.readOnly) return false;
  if (!NUMERIC_TYPES.has(field.type) && field.dimension !== "percent") return false;
  if (field.provenance === "live" || field.provenance === "formula") return true;
  return isPercentField(field) || PROGRESS_NAME_RE.test(field.name);
}

export function RecordMetricStrip({
  described,
  values,
  restricted,
}: {
  described: Described;
  values: Values;
  restricted: ReadonlySet<string>;
}) {
  const metrics = useMemo(
    () =>
      described.entity.fields
        .filter((field) => !restricted.has(field.name) && isRollupMetric(field))
        .filter((field) => values[field.name] !== undefined && values[field.name] !== null && values[field.name] !== "")
        .slice(0, 4),
    [described.entity.fields, restricted, values],
  );

  const hasProgress = metrics.some(
    (field) => isPercentField(field) || PROGRESS_NAME_RE.test(field.name),
  );
  if (metrics.length < 2 && !hasProgress) return null;

  const fallbackCurrency = String(values.currency || currentCurrency() || "");

  return (
    <HStack gap={3} wrap="wrap" vAlign="stretch">
      {metrics.map((field) => {
        const raw = values[field.name];
        const percent = isPercentField(field) || PROGRESS_NAME_RE.test(field.name);
        return (
          <StackItem key={field.name} xstyle={styles.tile}>
            <Card padding={3}>
              <VStack gap={1.5}>
                <Text type="supporting" color="secondary" maxLines={1}>
                  {t(field.title)}
                </Text>
                {percent ? (
                  <PercentValue value={raw} size="md" bar wideBar />
                ) : field.type === "money" ? (
                  <MoneyValue value={raw} currency={fallbackCurrency} size="lg" weight="semibold" />
                ) : (
                  <NumberValue value={raw} size="lg" weight="semibold" />
                )}
              </VStack>
            </Card>
          </StackItem>
        );
      })}
    </HStack>
  );
}

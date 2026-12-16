import { Button } from "@astryxdesign/core/Button";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { fontWeightVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import { type Api, reasonOf, request, reread } from "../../host";
import { t } from "../../i18n";
import { SemanticValue } from "../../semantic";
import type { Described } from "../describe";
import { enterable } from "../fieldRules";
import { PropertyField } from "../PropertyField";
import { EditorConflict, useEditor } from "../RecordFields";
import type { Line } from "../recordLinesModel";

const styles = stylex.create({
  trigger: {
    fontWeight: fontWeightVars["--font-weight-normal"],
    justifyContent: "flex-end",
  },
});

type ValueProps = { child: Described; owner: string; field: Api.FieldInfo; row: Line };

export function LineMetric({ child, owner, field, row }: ValueProps) {
  const [editing, setEditing] = useState<Line>();
  const source = editing ?? row;
  const editor = useEditor(child, source.id, source, source.revision);
  const [problem, setProblem] = useState("");
  const parameter = !field.readOnly ? child.edit?.payload.find((p) => p.name === field.name && enterable(p)) : undefined;
  const label = t("Edit") + " " + t(field.title);

  const start = async () => {
    setProblem("");
    try {
      const view = await request<Api.RecordView>("/v1/records/" + encodeURIComponent(child.type) + "/" + encodeURIComponent(row.id));
      const current = view.record as Line;
      const permission = view.actions?.find((a) => a.schema === child.edit?.schema);
      if (!permission?.allowed || current.archived || view.restricted?.includes(field.name)) {
        setProblem(permission?.reason || t("Read-only"));
      } else if (current.id !== row.id || current.revision !== row.revision || current[owner] !== row[owner]) {
        setProblem(t("This row changed. Check the refreshed values and try again."));
        reread();
      } else {
        setEditing(row);
      }
    } catch (err) {
      setProblem(reasonOf(err));
    }
  };

  return (
    <VStack gap={1}>
      <EditorConflict editor={editor} described={child} />
      {editing && parameter ? (
        <PropertyField
          field={field}
          parameter={parameter}
          described={child.entity}
          labelHidden
          open
          align="end"
          form={editor.values}
          value={editor.values[field.name]}
          status={editor.status[field.name]}
          saving={editor.saving.has(field.name)}
          onChange={(value) => editor.change(parameter, value)}
          onCommit={() => editor.commit(field.name)}
          onClose={() => setEditing(undefined)}
        />
      ) : parameter ? (
        <HStack hAlign="end" vAlign="center">
          <Button variant="ghost" size="sm" label={label} xstyle={styles.trigger} clickAction={start}>
            <SemanticValue field={field} value={row[field.name]} align="end" size="md" surface="cell" interactive={false} />
          </Button>
        </HStack>
      ) : (
        <HStack hAlign="end" vAlign="center">
          <SemanticValue field={field} value={row[field.name]} align="end" size="md" surface="cell" />
        </HStack>
      )}
      {problem && (
        <Text type="supporting" color="secondary" role="alert">
          {problem}
        </Text>
      )}
    </VStack>
  );
}

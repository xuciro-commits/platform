import type { TablePlugin } from "@astryxdesign/core/Table";
import { colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { t } from "../i18n";
import { navigate } from "../router";
import { type Cells, idKey } from "./ListDetail";
import type { ListColumn } from "./listShape";
import { motionStyles } from "./motion";
import { picks } from "./PropertyField";

const styles = stylex.create({
  clickable: { cursor: "pointer" },
  quietRow: { cursor: "default" },
  activeRow: {
    backgroundColor: "var(--_accent-soft)",
    "--table-row-overlay": "var(--_accent-soft)",
    "--table-sticky-background": colorVars["--color-accent-muted"],
    boxShadow: "inset 2px 0 0 var(--color-accent)",
  },
  identityCell: {
    cursor: "pointer",
  },
  editableCell: {
    backgroundColor: { default: "transparent", ":hover": colorVars["--color-overlay-hover"] },
    outlineWidth: { default: 0, ":hover": 1 },
    outlineStyle: "solid",
    outlineColor: { default: "transparent", ":hover": colorVars["--color-border-emphasized"] },
    outlineOffset: -1,
  },
  pickerCursor: { cursor: "pointer" },
  textCursor: { cursor: "text" },
  editingCell: {
    backgroundColor: colorVars["--color-background-surface"],
    outlineWidth: 2,
    outlineStyle: "solid",
    outlineColor: colorVars["--color-accent"],
    outlineOffset: -2,
  },
});

type EditingCell = { id: string; key: string } | null;

export function buildListTablePlugins<Row>({
  orderedColumns,
  shown,
  rowOf,
  hasPeek,
  active,
  setActive,
  editing,
  setEditing,
  canEditSmartCell,
  grouped,
  isHeader,
}: {
  orderedColumns: ListColumn<Row>[];
  shown: Cells[];
  rowOf: ReadonlyMap<string, Row>;
  hasPeek: boolean;
  active: string | null;
  setActive: (id: string | null) => void;
  editing: EditingCell;
  setEditing: (next: EditingCell) => void;
  canEditSmartCell?: (row: Record<string, unknown>, key: string) => boolean;
  grouped: boolean;
  isHeader: (cells: Cells) => boolean;
}) {
  const firstKey = orderedColumns[0]?.key ?? "";
  const byKey = new Map(orderedColumns.map((column) => [column.key, column]));

  const canEditCellAt = (id: string, column?: ListColumn<Row>) => {
    if (!column?.edit) return false;
    const row = rowOf.get(id);
    if (!row) return false;
    return canEditSmartCell ? canEditSmartCell(row as Record<string, unknown>, column.key) : true;
  };

  const openRow = (cells: Cells) => {
    const id = cells[idKey];
    if (hasPeek) {
      setActive(id);
      return;
    }
    if (cells.__href) void navigate(cells.__href);
  };

  const activation: TablePlugin<Cells> = {
    transformBodyRow: (props, cells) => {
      if (grouped && isHeader(cells)) return props;
      const id = cells[idKey];
      const open = hasPeek && id === active;
      const interactive = hasPeek || Boolean(cells.__href);
      return {
        ...props,
        htmlProps: {
          ...props.htmlProps,
          tabIndex: interactive ? 0 : undefined,
          "aria-current": open ? true : undefined,
          onClick: (event) => {
            if (!(event.target instanceof Element) || !event.currentTarget.contains(event.target) || event.target.closest("input, button, a, select, textarea, [role=menuitem], [role=combobox], [role=switch]")) return;
            openRow(cells);
          },
          onKeyDown: (event) => {
            if (!interactive || event.target !== event.currentTarget) return;
            if (event.key === "Enter" || event.key === " ") {
              event.preventDefault();
              openRow(cells);
            }
          },
        },
        xstyle: open
          ? [...props.xstyle, styles.clickable, motionStyles.pressableRow, styles.activeRow]
          : interactive
            ? [...props.xstyle, styles.clickable, motionStyles.pressableRow]
            : [...props.xstyle, styles.quietRow],
      };
    },
  };

  const frame: TablePlugin<Cells> = {
    transformBodyCell: (props, tableCol, cells) => {
      if (grouped && isHeader(cells)) return props;
      const id = cells[idKey];
      const column = byKey.get(tableCol.key);
      if (!column) return props;
      const isEditing = editing?.id === id && editing.key === column.key;
      if (isEditing) {
        return {
          ...props,
          htmlProps: {
            ...props.htmlProps,
            onClick: (event) => event.stopPropagation(),
            onDoubleClick: (event) => event.stopPropagation(),
          },
          xstyle: [...props.xstyle, styles.editingCell],
        };
      }
      const editable = canEditCellAt(id, column);
      if (column.key === firstKey) {
        const interactive = hasPeek || Boolean(cells.__href);
        const title = editable
          ? interactive
            ? t("Click to view details · Double-click to edit")
            : t("Double-click to edit")
          : hasPeek
            ? t("Click to view details")
            : undefined;
        return {
          ...props,
          htmlProps: {
            ...props.htmlProps,
            title,
            onClick: interactive
              ? (event) => {
                  if (event.target instanceof Element && event.target.closest("a, button, input, textarea, select")) return;
                  event.stopPropagation();
                  openRow(cells);
                }
              : props.htmlProps.onClick,
            onDoubleClick: editable
              ? (event) => {
                  event.stopPropagation();
                  setEditing({ id, key: column.key });
                }
              : props.htmlProps.onDoubleClick,
          },
          xstyle: interactive ? [...props.xstyle, styles.identityCell] : props.xstyle,
        };
      }
      if (!editable || !column.edit) return props;
      const fieldInfo = column.edit.described?.fields.find((candidate) => candidate.name === column.edit!.parameter.name);
      const isPicker = Boolean(column.boolean || picks(column.edit.parameter, fieldInfo));
      return {
        ...props,
        htmlProps: {
          ...props.htmlProps,
          title: t("Click to edit"),
          onClick: (event) => {
            if (event.target instanceof Element && event.target.closest("a[href]")) return;
            event.stopPropagation();
            setEditing({ id, key: column.key });
          },
          onDoubleClick: (event) => {
            event.stopPropagation();
            setEditing({ id, key: column.key });
          },
        },
        xstyle: [...props.xstyle, styles.editableCell, isPicker ? styles.pickerCursor : styles.textCursor],
      };
    },
  };

  const advanceCell = (rowId: string, key: string, shift: boolean) => {
    const rowIds = shown.map((cells) => cells[idKey]);
    const rowIdx = rowIds.indexOf(rowId);
    if (rowIdx < 0) return;
    const step = shift ? -1 : 1;
    const editableForRow = (targetRowId: string) =>
      orderedColumns.slice(1).filter((col) => canEditCellAt(targetRowId, col)).map((col) => col.key);
    const currentEditable = editableForRow(rowId);
    const colIdx = currentEditable.indexOf(key);
    const nextCol = colIdx < 0 ? (shift ? currentEditable.length - 1 : 0) : colIdx + step;
    if (nextCol >= 0 && nextCol < currentEditable.length) {
      setEditing({ id: rowId, key: currentEditable[nextCol] });
      return;
    }
    for (let r = rowIdx + step; r >= 0 && r < rowIds.length; r += step) {
      const targetId = rowIds[r];
      const keys = editableForRow(targetId);
      if (keys.length > 0) {
        setEditing({ id: targetId, key: shift ? keys[keys.length - 1] : keys[0] });
        return;
      }
    }
    setEditing(null);
  };

  return { canEditCellAt, activation, frame, advanceCell };
}

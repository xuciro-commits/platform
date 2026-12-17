import { Grid } from "@astryxdesign/core/Grid";
import { VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { borderVars, colorVars, fontWeightVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useMemo } from "react";
import { dateText, t, useFormatConfig } from "../../i18n";
import { BoardView, InteractiveCard } from "../BoardView";
import { dotOf } from "../ListDetail";
import { boardCard } from "../listModel";
import type { Dot } from "../Transitions";
import { plain } from "../values";
import { buckets, type BlockProps, type Field, type Row } from "./data";
import { selected } from "./focus";
import { useWindowed } from "./Pager";

const styles = stylex.create({
  agendaBox: {
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-container"],
    backgroundColor: colorVars["--color-background-surface"],
  },
  day: {
    borderInlineStartWidth: borderVars["--border-width"],
    borderInlineStartStyle: "solid",
    borderInlineStartColor: colorVars["--color-border"],
    minWidth: 0,
  },
  laneHeader: { fontWeight: fontWeightVars["--font-weight-medium"] },
});

function cardProjector({ projection, described, operable }: BlockProps, fields: Field[]) {
  const display = described.entity.display;
  const details = fields.flatMap((f) => projection.columns.find((c) => c.key === f.name && c.key !== display) ?? []);
  const metadata = [...details.filter((c) => c.kind === "member"), ...projection.columns.filter((c) => c.key === "changed")];
  return (row: Row, column: string) => {
    const id = String(row.id);
    const cells = projection.cells.get(id)!;
    const card = boardCard(cells, cells[display] || described.name(row, id), details, metadata, column);
    return operable && projection.actions ? { ...card, actions: projection.actions(row) } : card;
  };
}

function Entry({ surface, row, fields }: { surface: BlockProps; row: Row; fields: Field[] }) {
  const card = cardProjector(surface, fields)(row, "");
  return <InteractiveCard card={card} selected={card.id === surface.activeId} onSelect={surface.onSelect} />;
}

export function Cards(props: BlockProps) {
  const { visible, pager } = useWindowed(props.rows, 12, t("Records"), JSON.stringify(props.filters));
  return (
    <VStack gap={2}>
      <Grid columns={{ minWidth: 232, max: 3 }} gap={2}>
        {visible.map((row) => (
          <Entry key={String(row.id)} surface={props} row={row} fields={props.fields} />
        ))}
      </Grid>
      {pager}
    </VStack>
  );
}

export function FlowBoard(props: BlockProps) {
  const [field, ...details] = props.fields;
  const baseline = buckets({ ...props, rows: props.universe }, field);
  const shown = new Set(props.rows);
  const groups = props.rows === props.universe || (!props.projection.compact && baseline.length <= 4) ? baseline : buckets(props, field);
  const rank =
    props.described.lifecycle?.field === field.name
      ? props.described.lifecycle.states.map((s) => JSON.stringify(s.name))
      : field.choices?.map((c) => JSON.stringify(c)) ?? props.options[field.name]?.map((option) => JSON.stringify(option.value));
  if (rank?.length) {
    const order = new Map(rank.map((key, index) => [key, index]));
    groups.sort((a, b) => (order.get(a.key) ?? rank.length) - (order.get(b.key) ?? rank.length) || a.label.localeCompare(b.label));
  }
  const { visible, pager } = useWindowed(groups, 8, t("Groups"), JSON.stringify(props.filters));
  const { projection } = props;
  const columns = visible.map((group) => {
    const { key, label, rows } = group;
    const enabled = rows.some((row) => shown.has(row));
    const active = selected(props.filters, [group]);
    return {
      key,
      label,
      dot: projection.cells.get(String(rows[0].id))?.[dotOf(field.name)] as Dot | undefined,
      control: (
        <ToggleButton
          size="sm"
          label={t(field.title) + " · " + label}
          isPressed={active}
          isDisabled={!enabled}
          xstyle={!active ? styles.laneHeader : undefined}
          onPressedChange={() => props.drill([group])}
        >
          {label}
        </ToggleButton>
      ),
    };
  });
  const card = cardProjector(props, details);
  const cards = visible.flatMap((group) => group.rows.filter((row) => shown.has(row)).map((row) => card(row, group.key)));
  const total = details.some((f) => f.name === projection.total?.key && f.type === "money") ? projection.total?.label : undefined;
  return (
    <VStack gap={2}>
      <BoardView
        embedded
        solo={props.solo}
        columns={columns}
        cards={cards}
        total={total}
        partial={projection.partial}
        onSelect={props.onSelect}
        selectedId={props.activeId}
      />
      {pager}
    </VStack>
  );
}

export function Agenda(props: BlockProps) {
  const [field, ...details] = props.fields;
  const { locale, zone } = useFormatConfig();
  const days = useMemo(() => {
    const dateInZone = new Intl.DateTimeFormat("en", { year: "numeric", month: "2-digit", day: "2-digit", timeZone: zone || undefined });
    const groups = new Map<string, Row[]>();
    for (const row of props.rows) {
      const raw = String(plain(row[field.name]) ?? "");
      const parsed = new Date(raw);
      let key = "";
      if (Number.isFinite(parsed.valueOf())) {
        if (field.type === "date") key = raw.slice(0, 10);
        else {
          const parts = Object.fromEntries(dateInZone.formatToParts(parsed).map(({ type, value }) => [type, value]));
          key = [parts.year, parts.month, parts.day].join("-");
        }
      }
      const list = groups.get(key) ?? [];
      list.push(row);
      groups.set(key, list);
    }
    return [...groups].sort(([a], [b]) => (a || "\uffff").localeCompare(b || "\uffff")).flatMap(([key, rows]) => {
      const label = key ? dateText(new Date(key + "T12:00:00"), { weekday: "short", month: "short", day: "numeric", year: "numeric" }) : t("Not set");
      if (key && field.type === "datetime") rows.sort((a, b) => Date.parse(String(plain(a[field.name]))) - Date.parse(String(plain(b[field.name]))));
      return rows.map((row) => ({ key, row, date: label, count: rows.length }));
    });
  }, [field, props.rows, locale, zone]);
  const { visible, pager } = useWindowed(days, 12, t("Records"), JSON.stringify(props.filters));
  return (
    <VStack gap={2} padding={3} xstyle={styles.agendaBox}>
      {visible.map((item, i) => (
        <VStack gap={1} key={String(item.row.id)} paddingInlineStart={3} xstyle={styles.day}>
          {visible[i - 1]?.key !== item.key && (
            <Text type="supporting" color="secondary" weight="medium">
              {item.date} · {item.count}
            </Text>
          )}
          <Entry surface={props} row={item.row} fields={details} />
        </VStack>
      ))}
      {pager}
    </VStack>
  );
}

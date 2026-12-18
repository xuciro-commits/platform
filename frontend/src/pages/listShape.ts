import type { ReactNode } from "react";
import type { Api } from "../host";
import type { DeadlineUrgency } from "../semantic";
import type { CellEdit } from "./PropertyField";
import type { Dot } from "./Transitions";
import type { Described } from "./describe";
import type { Options } from "./options";

export type ListColumnKind =
  | "string"
  | "enum"
  | "number"
  | "money"
  | "percent"
  | "quantity"
  | "date"
  | "time"
  | "code"
  | "member"
  | "person"
  | "email"
  | "phone"
  | "url"
  | "tags"
  | "attachment";

export type ListColumn<Row> = {
  key: string;
  header: string;
  width?: number;
  flex?: number;
  text: (row: Row) => string;
  kind?: ListColumnKind;
  choices?: string[];
  options?: { value: string; label: string }[];
  boolean?: boolean;
  integer?: boolean;
  dot?: (row: Row) => Dot | undefined;
  tone?: (row: Row) => string | undefined;
  urgency?: (row: Row) => DeadlineUrgency | undefined;
  value?: (row: Row) => unknown;
  raw?: (row: Row) => unknown;
  memberId?: (row: Row) => string | undefined;
  hiddenByDefault?: boolean;
  chip?: boolean;
  reference?: (row: Row) => { type: string; id: string } | undefined;
  href?: (row: Row) => string | undefined;
  edit?: CellEdit<Row>;
};

export type DisplayColumn = Pick<ListColumn<unknown>, "key" | "header" | "kind" | "width" | "flex" | "boolean" | "integer">;

type Done = Promise<unknown>;
export type ListGroup<Row> = { key: string; label: string; of: (row: Row) => string; order?: string[] };
export type Move = (id: string, to: string) => Done;

export type ListBoard<Row> = {
  key: string;
  lanes: { key: string; label: string; dot?: Dot }[];
  of: (row: Row) => string;
  accepts?: (id: string, to: string) => boolean;
  move?: Move;
  total?: { key: string; label: string; value: (row: Row) => { amount: number; currency?: string; exactMinor?: string } | undefined };
  related?: (row: Row) => string | undefined;
  create?: (lane: string) => void;
};

export type ListCalendar<Row> = {
  fields: { key: string; label: string }[];
  of: (row: Row, field: string) => string;
  accepts?: (id: string) => boolean;
  move?: (id: string, field: string, day: string) => Done;
  create?: (field: string, day: string) => void;
};

export type ListGantt<Row> = {
  fields: { key: string; label: string }[];
  startField: string;
  endField: string;
  startOf: (row: Row) => string;
  endOf: (row: Row) => string;
  afterOf?: (row: Row) => string;
  dotOf?: (row: Row) => Dot | undefined;
  unscheduled: { id: string; title: string; group?: string; dot?: Dot; href: string }[];
  accepts?: (id: string) => boolean;
  move?: (id: string, startField: string, endField: string, start: string, end: string) => Done;
};

export type ListSummary = {
  described: Described;
  listPath: string;
  baseDomain: unknown[][];
  options: Options;
};

export type ListPlan = {
  described: Described;
  observations: Api.ObservationInfo[];
  options: Options;
  refs?: Api.RecordPage["refs"];
  rowActions?: Api.RecordPage["actions"];
};

export type ListCustomView = {
  descriptor: Api.CustomViewDescriptor;
  described: Described;
  observations: Api.ObservationInfo[];
  actions: Api.Action[];
};

export type ListSmartView = {
  described: Described;
  options: Options;
  refs?: Api.RecordPage["refs"];
};

export type ListShape<Answer, Row> = {
  title: string;
  about: string;
  rows: (answer: Answer) => Row[];
  id: (row: Row) => string;
  link?: (row: Row) => string;
  columns: ListColumn<Row>[];
  groups?: ListGroup<Row>[];
  board?: ListBoard<Row>;
  calendar?: ListCalendar<Row>;
  gantt?: ListGantt<Row>;
  summary?: ListSummary;
  plan?: ListPlan;
  custom?: ListCustomView;
  smart?: ListSmartView;
  notices?: string[];
  bulk?: (ids: string[], clear: () => void) => ReactNode;
  detail?: (id: string) => ReactNode;
  peekType?: string;
  displayKey?: string;
  defaultView?: unknown;
  carryView?: boolean;
  page?: { total: number; loaded: number; hasMore: boolean; loading: boolean; loadMore: () => void };
  unfiltered?: number;
  savedViews?: string;
  surfaceKey?: string;
  emptyActions?: ReactNode;
  banner?: ReactNode;
  remote?: "all" | "search";
};

export type Slice = { field: string; key: string; label: string };

export const valueKey = (value: unknown) => JSON.stringify(value ?? null);
export const coverageKey = (value: unknown) =>
  value == null || value === "" || (Array.isArray(value) && !value.length) ? "missing" : "present";

export function selected(filters: Slice[], slices: Slice[]) {
  return slices.every(s => filters.some(f => s.field === f.field && s.key === f.key));
}

export function toggle(filters: Slice[], slices: Slice[]): Slice[] {
  if (!slices.length) return [];
  const other = filters.filter(f => !slices.some(s => s.field === f.field));
  return selected(filters, slices) ? other : other.concat(slices.map(({ field, key, label }) => ({ field, key, label })));
}

export function focusRows<T>(rows: T[], filters: Slice[], valueOf: (row: T, field: string) => unknown) {
  const cache = new Map<string, T[]>();
  return (...axes: string[]) => {
    const included = filters.filter(f => !axes.includes(f.field));
    if (!included.length) return rows;
    const scope = JSON.stringify(included.map(f => f.field));
    const previous = cache.get(scope);
    if (previous) return previous;
    const matches = rows.filter(row => included.every(({ field, key }) => {
      const value = valueOf(row, field);
      return (key === "present" || key === "missing" ? coverageKey(value) : valueKey(value)) === key;
    }));
    cache.set(scope, matches);
    return matches;
  };
}

import type { Param, Schema } from './catalog';

/** Parameters in display order: required first, then alphabetical. */
export function paramsInOrder(schema: Schema): [string, Param][] {
  const required = new Set(schema.required ?? []);
  return Object.entries(schema.properties ?? {}).sort(([a], [b]) => Number(required.has(b)) - Number(required.has(a)) || a.localeCompare(b));
}

import type { QueryClient, QueryKey } from "@tanstack/react-query";

// Keep in step with mobile/src/utils/optimistic.ts — same logic, two packages.

/**
 * Returns the item as it will look once the server agrees, `null` to drop it
 * from this list, or the same reference to leave it alone. `queryKey` is the
 * key of the list being edited, for filtered lists such as
 * ["alerts", "TRIGGERED"].
 */
export type OptimisticEdit<T> = (item: T, queryKey: QueryKey) => T | null;

interface Change<T> {
  queryKey: QueryKey;
  index: number;
  before: T;
  after: T | null;
}

/**
 * Applies `edit` to every cached list under `queryKey` and returns an undo
 * function. Undo reverts only the items and fields this edit touched, so a
 * failed request never rolls back another change made in the meantime.
 */
export function applyOptimisticEdit<T extends object>(
  qc: QueryClient,
  queryKey: QueryKey,
  itemId: (item: T) => string | number,
  edit: OptimisticEdit<T>,
): () => void {
  const changes: Change<T>[] = [];

  for (const [key, list] of qc.getQueriesData<T[]>({ queryKey })) {
    if (!Array.isArray(list)) continue;
    const next: T[] = [];
    let touched = false;
    list.forEach((before, index) => {
      const after = edit(before, key);
      if (after !== before) {
        touched = true;
        changes.push({ queryKey: key, index, before, after });
      }
      if (after !== null) next.push(after);
    });
    if (touched) qc.setQueryData<T[]>(key, next);
  }

  return () => {
    for (const { queryKey: key, index, before, after } of changes) {
      qc.setQueryData<T[]>(key, (list) => {
        if (!list) return list;
        const id = itemId(before);
        if (after !== null) {
          return list.map((item) => (itemId(item) === id ? revertFields(item, before, after) : item));
        }
        if (list.some((item) => itemId(item) === id)) return list;
        return [...list.slice(0, index), before, ...list.slice(index)];
      });
    }
  };
}

// Puts back the fields the edit changed, unless something newer replaced them.
function revertFields<T extends object>(item: T, before: T, after: T): T {
  const reverted = { ...item };
  for (const field of Object.keys(after) as (keyof T)[]) {
    if (after[field] !== before[field] && item[field] === after[field]) {
      reverted[field] = before[field];
    }
  }
  return reverted;
}

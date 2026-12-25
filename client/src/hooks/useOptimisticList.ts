import { useMutation, useQueryClient, type QueryClient, type QueryKey } from "@tanstack/react-query";
import { applyOptimisticEdit, type OptimisticEdit } from "../lib/optimistic";
import { useUi } from "../stores/store";

interface OptimisticListOptions<T, V> {
  /** Lists to edit: every cached query whose key starts with this. */
  queryKey: QueryKey;
  itemId: (item: T) => string | number;
  request: (vars: V) => Promise<unknown>;
  edit: (vars: V) => OptimisticEdit<T>;
  /** Other queries the server recomputes as a result of this change. */
  alsoRefresh?: QueryKey[];
  /** What the user was told had happened, phrased as a failure. */
  failed: (vars: V) => string;
  onSuccess?: (vars: V) => void;
}

/**
 * Shows a list change immediately, sends it, and takes it back with an error
 * toast if the server refuses. Changes to the same list are sent one at a time
 * so quick repeat clicks reach the server in the order they were made.
 */
export function useOptimisticList<T extends object, V>(o: OptimisticListOptions<T, V>) {
  const qc = useQueryClient();
  const pushToast = useUi((s) => s.pushToast);

  return useMutation({
    mutationKey: o.queryKey,
    scope: { id: o.queryKey.join("/") },
    // Fail at once when offline: a queued change would look saved when it is not.
    networkMode: "always",
    mutationFn: o.request,
    onMutate: async (vars: V) => {
      // A refetch already in flight would overwrite the edit with old data.
      await qc.cancelQueries({ queryKey: o.queryKey });
      return applyOptimisticEdit<T>(qc, o.queryKey, o.itemId, o.edit(vars));
    },
    onSuccess: (_res, vars) => o.onSuccess?.(vars),
    onError: (err, vars, undo) => {
      undo?.();
      pushToast(`${o.failed(vars)}: ${err.message}`, true);
    },
    onSettled: () => {
      // Only the last change in a burst refetches; earlier ones would bring
      // back rows whose own request is still waiting.
      if (qc.isMutating({ mutationKey: o.queryKey }) > 1) return;
      for (const queryKey of [o.queryKey, ...(o.alsoRefresh ?? [])]) {
        void qc.invalidateQueries({ queryKey });
      }
    },
  });
}

/**
 * Refetches after a live event, unless an optimistic change to the same list
 * is still being saved. That change refetches the list itself when it settles.
 */
export function refreshUnlessSaving(qc: QueryClient, queryKey: QueryKey) {
  if (qc.isMutating({ mutationKey: queryKey }) === 0) {
    void qc.invalidateQueries({ queryKey });
  }
}

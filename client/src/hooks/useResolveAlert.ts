import { api } from "../lib/api";
import type { Alert } from "../lib/types/alerts";
import { useUi } from "../stores/store";
import { useOptimisticList } from "./useOptimisticList";

// Resolves an alert everywhere it is listed: it leaves triggered-only lists and
// flips to RESOLVED in the full one.
export function useResolveAlert() {
  const pushToast = useUi((s) => s.pushToast);
  return useOptimisticList<Alert, Alert>({
    queryKey: ["alerts"],
    itemId: (a) => a.id,
    request: (alert) => api.resolveAlert(alert.id),
    edit: (alert) => (a, key) => {
      if (a.id !== alert.id) return a;
      if (key[1] === "TRIGGERED") return null;
      return { ...a, status: "RESOLVED", resolvedAt: new Date().toISOString() };
    },
    failed: (alert) => `Could not resolve "${alert.message}"`,
    onSuccess: () => pushToast("Alert resolved"),
  });
}

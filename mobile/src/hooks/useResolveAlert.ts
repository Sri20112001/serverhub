import { alertsApi } from "../api/servers";
import type { Alert } from "../types";
import { useOptimisticList } from "./useOptimisticList";

// Resolves an alert everywhere it is listed: it leaves triggered-only lists and
// flips to RESOLVED in any other.
export function useResolveAlert() {
  return useOptimisticList<Alert, Alert>({
    queryKey: ["alerts"],
    itemId: (a) => a.id,
    request: (alert) => alertsApi.resolve(alert.id),
    edit: (alert) => (a, key) => {
      if (a.id !== alert.id) return a;
      if (key[1] === "TRIGGERED") return null;
      return { ...a, status: "RESOLVED", resolvedAt: new Date().toISOString() };
    },
    failed: (alert) => `Could not resolve "${alert.message}"`,
  });
}

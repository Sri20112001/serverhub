import React, { useState } from "react";
import {
  View,
  Text,
  ScrollView,
  TouchableOpacity,
  RefreshControl,
  Modal,
  TextInput,
  ActivityIndicator,
} from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Activity,
  AlertTriangle,
  BellRing,
  CheckCircle,
  Pencil,
  Plus,
  Trash2,
  Wifi,
  WifiOff,
  XCircle,
  RefreshCw,
  VolumeX,
} from "lucide-react-native";
import { monitoringApi } from "../../src/api/monitoring";
import type { AmAlert, AmSilence } from "../../src/api/monitoring";
import { rulesApi, serversApi } from "../../src/api/servers";
import type { AlertRule, ManagedServer } from "../../src/types";
import { useAuthStore } from "../../src/stores/authStore";
import { useOptimisticList } from "../../src/hooks/useOptimisticList";
import { colors } from "../../src/theme/colors";

type Tab = "dashboard" | "alerts" | "silences" | "rules";

// ── helpers ───────────────────────────────────────────────────────────────────

function fmtBytes(b: number | null): string {
  if (b === null || b < 0) return "—";
  if (b < 1024) return `${b.toFixed(0)} B/s`;
  if (b < 1024 * 1024) return `${(b / 1024).toFixed(1)} KB/s`;
  return `${(b / 1024 / 1024).toFixed(1)} MB/s`;
}

function fmtDuration(start: string): string {
  const ms = Date.now() - new Date(start).getTime();
  const s = Math.floor(ms / 1000);
  if (s < 60) return `${s}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m`;
  return `${Math.floor(s / 3600)}h`;
}

function severityColor(sev: string | undefined): string {
  switch ((sev ?? "").toLowerCase()) {
    case "critical": return "#f87171";
    case "warning": return "#facc15";
    default: return colors.fog;
  }
}

// ── MetricBar ─────────────────────────────────────────────────────────────────

function MetricBar({ label, value }: { label: string; value: number | null }) {
  if (value === null || value < 0) {
    return (
      <View className="mb-3">
        <View className="flex-row justify-between mb-1">
          <Text className="text-fog text-xs">{label}</Text>
          <Text className="text-fog text-xs font-mono">—</Text>
        </View>
        <View className="h-1.5 bg-emboss rounded-full" />
      </View>
    );
  }
  const pct = Math.max(0, Math.min(100, value));
  const barColor = pct >= 90 ? "#ef4444" : pct >= 70 ? "#eab308" : "#22c55e";
  const widthPct = `${Math.round(pct)}%` as `${number}%`;
  return (
    <View className="mb-3">
      <View className="flex-row justify-between mb-1">
        <Text className="text-fog text-xs">{label}</Text>
        <Text className="text-bone text-xs font-mono">{pct.toFixed(1)}%</Text>
      </View>
      <View className="h-1.5 bg-emboss rounded-full overflow-hidden">
        <View style={{ width: widthPct, height: "100%", backgroundColor: barColor, borderRadius: 999 }} />
      </View>
    </View>
  );
}

// ── StatusRow ─────────────────────────────────────────────────────────────────

function StatusRow({ label, ok, detail }: { label: string; ok: boolean | undefined; detail?: string }) {
  return (
    <View className="flex-row items-center justify-between py-2.5 border-b border-edge">
      <Text className="text-fog text-sm">{label}</Text>
      <View className="flex-row items-center gap-2">
        {detail ? <Text className="text-fog text-xs font-mono">{detail}</Text> : null}
        {ok === undefined
          ? <ActivityIndicator size="small" color={colors.fog} />
          : ok
            ? <Wifi size={14} color={colors.moss} />
            : <WifiOff size={14} color={colors.brick} />}
        <Text className="font-mono text-xs" style={{ color: ok === undefined ? colors.fog : ok ? colors.moss : colors.brick }}>
          {ok === undefined ? "…" : ok ? "UP" : "DOWN"}
        </Text>
      </View>
    </View>
  );
}

// ── Dashboard tab ─────────────────────────────────────────────────────────────

function DashboardTab() {
  const { data: overview, isLoading: ovLoading, refetch: refetchOv, isRefetching: ovRefetching } =
    useQuery({ queryKey: ["monitoring-overview"], queryFn: monitoringApi.overview, refetchInterval: 60_000 });

  const { data: promStatus } =
    useQuery({ queryKey: ["prom-status"], queryFn: monitoringApi.prometheusStatus, refetchInterval: 60_000 });

  const { data: amStatus } =
    useQuery({ queryKey: ["am-status"], queryFn: monitoringApi.alertmanagerStatus, refetchInterval: 60_000 });

  const { data: amAlerts = [] } =
    useQuery<AmAlert[]>({ queryKey: ["am-alerts"], queryFn: monitoringApi.alerts, refetchInterval: 30_000 });

  const firing = amAlerts.filter((a) => a.status.state === "active");

  return (
    <ScrollView
      contentContainerStyle={{ padding: 16, paddingBottom: 100 }}
      refreshControl={
        <RefreshControl refreshing={ovRefetching} onRefresh={() => void refetchOv()} tintColor={colors.ember} />
      }
    >
      {/* Status */}
      <View className="bg-panel border border-edge rounded-xl p-4 mb-4">
        <Text className="text-fog text-[10px] uppercase tracking-wider mb-2">Integration Status</Text>
        <StatusRow label="Prometheus" ok={promStatus?.healthy ?? (promStatus?.available === false ? false : undefined)} />
        <StatusRow
          label="Alertmanager"
          ok={amStatus?.healthy ?? (amStatus?.available === false ? false : undefined)}
          detail={firing.length > 0 ? `${firing.length} firing` : undefined}
        />
      </View>

      {/* Resources */}
      {ovLoading ? (
        <View className="items-center py-6">
          <ActivityIndicator color={colors.ember} />
        </View>
      ) : overview?.available ? (
        <View className="bg-panel border border-edge rounded-xl p-4 mb-4">
          <Text className="text-fog text-[10px] uppercase tracking-wider mb-3">Resources</Text>
          <MetricBar label="CPU" value={overview.cpu} />
          <MetricBar label="Memory" value={overview.memory} />
          <MetricBar label="Disk" value={overview.disk} />
          <View className="flex-row gap-3 mt-1">
            <View className="flex-1 bg-emboss rounded-lg p-2">
              <Text className="text-fog text-[10px]">Net ↓</Text>
              <Text className="text-bone font-mono text-xs">{fmtBytes(overview.networkRx)}</Text>
            </View>
            <View className="flex-1 bg-emboss rounded-lg p-2">
              <Text className="text-fog text-[10px]">Net ↑</Text>
              <Text className="text-bone font-mono text-xs">{fmtBytes(overview.networkTx)}</Text>
            </View>
          </View>
        </View>
      ) : (
        <View className="bg-panel border border-edge rounded-xl p-4 mb-4 items-center">
          <WifiOff size={24} color={colors.fog} />
          <Text className="text-fog text-sm mt-2 text-center">
            Prometheus not configured.{"\n"}Set PROMETHEUS_URL on the backend.
          </Text>
        </View>
      )}

      {/* Active alerts summary */}
      {firing.length > 0 && (
        <View className="bg-panel border border-edge rounded-xl p-4 mb-4">
          <Text className="text-fog text-[10px] uppercase tracking-wider mb-2">
            Active Alerts ({firing.length})
          </Text>
          {firing.slice(0, 5).map((a) => (
            <View key={a.fingerprint} className="flex-row items-start gap-2 py-2 border-t border-edge first:border-0">
              <AlertTriangle size={13} color={severityColor(a.labels.severity)} style={{ marginTop: 2 }} />
              <View className="flex-1">
                <Text className="text-bone text-sm font-medium" numberOfLines={1}>
                  {a.labels.alertname ?? "Alert"}
                </Text>
                <Text className="text-fog text-[10px] font-mono">
                  {a.labels.instance ?? a.labels.job ?? ""} · {fmtDuration(a.startsAt)} ago
                </Text>
              </View>
            </View>
          ))}
        </View>
      )}
    </ScrollView>
  );
}

// ── Alerts tab ────────────────────────────────────────────────────────────────

const SILENCE_DURATIONS = [
  { label: "30m", minutes: 30 },
  { label: "1h", minutes: 60 },
  { label: "4h", minutes: 240 },
];

function AlertsTab() {
  const [silencing, setSilencing] = useState<AmAlert | null>(null);
  const [silenceDur, setSilenceDur] = useState(60);
  const [silenceComment, setSilenceComment] = useState("");

  const { data: alerts = [], isLoading, isRefetching, refetch, error } =
    useQuery<AmAlert[]>({
      queryKey: ["am-alerts"],
      queryFn: monitoringApi.alerts,
      refetchInterval: 30_000,
    });

  const silence = useOptimisticList<
    AmAlert,
    { alert: AmAlert; body: Parameters<typeof monitoringApi.createSilence>[0] }
  >({
    queryKey: ["am-alerts"],
    itemId: (a) => a.fingerprint,
    request: ({ body }) => monitoringApi.createSilence(body),
    edit: ({ alert }) => (a) =>
      a.fingerprint === alert.fingerprint ? { ...a, status: { ...a.status, state: "suppressed" } } : a,
    alsoRefresh: [["am-silences"]],
    failed: ({ alert }) => `Could not silence "${alert.labels.alertname ?? "alert"}"`,
    // Cleared only once saved, so a failed attempt can be retried as typed.
    onSuccess: () => setSilenceComment(""),
  });

  const doSilence = () => {
    if (!silencing) return;
    const now = new Date();
    const end = new Date(now.getTime() + silenceDur * 60000);
    const matchers = Object.entries(silencing.labels).map(([name, value]) => ({
      name, value, isRegex: false, isEqual: true,
    }));
    silence.mutate({
      alert: silencing,
      body: {
        matchers,
        startsAt: now.toISOString(),
        endsAt: end.toISOString(),
        createdBy: "serverhub-mobile",
        comment: silenceComment || `Silenced via ServerHub mobile for ${silenceDur}m`,
      },
    });
    setSilencing(null);
  };

  if (isLoading) return (
    <View className="flex-1 items-center justify-center">
      <ActivityIndicator color={colors.ember} />
    </View>
  );

  if (error) return (
    <View className="flex-1 items-center justify-center p-6">
      <WifiOff size={32} color={colors.fog} />
      <Text className="text-fog text-sm mt-3 text-center">Alertmanager unavailable</Text>
      <Text className="text-fog text-xs mt-1 text-center font-mono">
        {error instanceof Error ? error.message : "Unknown error"}
      </Text>
    </View>
  );

  const firing = alerts.filter((a) => a.status.state === "active");
  const suppressed = alerts.filter((a) => a.status.state === "suppressed");

  return (
    <>
      <ScrollView
        contentContainerStyle={{ padding: 16, paddingBottom: 100 }}
        refreshControl={
          <RefreshControl refreshing={isRefetching} onRefresh={() => void refetch()} tintColor={colors.ember} />
        }
      >
        <View className="flex-row items-center justify-between mb-3">
          <Text className="text-fog text-xs font-mono">
            {firing.length} firing · {suppressed.length} suppressed
          </Text>
          <TouchableOpacity onPress={() => void refetch()} className="flex-row items-center gap-1">
            <RefreshCw size={12} color={colors.fog} />
            <Text className="text-fog text-xs">Refresh</Text>
          </TouchableOpacity>
        </View>

        {alerts.length === 0 ? (
          <View className="items-center py-16">
            <CheckCircle size={36} color={colors.moss} />
            <Text className="text-fog text-sm mt-3">No active alerts.</Text>
          </View>
        ) : (
          alerts.map((a) => (
            <View
              key={a.fingerprint}
              className="bg-panel border border-edge rounded-xl p-4 mb-3"
            >
              <View className="flex-row items-start justify-between gap-2">
                <View className="flex-row items-center gap-2 flex-1 min-w-0">
                  {a.status.state === "active"
                    ? <XCircle size={14} color={severityColor(a.labels.severity)} />
                    : <CheckCircle size={14} color={colors.fog} />}
                  <Text className="text-bone font-semibold text-sm flex-1" numberOfLines={1}>
                    {a.labels.alertname ?? "Alert"}
                  </Text>
                </View>
                {a.status.state === "active" && (
                  <TouchableOpacity
                    onPress={() => setSilencing(a)}
                    className="bg-emboss border border-edge rounded-lg px-2 py-1"
                    accessibilityRole="button"
                    accessibilityLabel="Silence alert"
                  >
                    <VolumeX size={12} color={colors.fog} />
                  </TouchableOpacity>
                )}
              </View>

              <View className="flex-row items-center gap-2 mt-1 flex-wrap">
                <Text className="font-mono text-[10px] uppercase" style={{ color: severityColor(a.labels.severity) }}>
                  {a.labels.severity ?? ""}
                </Text>
                <Text className="text-fog text-[10px] font-mono">{a.status.state}</Text>
              </View>

              {a.labels.instance ? (
                <Text className="text-fog text-[10px] font-mono mt-0.5">{a.labels.instance}</Text>
              ) : null}

              {a.annotations.summary ? (
                <Text className="text-fog text-xs mt-1" numberOfLines={2}>{a.annotations.summary}</Text>
              ) : null}

              <Text className="text-fog text-[10px] font-mono mt-1">
                Started {fmtDuration(a.startsAt)} ago
              </Text>
            </View>
          ))
        )}
      </ScrollView>

      {/* Silence modal */}
      <Modal visible={!!silencing} transparent animationType="slide" onRequestClose={() => setSilencing(null)}>
        <View style={{ flex: 1, justifyContent: "flex-end", backgroundColor: "rgba(0,0,0,0.5)" }}>
          <View className="bg-panel border-t border-edge rounded-t-2xl p-5">
            <Text className="text-bone font-bold text-[17px] mb-1">Silence alert</Text>
            <Text className="text-fog text-sm mb-4" numberOfLines={1}>
              {silencing?.labels.alertname} · {silencing?.labels.instance ?? ""}
            </Text>

            <Text className="text-fog text-[10px] uppercase tracking-wider mb-2">Duration</Text>
            <View className="flex-row gap-2 mb-4">
              {SILENCE_DURATIONS.map((d) => (
                <TouchableOpacity
                  key={d.label}
                  onPress={() => setSilenceDur(d.minutes)}
                  className={`flex-1 py-2 rounded-lg border items-center ${silenceDur === d.minutes ? "border-ember" : "border-edge"}`}
                >
                  <Text className={`font-mono text-sm ${silenceDur === d.minutes ? "text-ember" : "text-fog"}`}>
                    {d.label}
                  </Text>
                </TouchableOpacity>
              ))}
            </View>

            <Text className="text-fog text-[10px] uppercase tracking-wider mb-2">Comment (optional)</Text>
            <TextInput
              className="bg-emboss border border-edge rounded-xl px-3 py-2.5 text-bone text-sm mb-4"
              placeholder="Reason for silence…"
              placeholderTextColor={colors.fog}
              value={silenceComment}
              onChangeText={setSilenceComment}
            />

            <View className="flex-row gap-3">
              <TouchableOpacity
                onPress={() => setSilencing(null)}
                className="flex-1 py-3 rounded-xl border border-edge items-center"
              >
                <Text className="text-fog text-sm">Cancel</Text>
              </TouchableOpacity>
              <TouchableOpacity
                onPress={doSilence}
                className="flex-1 py-3 rounded-xl items-center"
                style={{ backgroundColor: colors.ember }}
              >
                <Text className="text-black font-semibold text-sm">
                  Create silence
                </Text>
              </TouchableOpacity>
            </View>
          </View>
        </View>
      </Modal>
    </>
  );
}

// ── Silences tab ──────────────────────────────────────────────────────────────

function SilencesTab() {
  const { data: silences = [], isLoading, isRefetching, refetch, error } =
    useQuery<AmSilence[]>({
      queryKey: ["am-silences"],
      queryFn: monitoringApi.silences,
      refetchInterval: 60_000,
    });

  const expire = useOptimisticList<AmSilence, AmSilence>({
    queryKey: ["am-silences"],
    itemId: (s) => s.id,
    request: (silence) => monitoringApi.deleteSilence(silence.id),
    edit: (silence) => (s) => (s.id === silence.id ? { ...s, status: { state: "expired" } } : s),
    alsoRefresh: [["am-alerts"]],
    failed: () => "Could not expire silence",
  });

  if (isLoading) return (
    <View className="flex-1 items-center justify-center">
      <ActivityIndicator color={colors.ember} />
    </View>
  );

  if (error) return (
    <View className="flex-1 items-center justify-center p-6">
      <WifiOff size={32} color={colors.fog} />
      <Text className="text-fog text-sm mt-3 text-center">Alertmanager unavailable</Text>
    </View>
  );

  const active = silences.filter((s) => s.status.state === "active");
  const expired = silences.filter((s) => s.status.state !== "active");

  return (
    <ScrollView
      contentContainerStyle={{ padding: 16, paddingBottom: 100 }}
      refreshControl={
        <RefreshControl refreshing={isRefetching} onRefresh={() => void refetch()} tintColor={colors.ember} />
      }
    >
      <Text className="text-fog text-xs font-mono mb-3">
        {active.length} active · {expired.length} expired
      </Text>

      {silences.length === 0 ? (
        <View className="items-center py-16">
          <VolumeX size={36} color={colors.fog} />
          <Text className="text-fog text-sm mt-3">No silences configured.</Text>
        </View>
      ) : (
        silences.map((s) => (
          <View key={s.id} className="bg-panel border border-edge rounded-xl p-4 mb-3">
            <View className="flex-row items-start justify-between gap-2">
              <View className="flex-1">
                <View className="flex-row items-center gap-2 mb-1">
                  <Text
                    className="font-mono text-[10px] uppercase"
                    style={{ color: s.status.state === "active" ? colors.moss : colors.fog }}
                  >
                    {s.status.state}
                  </Text>
                  <Text className="text-fog text-[10px] font-mono">by {s.createdBy}</Text>
                </View>
                <Text className="text-bone text-sm" numberOfLines={2}>{s.comment || "—"}</Text>
                <View className="flex-row flex-wrap gap-1 mt-1.5">
                  {s.matchers.slice(0, 3).map((m, i) => (
                    <View key={i} className="bg-emboss border border-edge rounded px-1.5 py-0.5">
                      <Text className="font-mono text-[10px] text-fog">
                        {m.name}{m.isRegex ? "=~" : "="}{m.value}
                      </Text>
                    </View>
                  ))}
                  {s.matchers.length > 3 && (
                    <Text className="text-fog text-[10px] font-mono">+{s.matchers.length - 3}</Text>
                  )}
                </View>
                <Text className="text-fog text-[10px] font-mono mt-1">
                  {new Date(s.endsAt).toLocaleString()}
                </Text>
              </View>
              {s.status.state === "active" && (
                <TouchableOpacity
                  onPress={() => expire.mutate(s)}
                  className="bg-emboss border border-edge rounded-lg px-2 py-1.5"
                  accessibilityRole="button"
                  accessibilityLabel="Expire silence"
                >
                  <Text className="text-brick text-xs font-mono">
                    Expire
                  </Text>
                </TouchableOpacity>
              )}
            </View>
          </View>
        ))
      )}
    </ScrollView>
  );
}

// ── Rules tab ───────────────────────────────────────────────────────────────────

const RULE_METRICS = ["cpu", "memory", "disk"] as const;
const RULE_OPERATORS = ["above", "below"] as const;
const RULE_SEVERITIES = ["WARNING", "CRITICAL"] as const;
const RULE_FOR_PRESETS = [0, 60, 300, 900];

function fmtForSec(s: number): string {
  if (s <= 0) return "instant";
  if (s < 60) return `${s}s sustained`;
  if (s < 3600) return `${Math.round(s / 60)}m sustained`;
  return `${Math.round(s / 3600)}h sustained`;
}

function ChipRow<T extends string | number | null>({
  options,
  value,
  onPick,
  render,
}: {
  options: readonly T[];
  value: T;
  onPick: (v: T) => void;
  render: (v: T) => string;
}) {
  return (
    <View className="flex-row flex-wrap gap-1.5">
      {options.map((o, i) => {
        const active = o === value;
        return (
          <TouchableOpacity
            key={`${render(o)}-${i}`}
            onPress={() => onPick(o)}
            className={`px-2.5 py-1 rounded-full border ${active ? "bg-ember border-ember" : "border-edge"}`}
            accessibilityRole="button"
          >
            <Text className={`text-xs font-mono ${active ? "text-black font-bold" : "text-fog"}`}>
              {render(o)}
            </Text>
          </TouchableOpacity>
        );
      })}
    </View>
  );
}

function RuleModal({
  servers,
  initial,
  onClose,
  onSaved,
}: {
  servers: ManagedServer[];
  initial: AlertRule | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [name, setName] = useState(initial?.name ?? "");
  const [serverId, setServerId] = useState<number | null>(initial?.serverId ?? null);
  const [metric, setMetric] = useState<(typeof RULE_METRICS)[number]>(initial?.metric ?? "cpu");
  const [operator, setOperator] = useState<(typeof RULE_OPERATORS)[number]>(initial?.operator ?? "above");
  const [threshold, setThreshold] = useState(initial ? String(initial.threshold) : "90");
  const [severity, setSeverity] = useState<(typeof RULE_SEVERITIES)[number]>(initial?.severity ?? "WARNING");
  const [forSec, setForSec] = useState(initial ? String(initial.forSec) : "0");
  const [enabled, setEnabled] = useState(initial?.enabled ?? true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const inputCls = "bg-abyss border border-edge rounded-lg px-3 py-2 text-bone text-sm font-mono";

  const save = async () => {
    const t = Number(threshold);
    const f = Math.round(Number(forSec));
    if (!Number.isFinite(t) || !Number.isFinite(f) || f < 0) {
      setError("Threshold and window must be numbers");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const body = {
        name: name.trim() || undefined,
        serverId,
        metric,
        operator,
        threshold: t,
        severity,
        forSec: f,
        enabled,
      };
      if (initial) await rulesApi.update(initial.id, body);
      else await rulesApi.create(body);
      onSaved();
      onClose();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Save failed");
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal visible transparent animationType="slide" onRequestClose={onClose}>
      <View className="flex-1 justify-end bg-black/60">
        <ScrollView className="bg-panel border-t border-edge rounded-t-2xl p-5" style={{ maxHeight: "88%" }}>
          <Text className="text-bone font-bold text-lg mb-4">{initial ? "Edit Rule" : "New Rule"}</Text>
          <Text className="text-fog text-xs mb-1">Name (optional)</Text>
          <TextInput value={name} onChangeText={setName} placeholder="db disk filling"
            placeholderTextColor={colors.fog} className={`${inputCls} mb-3`} />
          <Text className="text-fog text-xs mb-1">Scope</Text>
          <ScrollView horizontal showsHorizontalScrollIndicator={false} className="mb-3">
            <View className="flex-row gap-1.5">
              <TouchableOpacity
                onPress={() => setServerId(null)}
                className={`px-2.5 py-1 rounded-full border ${serverId === null ? "bg-ember border-ember" : "border-edge"}`}
              >
                <Text className={`text-xs font-mono ${serverId === null ? "text-black font-bold" : "text-fog"}`}>All servers</Text>
              </TouchableOpacity>
              {servers.map((s) => (
                <TouchableOpacity
                  key={s.id}
                  onPress={() => setServerId(s.id)}
                  className={`px-2.5 py-1 rounded-full border ${serverId === s.id ? "bg-ember border-ember" : "border-edge"}`}
                >
                  <Text className={`text-xs font-mono ${serverId === s.id ? "text-black font-bold" : "text-fog"}`}>{s.name}</Text>
                </TouchableOpacity>
              ))}
            </View>
          </ScrollView>
          <Text className="text-fog text-xs mb-1">Metric</Text>
          <View className="mb-3"><ChipRow options={RULE_METRICS} value={metric} onPick={setMetric} render={(v) => v} /></View>
          <Text className="text-fog text-xs mb-1">Condition</Text>
          <View className="mb-3"><ChipRow options={RULE_OPERATORS} value={operator} onPick={setOperator} render={(v) => v} /></View>
          <View className="flex-row gap-3 mb-3">
            <View className="flex-1">
              <Text className="text-fog text-xs mb-1">Threshold %</Text>
              <TextInput value={threshold} onChangeText={setThreshold} keyboardType="decimal-pad"
                placeholderTextColor={colors.fog} className={inputCls} />
            </View>
            <View className="flex-1">
              <Text className="text-fog text-xs mb-1">Window (sec, 0 = instant)</Text>
              <TextInput value={forSec} onChangeText={setForSec} keyboardType="number-pad"
                placeholderTextColor={colors.fog} className={inputCls} />
            </View>
          </View>
          <View className="mb-3"><ChipRow options={RULE_FOR_PRESETS} value={Number(forSec)} onPick={(v) => setForSec(String(v))}
            render={(v) => (v === 0 ? "instant" : v < 60 ? `${v}s` : `${v / 60}m`)} /></View>
          <Text className="text-fog text-xs mb-1">Severity</Text>
          <View className="mb-3"><ChipRow options={RULE_SEVERITIES} value={severity} onPick={setSeverity} render={(v) => v} /></View>
          <TouchableOpacity onPress={() => setEnabled(!enabled)} className="flex-row items-center gap-2 mb-4"
            accessibilityRole="checkbox" accessibilityState={{ checked: enabled }}>
            <View className={`w-5 h-5 rounded border items-center justify-center ${enabled ? "bg-ember border-ember" : "border-edge"}`}>
              {enabled && <CheckCircle size={14} color="#000" />}
            </View>
            <Text className="text-bone text-sm">Enabled</Text>
          </TouchableOpacity>
          {error && <Text className="text-brick text-xs mb-3">{error}</Text>}
          <View className="flex-row gap-2 pb-6">
            <TouchableOpacity onPress={onClose} disabled={busy}
              className="flex-1 bg-emboss border border-edge rounded-xl py-3 items-center">
              <Text className="text-fog text-sm font-semibold">Cancel</Text>
            </TouchableOpacity>
            <TouchableOpacity onPress={() => void save()} disabled={busy}
              className="flex-1 bg-ember rounded-xl py-3 items-center">
              <Text className="text-black text-sm font-bold">{busy ? "Saving…" : initial ? "Save" : "Create"}</Text>
            </TouchableOpacity>
          </View>
        </ScrollView>
      </View>
    </Modal>
  );
}

function RulesTab() {
  const qc = useQueryClient();
  const role = useAuthStore((s) => s.user?.role);
  const canWrite = role === "operator" || role === "admin";
  const canDelete = role === "admin";
  const [showAdd, setShowAdd] = useState(false);
  const [editing, setEditing] = useState<AlertRule | null>(null);

  const { data: rules = [], isLoading, isRefetching, refetch, error } =
    useQuery<AlertRule[]>({
      queryKey: ["alert-rules"],
      queryFn: rulesApi.list,
      refetchInterval: 30_000,
    });
  const { data: servers = [] } = useQuery<ManagedServer[]>({
    queryKey: ["servers"],
    queryFn: serversApi.list,
    staleTime: 60_000,
  });

  const invalidate = () => void qc.invalidateQueries({ queryKey: ["alert-rules"] });

  const toggle = useOptimisticList<AlertRule, AlertRule>({
    queryKey: ["alert-rules"],
    itemId: (r) => r.id,
    request: (rule) => rulesApi.update(rule.id, { enabled: !rule.enabled }),
    edit: (rule) => (r) => (r.id === rule.id ? { ...r, enabled: !rule.enabled } : r),
    failed: (rule) => `Could not turn ${rule.enabled ? "off" : "on"} "${rule.name}"`,
  });

  const removal = useOptimisticList<AlertRule, AlertRule>({
    queryKey: ["alert-rules"],
    itemId: (r) => r.id,
    request: (rule) => rulesApi.remove(rule.id),
    edit: (rule) => (r) => (r.id === rule.id ? null : r),
    failed: (rule) => `Could not delete rule "${rule.name}"`,
  });

  if (isLoading) return (
    <View className="flex-1 items-center justify-center">
      <ActivityIndicator color={colors.ember} />
    </View>
  );

  if (error) return (
    <View className="flex-1 items-center justify-center p-6">
      <WifiOff size={32} color={colors.fog} />
      <Text className="text-fog text-sm mt-3 text-center">Could not load alert rules</Text>
      <Text className="text-fog text-xs mt-1 text-center font-mono">
        {error instanceof Error ? error.message : "Unknown error"}
      </Text>
    </View>
  );

  const enabledCount = rules.filter((r) => r.enabled).length;

  return (
    <>
      <ScrollView
        contentContainerStyle={{ padding: 16, paddingBottom: 100 }}
        refreshControl={
          <RefreshControl refreshing={isRefetching} onRefresh={() => void refetch()} tintColor={colors.ember} />
        }
      >
        <View className="flex-row items-center justify-between mb-3">
          <Text className="text-fog text-xs font-mono">
            {enabledCount} on · {rules.length} total
          </Text>
          {canWrite && (
            <TouchableOpacity onPress={() => setShowAdd(true)}
              className="flex-row items-center gap-1 bg-ember rounded-lg px-2.5 py-1.5"
              accessibilityRole="button" accessibilityLabel="Add rule">
              <Plus size={13} color="#000" />
              <Text className="text-black text-xs font-bold">Add Rule</Text>
            </TouchableOpacity>
          )}
        </View>

        {rules.length === 0 ? (
          <View className="items-center py-16">
            <BellRing size={36} color={colors.fog} />
            <Text className="text-fog text-sm mt-3">No custom rules yet.</Text>
            <Text className="text-fog text-xs mt-1 text-center">Built-in thresholds still apply.</Text>
          </View>
        ) : (
          rules.map((r) => (
            <View key={r.id} className="bg-panel border border-edge rounded-xl p-4 mb-3">
              <View className="flex-row items-start justify-between gap-2">
                <View className="flex-row items-center gap-2 flex-1 min-w-0">
                  <View className="w-2 h-2 rounded-full" style={{ backgroundColor: r.enabled ? colors.moss : colors.fog }} />
                  <View className="flex-1 min-w-0">
                    <Text className="text-bone font-semibold text-sm" numberOfLines={1}>{r.name}</Text>
                    <Text className="text-fog text-[11px] font-mono" numberOfLines={1}>
                      {r.serverName ?? "All servers"}
                    </Text>
                  </View>
                </View>
                <Text className="font-mono text-[11px] font-bold"
                  style={{ color: r.severity === "CRITICAL" ? "#f87171" : "#facc15" }}>
                  {r.severity}
                </Text>
              </View>
              <Text className="text-fog text-xs font-mono mt-1.5">
                {r.metric} {r.operator} {r.threshold}% · {fmtForSec(r.forSec)}
              </Text>
              {(canWrite || canDelete) && (
                <View className="flex-row gap-2 mt-2.5">
                  {canWrite && (
                    <TouchableOpacity onPress={() => toggle.mutate(r)}
                      className="bg-emboss border border-edge rounded-lg px-2.5 py-1.5"
                      accessibilityRole="button" accessibilityLabel="Toggle rule">
                      <Text className="text-bone text-xs font-mono">{r.enabled ? "ON" : "OFF"}</Text>
                    </TouchableOpacity>
                  )}
                  {canWrite && (
                    <TouchableOpacity onPress={() => setEditing(r)}
                      className="bg-emboss border border-edge rounded-lg px-2.5 py-1.5"
                      accessibilityRole="button" accessibilityLabel="Edit rule">
                      <Pencil size={13} color={colors.fog} />
                    </TouchableOpacity>
                  )}
                  {canDelete && (
                    <TouchableOpacity onPress={() => removal.mutate(r)}
                      className="bg-emboss border border-edge rounded-lg px-2.5 py-1.5"
                      accessibilityRole="button" accessibilityLabel="Delete rule">
                      <Trash2 size={13} color={colors.brick} />
                    </TouchableOpacity>
                  )}
                </View>
              )}
            </View>
          ))
        )}
      </ScrollView>

      {(showAdd || editing) && (
        <RuleModal
          servers={servers}
          initial={editing}
          onClose={() => {
            setShowAdd(false);
            setEditing(null);
          }}
          onSaved={invalidate}
        />
      )}
    </>
  );
}

// ── Main screen ───────────────────────────────────────────────────────────────

const TABS: { id: Tab; label: string }[] = [
  { id: "dashboard", label: "Dashboard" },
  { id: "alerts", label: "Alerts" },
  { id: "silences", label: "Silences" },
  { id: "rules", label: "Rules" },
];

export default function MonitoringScreen() {
  const [tab, setTab] = useState<Tab>("dashboard");

  const { data: amAlerts = [] } = useQuery<AmAlert[]>({
    queryKey: ["am-alerts"],
    queryFn: monitoringApi.alerts,
    refetchInterval: 30_000,
  });
  const firingCount = amAlerts.filter((a) => a.status.state === "active").length;

  return (
    <SafeAreaView style={{ flex: 1, backgroundColor: colors.abyss }}>
      {/* Header */}
      <View className="flex-row items-center justify-between px-4 py-3 border-b border-edge">
        <View className="flex-row items-center gap-2">
          <Activity size={18} color={colors.ember} />
          <Text className="font-head font-bold text-[18px] text-bone">Monitoring</Text>
          {firingCount > 0 && (
            <View className="bg-red-500 rounded-full px-2 py-0.5">
              <Text className="text-white text-xs font-bold">{firingCount}</Text>
            </View>
          )}
        </View>
      </View>

      {/* Tab bar */}
      <View className="flex-row px-4 py-2 gap-2 border-b border-edge">
        {TABS.map((t) => (
          <TouchableOpacity
            key={t.id}
            onPress={() => setTab(t.id)}
            className={`px-3 py-1 rounded-full border ${tab === t.id ? "border-ember" : "border-edge"}`}
            accessibilityRole="tab"
            accessibilityState={{ selected: tab === t.id }}
          >
            <Text className={`text-xs font-mono ${tab === t.id ? "text-ember" : "text-fog"}`}>
              {t.label}
            </Text>
          </TouchableOpacity>
        ))}
      </View>

      <View style={{ flex: 1 }}>
        {tab === "dashboard" && <DashboardTab />}
        {tab === "alerts" && <AlertsTab />}
        {tab === "silences" && <SilencesTab />}
        {tab === "rules" && <RulesTab />}
      </View>
    </SafeAreaView>
  );
}

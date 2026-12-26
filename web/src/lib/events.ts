import { formatBytes, formatDateTime, formatPercent } from "@/lib/format";
import type { NasEvent } from "@/types/api";

/** Event names the backend emits on the SSE stream (`event: <type>`). */
export const KNOWN_EVENT_TYPES = [
  "auth.login",
  "auth.login_failed",
  "storage.alert",
  "network.saturated",
] as const;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function asString(value: unknown): string | undefined {
  return typeof value === "string" ? value : undefined;
}

function asNumber(value: unknown): number | undefined {
  return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

export function parseNasEvent(raw: string): NasEvent | null {
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return null;
  }
  if (!isRecord(parsed)) {
    return null;
  }
  const id = asNumber(parsed.id);
  const type = asString(parsed.type);
  const module = asString(parsed.module);
  const at = asString(parsed.at);
  if (id === undefined || type === undefined || module === undefined || at === undefined) {
    return null;
  }
  const permission = asString(parsed.permission);
  return {
    id,
    type,
    module,
    at,
    ...(permission !== undefined ? { permission } : {}),
    ...(parsed.data !== undefined ? { data: parsed.data } : {}),
  };
}

/** Merges events newest-first, de-duplicating by id and keeping `limit`. */
export function mergeEvents(current: readonly NasEvent[], incoming: readonly NasEvent[], limit = 100): NasEvent[] {
  const byId = new Map<number, NasEvent>();
  for (const ev of current) {
    byId.set(ev.id, ev);
  }
  for (const ev of incoming) {
    byId.set(ev.id, ev);
  }
  return [...byId.values()].sort((a, b) => b.id - a.id).slice(0, limit);
}

export interface EventDescription {
  title: string;
  detail: string;
  tone: "neutral" | "success" | "warning" | "danger" | "info";
}

export function describeEvent(ev: NasEvent): EventDescription {
  const data = isRecord(ev.data) ? ev.data : {};
  switch (ev.type) {
    case "auth.login":
      return {
        title: "Login realizado",
        detail: [asString(data.user), asString(data.ip)].filter(Boolean).join(" · ") || ev.module,
        tone: "success",
      };
    case "auth.login_failed":
      return {
        title: "Falha de login",
        detail: [asString(data.user), asString(data.ip)].filter(Boolean).join(" · ") || ev.module,
        tone: "danger",
      };
    case "storage.alert": {
      const mount = asString(data.mount) ?? "volume";
      const pct = asNumber(data.used_pct);
      return {
        title: "Alerta de armazenamento",
        detail: pct !== undefined ? `${mount} com ${formatPercent(pct)} usado` : mount,
        tone: "warning",
      };
    }
    case "network.saturated": {
      const pct = asNumber(data.util_pct);
      const smb = asNumber(data.smb_sessions);
      const parts: string[] = [];
      if (pct !== undefined) {
        parts.push(`utilização ${formatPercent(pct)}`);
      }
      if (smb !== undefined) {
        parts.push(`${smb} sessões SMB`);
      }
      return {
        title: "Rede saturada",
        detail: parts.join(" · ") || ev.module,
        tone: "warning",
      };
    }
    default:
      return { title: ev.type, detail: ev.module, tone: "info" };
  }
}

export function eventTime(ev: NasEvent): string {
  return formatDateTime(ev.at);
}

export function eventDataBytes(value: unknown): string {
  const n = asNumber(value);
  return n === undefined ? "—" : formatBytes(n);
}

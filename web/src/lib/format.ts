const BYTE_UNITS = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"] as const;

const countFormatter = new Intl.NumberFormat("pt-BR");
const timeFormatter = new Intl.DateTimeFormat("pt-BR", { hour: "2-digit", minute: "2-digit" });
const dateTimeFormatter = new Intl.DateTimeFormat("pt-BR", {
  day: "2-digit",
  month: "2-digit",
  year: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
});
const dayMonthFormatter = new Intl.DateTimeFormat("pt-BR", { day: "2-digit", month: "2-digit" });
const relativeFormatter = new Intl.RelativeTimeFormat("pt-BR", { numeric: "auto" });

export function formatBytes(bytes: number, digits = 1): string {
  if (!Number.isFinite(bytes)) {
    return "—";
  }
  const negative = bytes < 0;
  let value = Math.abs(bytes);
  let unit = 0;
  while (value >= 1024 && unit < BYTE_UNITS.length - 1) {
    value /= 1024;
    unit += 1;
  }
  const label = BYTE_UNITS[unit] ?? "B";
  let fixed: string;
  if (unit === 0) {
    fixed = value.toFixed(0);
  } else if (value >= 100) {
    fixed = value.toFixed(0);
  } else {
    fixed = value.toFixed(digits);
  }
  return `${negative ? "-" : ""}${fixed} ${label}`;
}

export function formatBps(bytesPerSecond: number): string {
  if (!Number.isFinite(bytesPerSecond)) {
    return "—";
  }
  return `${formatBytes(bytesPerSecond)}/s`;
}

export function formatPercent(value: number, digits = 1): string {
  if (!Number.isFinite(value)) {
    return "—";
  }
  return `${value.toFixed(digits)}%`;
}

export function formatCount(value: number): string {
  if (!Number.isFinite(value)) {
    return "—";
  }
  return countFormatter.format(value);
}

export function clampPercent(value: number): number {
  if (!Number.isFinite(value)) {
    return 0;
  }
  return Math.min(100, Math.max(0, value));
}

export function formatDuration(totalSeconds: number): string {
  if (!Number.isFinite(totalSeconds) || totalSeconds < 0) {
    return "—";
  }
  const total = Math.floor(totalSeconds);
  const days = Math.floor(total / 86_400);
  const hours = Math.floor((total % 86_400) / 3_600);
  const minutes = Math.floor((total % 3_600) / 60);
  const seconds = total % 60;
  if (days > 0) {
    return `${days}d ${hours}h ${minutes}m`;
  }
  if (hours > 0) {
    return `${hours}h ${minutes}m`;
  }
  if (minutes > 0) {
    return `${minutes}m ${seconds}s`;
  }
  return `${seconds}s`;
}

function toDate(value: number | string): Date {
  if (typeof value === "number") {
    return new Date(value * 1000);
  }
  return new Date(value);
}

export function formatTime(value: number | string): string {
  const date = toDate(value);
  if (Number.isNaN(date.getTime())) {
    return "—";
  }
  return timeFormatter.format(date);
}

export function formatDateTime(value: number | string): string {
  const date = toDate(value);
  if (Number.isNaN(date.getTime())) {
    return "—";
  }
  return dateTimeFormatter.format(date);
}

export function formatAxisTime(unixSeconds: number, now = new Date()): string {
  const date = new Date(unixSeconds * 1000);
  if (Number.isNaN(date.getTime())) {
    return "";
  }
  const sameDay =
    date.getFullYear() === now.getFullYear() &&
    date.getMonth() === now.getMonth() &&
    date.getDate() === now.getDate();
  if (sameDay) {
    return timeFormatter.format(date);
  }
  return `${dayMonthFormatter.format(date)} ${timeFormatter.format(date)}`;
}

export function formatRelative(unixSeconds: number, nowMs = Date.now()): string {
  const diffMs = unixSeconds * 1000 - nowMs;
  if (!Number.isFinite(diffMs)) {
    return "—";
  }
  const abs = Math.abs(diffMs);
  if (abs < 45_000) {
    return "agora";
  }
  const minutes = Math.round(diffMs / 60_000);
  if (Math.abs(minutes) < 60) {
    return relativeFormatter.format(minutes, "minute");
  }
  const hours = Math.round(diffMs / 3_600_000);
  if (Math.abs(hours) < 24) {
    return relativeFormatter.format(hours, "hour");
  }
  const days = Math.round(diffMs / 86_400_000);
  if (Math.abs(days) < 30) {
    return relativeFormatter.format(days, "day");
  }
  return relativeFormatter.format(Math.round(diffMs / 2_592_000_000), "month");
}

export function formatExpiry(expiresAtUnix: number, nowMs = Date.now()): string {
  if (expiresAtUnix <= 0) {
    return "nunca";
  }
  const diffMs = expiresAtUnix * 1000 - nowMs;
  if (diffMs <= 0) {
    return `expirado em ${formatDateTime(expiresAtUnix)}`;
  }
  return `expira ${formatRelative(expiresAtUnix, nowMs)}`;
}

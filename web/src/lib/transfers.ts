export type TransferJobStatus = "queued" | "running" | "done" | "failed" | "canceled" | "interrupted";

export type StatusTone = "neutral" | "primary" | "accent" | "success" | "warning" | "danger" | "outline";

const LABELS: Record<string, string> = {
  queued: "Na fila",
  running: "Executando",
  done: "Concluído",
  failed: "Falhou",
  canceled: "Cancelado",
  interrupted: "Interrompido",
};

const TONES: Record<string, StatusTone> = {
  queued: "neutral",
  running: "accent",
  done: "success",
  failed: "danger",
  canceled: "warning",
  interrupted: "warning",
};

export function transferStatusLabel(status: string): string {
  return LABELS[status] ?? status;
}

export function transferStatusTone(status: string): StatusTone {
  return TONES[status] ?? "neutral";
}

export function isActiveStatus(status: string): boolean {
  return status === "queued" || status === "running";
}

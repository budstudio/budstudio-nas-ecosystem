import { cn } from "cn";

export type BadgeVariant = "default" | "secondary" | "destructive" | "outline";
export type AlertVariant = "default" | "destructive";

/**
 * Maps domain status tones to built-in shadcn/ui Badge variants.
 */
export function badgeVariant(tone: string): BadgeVariant {
  switch (tone) {
    case "success":
    case "primary":
      return "default";
    case "accent":
    case "info":
      return "secondary";
    case "danger":
    case "destructive":
      return "destructive";
    case "warning":
    case "neutral":
    case "outline":
    default:
      return "outline";
  }
}

/**
 * Maps domain status tones to built-in shadcn/ui Alert variants.
 */
export function alertVariant(tone: string): AlertVariant {
  return tone === "danger" || tone === "destructive"
    ? "destructive"
    : "default";
}

/**
 * Maps a 0–100 usage percentage to a semantic tone.
 */
export function usageTone(pct: number): "default" | "warning" | "danger" {
  if (pct >= 90) return "danger";
  if (pct >= 75) return "warning";
  return "default";
}

/**
 * Tailwind descendant overrides for the default shadcn/ui Progress parts,
 * keeping the Progress component itself untouched.
 */
export function progressClass(tone?: string, size?: string): string {
  return cn(
    size === "sm" && "[&_[data-slot=progress-track]]:h-1",
    tone === "danger" && "[&_[data-slot=progress-indicator]]:bg-destructive",
    tone === "warning" && "[&_[data-slot=progress-indicator]]:bg-warning",
  );
}

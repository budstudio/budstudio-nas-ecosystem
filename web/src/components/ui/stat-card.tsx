import type { ReactNode } from "react";
import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";

type StatTone = "primary" | "accent" | "success" | "warning" | "danger" | "neutral";

const iconTone: Record<StatTone, string> = {
  primary: "border-border bg-surface-2 text-foreground",
  accent: "border-border bg-surface-2 text-foreground",
  success: "border-border bg-surface-2 text-foreground",
  neutral: "border-border bg-surface-2 text-muted",
  warning: "border-warning/25 bg-warning/10 text-warning",
  danger: "border-danger/25 bg-danger/10 text-danger",
};

interface StatCardProps {
  label: string;
  value: ReactNode;
  hint?: ReactNode;
  icon?: ReactNode;
  tone?: StatTone;
  loading?: boolean;
  className?: string;
}

export function StatCard({ label, value, hint, icon, tone = "neutral", loading = false, className }: StatCardProps) {
  return (
    <Card className={cn("p-6", className)}>
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="font-mono text-eyebrow uppercase text-muted">{label}</p>
          {loading ? (
            <Skeleton className="mt-2 h-8 w-28" />
          ) : (
            <div className="mt-1.5 truncate text-[28px] font-semibold leading-8 tracking-[-0.03em] tabular-nums text-foreground">
              {value}
            </div>
          )}
          {hint !== undefined && hint !== "" ? <div className="mt-1.5 text-xs text-muted">{hint}</div> : null}
        </div>
        {icon !== undefined ? (
          <div className={cn("flex h-9 w-9 shrink-0 items-center justify-center rounded-md border", iconTone[tone])}>
            {icon}
          </div>
        ) : null}
      </div>
    </Card>
  );
}

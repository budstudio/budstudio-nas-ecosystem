import type { ReactNode } from "react";
import { Card, CardAction, CardHeader } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";

type StatTone =
  "primary" | "accent" | "success" | "warning" | "danger" | "neutral";

interface StatCardProps {
  label: string;
  value: ReactNode;
  hint?: ReactNode;
  icon?: ReactNode;
  tone?: StatTone;
  loading?: boolean;
  className?: string;
}

export function StatCard({
  label,
  value,
  hint,
  icon,
  tone = "neutral",
  loading = false,
  className,
}: StatCardProps) {
  const toneClass =
    tone === "danger"
      ? "bg-destructive/10 text-destructive"
      : tone === "warning"
        ? "bg-warning/10 text-warning"
        : "bg-muted text-muted-foreground";

  return (
    <Card className={className}>
      <CardHeader>
        <p className="text-sm text-muted-foreground">{label}</p>
        {loading ? (
          <Skeleton className="mt-1 h-7 w-28" />
        ) : (
          <div className="font-heading text-2xl font-semibold tracking-tight tabular-nums text-foreground">
            {value}
          </div>
        )}
        {hint !== undefined && hint !== "" ? (
          <p className="text-xs text-muted-foreground">{hint}</p>
        ) : null}
        {icon !== undefined ? (
          <CardAction>
            <div
              className={cn(
                "flex size-8 items-center justify-center rounded-xl [&_svg]:size-4",
                toneClass,
              )}
            >
              {icon}
            </div>
          </CardAction>
        ) : null}
      </CardHeader>
    </Card>
  );
}

import { Progress as ProgressPrimitive } from "@base-ui/react/progress"
import { cn } from "cn"

export type ProgressTone = "default" | "primary" | "accent" | "success" | "warning" | "danger"

/** Returns a semantic tone based on a 0–100 usage percentage */
export function usageTone(pct: number): ProgressTone {
  if (pct >= 90) return "danger"
  if (pct >= 75) return "warning"
  return "default"
}

const toneIndicatorClass: Record<ProgressTone, string> = {
  default: "bg-primary",
  primary: "bg-primary",
  accent:  "bg-blue-500 dark:bg-blue-400",
  success: "bg-green-500 dark:bg-green-400",
  warning: "bg-yellow-500 dark:bg-yellow-400",
  danger:  "bg-destructive",
}

type ProgressProps = ProgressPrimitive.Root.Props & {
  tone?: ProgressTone
  /** Visual height: "default" = 8px, "sm" = 4px */
  size?: "default" | "sm"
  /** Accessible label forwarded to ProgressLabel */
  label?: string
}

function Progress({
  className,
  children,
  value,
  tone = "default",
  size = "default",
  label,
  ...props
}: ProgressProps) {
  return (
    <ProgressPrimitive.Root
      value={value}
      data-slot="progress"
      className={cn("flex flex-wrap gap-3", className)}
      {...props}
    >
      {label && <ProgressLabel>{label}</ProgressLabel>}
      {children}
      <ProgressTrack size={size}>
        <ProgressIndicator tone={tone} />
      </ProgressTrack>
    </ProgressPrimitive.Root>
  )
}

function ProgressTrack({
  className,
  size = "default",
  ...props
}: ProgressPrimitive.Track.Props & { size?: "default" | "sm" }) {
  return (
    <ProgressPrimitive.Track
      className={cn(
        "relative flex w-full items-center overflow-x-hidden rounded-2xl bg-muted",
        size === "sm" ? "h-1" : "h-2",
        className
      )}
      data-slot="progress-track"
      {...props}
    />
  )
}

function ProgressIndicator({
  className,
  tone = "default",
  ...props
}: ProgressPrimitive.Indicator.Props & { tone?: ProgressTone }) {
  return (
    <ProgressPrimitive.Indicator
      data-slot="progress-indicator"
      className={cn(
        "h-full transition-all",
        toneIndicatorClass[tone],
        className
      )}
      {...props}
    />
  )
}

function ProgressLabel({ className, ...props }: ProgressPrimitive.Label.Props) {
  return (
    <ProgressPrimitive.Label
      className={cn("text-sm font-medium", className)}
      data-slot="progress-label"
      {...props}
    />
  )
}

function ProgressValue({ className, ...props }: ProgressPrimitive.Value.Props) {
  return (
    <ProgressPrimitive.Value
      className={cn(
        "ml-auto text-sm text-muted-foreground tabular-nums",
        className
      )}
      data-slot="progress-value"
      {...props}
    />
  )
}

export {
  Progress,
  ProgressTrack,
  ProgressIndicator,
  ProgressLabel,
  ProgressValue,
}

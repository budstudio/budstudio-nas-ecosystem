import { mergeProps } from "@base-ui/react/merge-props"
import { useRender } from "@base-ui/react/use-render"
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "cn"

export type BadgeTone =
  | "default"
  | "primary"
  | "success"
  | "warning"
  | "danger"
  | "info"
  | "accent"
  | "neutral"
  | "outline"

const badgeVariants = cva(
  "group/badge inline-flex h-5 w-fit shrink-0 items-center justify-center gap-1 overflow-hidden rounded-2xl border border-transparent px-2 py-0.5 text-xs font-medium whitespace-nowrap transition-all focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 has-data-[icon=inline-end]:pr-1.5 has-data-[icon=inline-start]:pl-1.5 aria-invalid:border-destructive aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 [&>svg]:pointer-events-none [&>svg]:size-3!",
  {
    variants: {
      variant: {
        default:  "bg-primary text-primary-foreground [a]:hover:bg-primary/80",
        secondary: "bg-secondary text-secondary-foreground [a]:hover:bg-secondary/80",
        destructive:
          "bg-destructive/10 text-destructive focus-visible:ring-destructive/20 dark:bg-destructive/20 dark:focus-visible:ring-destructive/40 [a]:hover:bg-destructive/20",
        outline:  "border-border text-foreground [a]:hover:bg-muted [a]:hover:text-muted-foreground",
        ghost:    "hover:bg-muted hover:text-muted-foreground dark:hover:bg-muted/50",
        link:     "text-primary underline-offset-4 hover:underline",
        /* ── Tone-mapped variants ── */
        success:  "bg-green-100 text-green-800 dark:bg-green-900/30 dark:text-green-400",
        warning:  "bg-yellow-100 text-yellow-800 dark:bg-yellow-900/30 dark:text-yellow-400",
        danger:   "bg-destructive/10 text-destructive dark:bg-destructive/20",
        info:     "bg-blue-100 text-blue-800 dark:bg-blue-900/30 dark:text-blue-400",
        accent:   "bg-accent text-accent-foreground",
        neutral:  "bg-muted text-muted-foreground",
        primary:  "bg-primary text-primary-foreground",
      },
    },
    defaultVariants: {
      variant: "default",
    },
  }
)

/** Map a semantic `tone` to a variant name */
function toneToVariant(tone: BadgeTone | undefined): string {
  if (!tone || tone === "default") return "default"
  if (tone === "outline")  return "outline"
  if (tone === "neutral")  return "neutral"
  if (tone === "primary")  return "primary"
  if (tone === "accent")   return "accent"
  if (tone === "success")  return "success"
  if (tone === "warning")  return "warning"
  if (tone === "danger")   return "danger"
  if (tone === "info")     return "info"
  return "default"
}

type BadgeProps = useRender.ComponentProps<"span"> &
  VariantProps<typeof badgeVariants> & {
    /** Semantic colour tone — maps to a visual variant */
    tone?: BadgeTone
  }

function Badge({
  className,
  variant,
  tone,
  render,
  ...props
}: BadgeProps) {
  const resolvedVariant = tone ? toneToVariant(tone) : (variant ?? "default")
  return useRender({
    defaultTagName: "span",
    props: mergeProps<"span">(
      { className: cn(badgeVariants({ variant: resolvedVariant as BadgeProps["variant"] }), className) },
      props
    ),
    render,
    state: { slot: "badge", variant: resolvedVariant },
  })
}

export { Badge, badgeVariants }

import { cn } from "cn";

/**
 * Spinner - Simple loading spinner component.
 * 
 * Uses CSS animation for a rotating indicator.
 * Follows DESIGN.md token compliance (no hardcoded visual constants).
 */
export function Spinner({
  className,
  size = "md",
  ...props
}: Omit<React.ComponentPropsWithoutRef<"div">, "size"> & {
  size?: "sm" | "md" | "lg";
}) {
  const sizeMap = {
    sm: "w-4 h-4",
    md: "w-5 h-5",
    lg: "w-6 h-6",
  };

  return (
    <div
      className={cn(
        "inline-block align-middle",
        sizeMap[size],
        "spinner spinner-spin",
        className,
      )}
      {...props}
    >
      <svg
        aria-hidden="true"
        className="flex size-5 text-current"
        viewBox="0 0 24 24"
      >
        <circle
          cx="12"
          cy="12"
          r="10"
          className="opacity-25"
        />
        <path
          fill="currentColor"
          d="M4 12a8 8 0 018-8v8z"
        />
      </svg>
    </div>
  );
}

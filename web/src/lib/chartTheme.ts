export interface ChartPalette {
  text: string;
  muted: string;
  grid: string;
  rx: string;
  tx: string;
  read: string;
  write: string;
  primary: string;
  accent: string;
  danger: string;
  success: string;
  tooltipBg: string;
  tooltipBorder: string;
}

let probeCtx: CanvasRenderingContext2D | null | undefined;

function getProbeContext(): CanvasRenderingContext2D | null {
  if (probeCtx !== undefined) {
    return probeCtx;
  }
  if (typeof document === "undefined") {
    probeCtx = null;
    return probeCtx;
  }
  const canvas = document.createElement("canvas");
  canvas.width = 1;
  canvas.height = 1;
  probeCtx = canvas.getContext("2d", { willReadFrequently: true });
  return probeCtx;
}

/**
 * Resolves any CSS color (including oklch tokens) into an rgb()/rgba() string.
 * ECharts/zrender parses rgb() reliably for opacity, gradients and emphasis states.
 */
function resolveToRgb(cssColor: string): string {
  const ctx = getProbeContext();
  if (ctx === null) {
    return cssColor;
  }
  ctx.clearRect(0, 0, 1, 1);
  ctx.fillStyle = "#000000";
  ctx.fillStyle = cssColor;
  ctx.fillRect(0, 0, 1, 1);
  const [r, g, b, a] = ctx.getImageData(0, 0, 1, 1).data;
  if (
    r === undefined ||
    g === undefined ||
    b === undefined ||
    a === undefined
  ) {
    return cssColor;
  }
  return a === 255
    ? `rgb(${r}, ${g}, ${b})`
    : `rgba(${r}, ${g}, ${b}, ${(a / 255).toFixed(3)})`;
}

function readToken(
  style: CSSStyleDeclaration,
  name: string,
  fallback: string,
): string {
  const value = style.getPropertyValue(name).trim();
  const resolved =
    value === "" ? style.getPropertyValue(fallback).trim() : value;
  return resolveToRgb(resolved === "" ? "#888888" : resolved);
}

/**
 * Reads the active shadcn theme tokens from the document root so canvas charts
 * match the current light/dark mode without hardcoded colors.
 */
export function readChartPalette(): ChartPalette {
  if (typeof window === "undefined" || typeof document === "undefined") {
    return {
      text: "rgb(23, 23, 23)",
      muted: "rgb(115, 115, 115)",
      grid: "rgb(229, 229, 229)",
      rx: "rgb(115, 115, 115)",
      tx: "rgb(23, 23, 23)",
      read: "rgb(115, 115, 115)",
      write: "rgb(23, 23, 23)",
      primary: "rgb(27, 122, 68)",
      accent: "rgb(115, 115, 115)",
      danger: "rgb(217, 45, 32)",
      success: "rgb(18, 183, 106)",
      tooltipBg: "rgb(255, 255, 255)",
      tooltipBorder: "rgb(229, 229, 229)",
    };
  }
  const style = getComputedStyle(document.documentElement);
  return {
    text: readToken(style, "--foreground", "--popover-foreground"),
    muted: readToken(style, "--muted-foreground", "--foreground"),
    grid: readToken(style, "--border", "--muted"),
    rx: readToken(style, "--chart-2", "--foreground"),
    tx: readToken(style, "--foreground", "--chart-4"),
    read: readToken(style, "--chart-2", "--foreground"),
    write: readToken(style, "--foreground", "--chart-4"),
    primary: readToken(style, "--primary", "--foreground"),
    accent: readToken(style, "--chart-3", "--muted-foreground"),
    danger: readToken(style, "--destructive", "--foreground"),
    success: readToken(style, "--success", "--primary"),
    tooltipBg: readToken(style, "--popover", "--background"),
    tooltipBorder: readToken(style, "--border", "--muted"),
  };
}

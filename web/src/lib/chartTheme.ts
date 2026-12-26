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

function requireCssTriplet(style: CSSStyleDeclaration, name: string): string {
  const value = style.getPropertyValue(name).trim();
  if (value === "") {
    throw new Error(`Missing CSS color variable ${name}`);
  }
  return value;
}

function toRgb(style: CSSStyleDeclaration, name: string): string {
  return `rgb(${requireCssTriplet(style, name)})`;
}

/**
 * ECharts paints on canvas and cannot resolve CSS variables by itself, so the
 * palette is read once from the document tokens and refreshed whenever the
 * theme or branding changes. The design tokens stay the single source of truth.
 */
export function readChartPalette(): ChartPalette {
  const style = getComputedStyle(document.documentElement);
  return {
    text: toRgb(style, "--body"),
    muted: toRgb(style, "--muted"),
    grid: toRgb(style, "--border"),
    rx: toRgb(style, "--chart-rx"),
    tx: toRgb(style, "--chart-tx"),
    read: toRgb(style, "--chart-rx"),
    write: toRgb(style, "--chart-write"),
    primary: toRgb(style, "--foreground"),
    accent: toRgb(style, "--accent"),
    danger: toRgb(style, "--danger"),
    success: toRgb(style, "--success"),
    tooltipBg: toRgb(style, "--surface"),
    tooltipBorder: toRgb(style, "--border"),
  };
}

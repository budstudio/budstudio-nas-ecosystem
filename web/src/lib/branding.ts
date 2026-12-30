import { brandingAssetUrl } from "@/lib/api";
import type { Branding, ThemeMode } from "@/types/api";

export const FALLBACK_BRANDING: Branding = {
  name: "NAS",
  tagline: "Armazenamento e colaboração",
  logos: {},
  colors: {},
  typography: {},
  defaultTheme: "light",
};

/**
 * Branding colors are decorative only: they feed the hero mesh gradient and
 * the logo tile. Structural chrome stays on the Geist ink/canvas ladder.
 */
export const BRANDABLE_COLOR_KEYS = ["primary", "accent"] as const;

const DEFAULT_FONT_SANS =
  '"Inter Variable", Inter, ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif';
const DEFAULT_FONT_MONO =
  '"Geist Mono Variable", "Geist Mono", ui-monospace, SFMono-Regular, Menlo, monospace';

/** Converts #rgb / #rrggbb into a space separated "r g b" triplet for CSS vars. */
export function hexToRgbTriplet(value: string): string | null {
  const hex = value.trim();
  const short = /^#([0-9a-fA-F]{3})$/.exec(hex);
  if (short?.[1] !== undefined) {
    const [r, g, b] = short[1];
    if (r === undefined || g === undefined || b === undefined) {
      return null;
    }
    return `${parseInt(r + r, 16)} ${parseInt(g + g, 16)} ${parseInt(b + b, 16)}`;
  }
  const long = /^#([0-9a-fA-F]{6})$/.exec(hex);
  if (long?.[1] !== undefined) {
    const digits = long[1];
    const r = parseInt(digits.slice(0, 2), 16);
    const g = parseInt(digits.slice(2, 4), 16);
    const b = parseInt(digits.slice(4, 6), 16);
    return `${r} ${g} ${b}`;
  }
  return null;
}

/** Returns only valid, safe brand color overrides keyed by branding color name. */
export function brandColorTriplets(
  colors: Record<string, string> | undefined,
): Record<string, string> {
  const out: Record<string, string> = {};
  if (!colors) {
    return out;
  }
  for (const key of BRANDABLE_COLOR_KEYS) {
    const raw = colors[key];
    if (raw === undefined) {
      continue;
    }
    const triplet = hexToRgbTriplet(raw);
    if (triplet !== null) {
      out[key] = triplet;
    }
  }
  return out;
}

function isSafeFont(value: string | undefined): value is string {
  return (
    value !== undefined &&
    value.trim() !== "" &&
    value.length <= 200 &&
    !/[;{}<>]/.test(value)
  );
}

export function resolveTheme(
  mode: ThemeMode,
  prefersDark: boolean,
): "dark" | "light" {
  if (mode === "system") {
    return prefersDark ? "dark" : "light";
  }
  return mode === "light" ? "light" : "dark";
}

export function normalizeThemeMode(
  value: string | null | undefined,
): ThemeMode | null {
  if (value === "dark" || value === "light" || value === "system") {
    return value;
  }
  return null;
}

/** Picks the logo for the active theme, falling back to the other variant. */
export function logoSrc(
  branding: Branding,
  theme: "dark" | "light",
): string | null {
  const preferred =
    theme === "dark" ? branding.logos.dark : branding.logos.light;
  const fallback =
    theme === "dark" ? branding.logos.light : branding.logos.dark;
  const ref = preferred ?? fallback;
  if (ref === undefined || ref === "") {
    return null;
  }
  return brandingAssetUrl(ref);
}

export function applyBrandingToDocument(
  branding: Branding,
  theme: "dark" | "light",
): void {
  const root = document.documentElement;
  root.classList.toggle("dark", theme === "dark");
  root.dataset.theme = theme;

  for (const key of BRANDABLE_COLOR_KEYS) {
    root.style.removeProperty(`--brand-${key}`);
  }
  const triplets = brandColorTriplets(branding.colors);
  for (const [key, triplet] of Object.entries(triplets)) {
    root.style.setProperty(`--brand-${key}`, triplet);
  }

  root.style.setProperty(
    "--font-sans",
    isSafeFont(branding.typography?.sans)
      ? branding.typography.sans
      : DEFAULT_FONT_SANS,
  );
  root.style.setProperty(
    "--font-mono",
    isSafeFont(branding.typography?.mono)
      ? branding.typography.mono
      : DEFAULT_FONT_MONO,
  );

  document.title = branding.name.trim() === "" ? "NAS" : branding.name;

  let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]');
  if (link === null) {
    link = document.createElement("link");
    link.rel = "icon";
    document.head.appendChild(link);
  }
  const faviconRef = branding.logos.favicon;
  link.href =
    faviconRef !== undefined && faviconRef !== ""
      ? brandingAssetUrl(faviconRef)
      : "/favicon.svg";
}

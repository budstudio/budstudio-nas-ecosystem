import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { readChartPalette, type ChartPalette } from "@/lib/chartTheme";
import {
  FALLBACK_BRANDING,
  applyBrandingToDocument,
  normalizeThemeMode,
  resolveTheme,
} from "@/lib/branding";
import type { Branding, ThemeMode } from "@/types/api";

const THEME_STORAGE_KEY = "nas-theme";
const BRANDING_QUERY_KEY = ["branding"] as const;

function readStoredTheme(): string | null {
  try {
    return window.localStorage.getItem(THEME_STORAGE_KEY);
  } catch {
    return null;
  }
}

function storeTheme(mode: ThemeMode): void {
  try {
    window.localStorage.setItem(THEME_STORAGE_KEY, mode);
  } catch {
    // Storage disabled: theme still applies for this tab.
  }
}

interface BrandingContextValue {
  branding: Branding;
  /** Resolved theme actually applied to the document. */
  theme: "dark" | "light";
  themePreference: ThemeMode;
  setThemePreference: (mode: ThemeMode) => void;
  toggleTheme: () => void;
  isLoading: boolean;
  /** ECharts palette resolved from the active CSS variables. */
  palette: ChartPalette;
}

const BrandingContext = createContext<BrandingContextValue | null>(null);

export function BrandingProvider({ children }: { children: ReactNode }) {
  const brandingQuery = useQuery<Branding>({
    queryKey: BRANDING_QUERY_KEY,
    queryFn: ({ signal }) => api.branding(signal),
    staleTime: 5 * 60 * 1000,
  });

  const branding = brandingQuery.data ?? FALLBACK_BRANDING;

  const initialStored = useRef<string | null>(readStoredTheme());
  const [pref, setPref] = useState<ThemeMode>(() => normalizeThemeMode(initialStored.current) ?? "light");
  const [systemDark, setSystemDark] = useState<boolean>(() => {
    return typeof window.matchMedia === "function" && window.matchMedia("(prefers-color-scheme: dark)").matches;
  });
  const appliedDefault = useRef(false);

  const theme = resolveTheme(pref, systemDark);

  useEffect(() => {
    if (appliedDefault.current || normalizeThemeMode(initialStored.current) !== null) {
      return;
    }
    if (brandingQuery.data !== undefined) {
      appliedDefault.current = true;
      setPref(normalizeThemeMode(brandingQuery.data.defaultTheme) ?? "dark");
    }
  }, [brandingQuery.data]);

  useEffect(() => {
    if (typeof window.matchMedia !== "function") {
      return;
    }
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    const onChange = (event: MediaQueryListEvent) => {
      setSystemDark(event.matches);
    };
    media.addEventListener("change", onChange);
    return () => {
      media.removeEventListener("change", onChange);
    };
  }, []);

  const [palette, setPalette] = useState<ChartPalette>(() => readChartPalette());

  useLayoutEffect(() => {
    applyBrandingToDocument(branding, theme);
    setPalette(readChartPalette());
  }, [branding, theme]);

  const setThemePreference = useCallback((mode: ThemeMode) => {
    setPref(mode);
    storeTheme(mode);
  }, []);

  const toggleTheme = useCallback(() => {
    const next: ThemeMode = theme === "dark" ? "light" : "dark";
    setPref(next);
    storeTheme(next);
  }, [theme]);

  const value = useMemo<BrandingContextValue>(
    () => ({
      branding,
      theme,
      themePreference: pref,
      setThemePreference,
      toggleTheme,
      isLoading: brandingQuery.isPending,
      palette,
    }),
    [branding, theme, pref, setThemePreference, toggleTheme, brandingQuery.isPending, palette],
  );

  return <BrandingContext.Provider value={value}>{children}</BrandingContext.Provider>;
}

// eslint-disable-next-line react-refresh/only-export-components
export function useBranding(): BrandingContextValue {
  const ctx = useContext(BrandingContext);
  if (ctx === null) {
    throw new Error("useBranding must be used within BrandingProvider");
  }
  return ctx;
}

// eslint-disable-next-line react-refresh/only-export-components
export function useChartPalette(): ChartPalette {
  return useBranding().palette;
}

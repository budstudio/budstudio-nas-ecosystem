/**
 * Public mount path of the SPA (Vite `base`). OMV's nginx serves its own webgui
 * at `/`, so the NAS panel lives under `/nas/` and every request path built in
 * the browser must be prefixed with this base.
 */
const rawBase = import.meta.env.BASE_URL === "" ? "/" : import.meta.env.BASE_URL;

export const BASE_PATH = rawBase.endsWith("/") ? rawBase.slice(0, -1) : rawBase;

/** Prefixes an application path with the public base (`/nas`). */
export function withBase(path: string): string {
  if (path.startsWith("http://") || path.startsWith("https://")) {
    return path;
  }
  const normalized = path.startsWith("/") ? path : `/${path}`;
  if (BASE_PATH === "" || BASE_PATH === "/") {
    return normalized;
  }
  return `${BASE_PATH}${normalized}`;
}

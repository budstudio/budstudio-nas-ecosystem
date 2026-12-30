import { fileURLToPath, URL } from "node:url";
import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";

const BASE = "/nas/";

/**
 * Dev/preview helper: Vite refuses to serve the base without a trailing slash.
 * Redirect `/nas`, `/nas?...` and `/` to `/nas/` so the SPA deep links work.
 */
function baseRedirect(): Plugin {
  const clean = BASE.slice(0, -1);
  const handler = (
    req: { url?: string | undefined },
    res: {
      statusCode: number;
      setHeader: (name: string, value: string) => void;
      end: () => void;
    },
    next: () => void,
  ) => {
    const url = req.url ?? "";
    const qIndex = url.indexOf("?");
    const pathname = qIndex >= 0 ? url.slice(0, qIndex) : url;
    const query = qIndex >= 0 ? url.slice(qIndex) : "";
    if (pathname === clean || pathname === "/") {
      res.statusCode = 302;
      res.setHeader("Location", `${BASE}${query}`);
      res.end();
      return;
    }
    next();
  };
  return {
    name: "nas-base-redirect",
    configureServer(server) {
      server.middlewares.use(handler);
    },
    configurePreviewServer(server) {
      server.middlewares.use(handler);
    },
  };
}

export default defineConfig({
  base: BASE,
  plugins: [react(), baseRedirect()],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  worker: {
    format: "es",
  },
  build: {
    outDir: "dist",
    sourcemap: false,
    rollupOptions: {
      output: {
        manualChunks: {
          echarts: ["echarts"],
          vendor: ["react", "react-dom", "react-router-dom", "@tanstack/react-query"],
        },
      },
    },
  },
  server: {
    port: 5173,
    proxy: {
      // Vite strips the base in dev; keep both prefixes so `/nas/api` works
      // whether the proxy middleware sees the raw or the base-stripped path.
      "/nas/api": {
        target: "http://192.168.100.76:9100",
        changeOrigin: true,
        rewrite: (path) => path.replace(/^\/nas/, ""),
      },
      "/api": {
        target: "http://192.168.100.76:9100",
        changeOrigin: true,
      },
    },
  },
});

import { fileURLToPath, URL } from "node:url";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig({
  base: "/nas/",
  plugins: [react()],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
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
        changeOrigin: false,
        rewrite: (path) => path.replace(/^\/nas/, ""),
      },
      "/api": {
        target: "http://192.168.100.76:9100",
        changeOrigin: false,
      },
    },
  },
});

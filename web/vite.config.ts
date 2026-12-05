import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

declare const process: { env: Record<string, string | undefined> }; // no @types/node here

// Built into the Go binary's embedded web/ tree and served at /next/ by rux serve.
// In dev, `npm run dev` proxies the API to a running rux serve (RUX_API overrides it, e.g. the
// mock authority in scripts/mock-api.mjs: RUX_API=http://127.0.0.1:7790 npm run dev).
export default defineConfig({
  base: "/next/",
  plugins: [react()],
  build: {
    outDir: "../internal/rux/web/next",
    emptyOutDir: true,
    sourcemap: false,
    chunkSizeWarningLimit: 1500,
  },
  server: {
    proxy: { "/api": { target: process.env.RUX_API || "http://127.0.0.1:7700", changeOrigin: false, ws: true } },
  },
});

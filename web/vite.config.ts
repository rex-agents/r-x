import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// Built into the Go binary's embedded web/ tree and served at /next/ by rux serve.
// In dev, `npm run dev` proxies the API to a running rux serve.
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
    proxy: { "/api": { target: "http://127.0.0.1:7700", changeOrigin: false, ws: true } },
  },
});

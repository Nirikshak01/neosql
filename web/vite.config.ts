import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import path from "path";

export default defineConfig({
  plugins: [react()],
  build: {
    outDir: path.resolve(__dirname, "../internal/server/webdist"),
    emptyOutDir: true,
    sourcemap: false,
    rollupOptions: {
      maxParallelFileOps: 2,
    },
  },
  server: {
    proxy: {
      "/api": "http://127.0.0.1:7777",
      "/embed.js": "http://127.0.0.1:7777",
    },
  },
});

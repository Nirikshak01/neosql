import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import path from "path";

export default defineConfig({
  plugins: [react()],
  define: {
    "process.env.NODE_ENV": JSON.stringify("production"),
  },
  build: {
    outDir: path.resolve(__dirname, "../internal/server/webdist"),
    emptyOutDir: false,
    lib: {
      entry: path.resolve(__dirname, "src/embed/embed.tsx"),
      name: "EmberEmbed",
      formats: ["iife"],
      fileName: () => "embed.js",
    },
  },
});

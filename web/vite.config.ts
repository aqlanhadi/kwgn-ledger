import { fileURLToPath, URL } from "node:url";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// The build lands inside the Go package, which embeds it into the binary.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  // One bundle (about 160 KB gzipped) is fine for an app served from your own machine or the hub.
  build: { outDir: "../internal/web/dist", emptyOutDir: true, chunkSizeWarningLimit: 800 },
  server: { proxy: { "/api": process.env.KWGN_API ?? "http://127.0.0.1:8484" } },
});

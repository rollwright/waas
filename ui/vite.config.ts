import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The build goes where the Go binary embeds it; in development the API is
// a waas-ui on :8080 (waas-ui --database-url memory --keys-dir ...).
export default defineConfig({
  plugins: [react()],
  build: { outDir: "../internal/ui/web/dist", emptyOutDir: true },
  server: { proxy: { "/api": "http://localhost:8080" } },
});

import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

const api = process.env.INBOX_API_URL ?? "http://localhost:8080";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    port: 5174,
    proxy: Object.fromEntries(
      ["/v1", "/oauth", "/.well-known", "/mcp", "/llms.txt", "/openapi.json"].map((path) => [
        path,
        api,
      ]),
    ),
  },
  build: { outDir: "../internal/web/dist", emptyOutDir: true },
  test: {
    environment: "jsdom",
    setupFiles: ["src/test-setup.ts"],
    restoreMocks: true,
    unstubGlobals: true,
  },
});

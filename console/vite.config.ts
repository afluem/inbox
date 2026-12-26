import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import type { Plugin } from "vite";
import { defineConfig } from "vitest/config";

const api = process.env.INBOX_API_URL ?? "http://localhost:8080";

/** Has the browser fetch the font of the text with the page, before the stylesheet names it. */
const preloadFont = (): Plugin => ({
  name: "preload-font",
  transformIndexHtml: {
    order: "post",
    handler: (_, { bundle }) =>
      Object.keys(bundle ?? {})
        .filter((file) => /geist-latin-wght-normal.*\.woff2$/.test(file))
        .map((file) => ({
          tag: "link",
          attrs: {
            rel: "preload",
            as: "font",
            type: "font/woff2",
            href: `/${file}`,
            crossorigin: "",
          },
          injectTo: "head" as const,
        })),
  },
});

export default defineConfig({
  plugins: [react(), tailwindcss(), preloadFont()],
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

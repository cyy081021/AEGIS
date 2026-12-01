import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { fileURLToPath } from "node:url";
import { readFileSync } from "node:fs";
import { gateway } from "./gateway.mjs";
const root = fileURLToPath(new URL(".", import.meta.url));
const measured = JSON.parse(
  readFileSync(
    new URL(
      "../docs/verification/v0.6-preview/public-query-benchmark.json",
      import.meta.url,
    ),
    "utf8",
  ),
);
const attach = (server) => {
  server.middlewares.use(gateway(process.env.AEGIS_API_ORIGIN));
};
export default defineConfig({
  define: {
    __QUERY_BENCHMARK__: JSON.stringify(
      measured.cells.map(
        ({ route, concurrency, round, count, p50, p95, p99, rps }) => ({
          route,
          concurrency,
          round,
          count,
          p50,
          p95,
          p99,
          rps,
        }),
      ),
    ),
  },
  plugins: [
    react(),
    {
      name: "aegis-loopback",
      configureServer: attach,
      configurePreviewServer: attach,
    },
  ],
  server: { host: "127.0.0.1", fs: { strict: true, allow: [root] } },
  preview: {
    host: "127.0.0.1",
    headers: {
      "Referrer-Policy": "no-referrer",
      "X-Content-Type-Options": "nosniff",
      "Content-Security-Policy":
        "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'",
    },
  },
  test: { include: ["src/**/*.test.ts", "src/**/*.test.tsx"] },
});

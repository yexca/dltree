import path from "node:path";
import react from "@vitejs/plugin-react";
import { defineConfig, type PluginOption } from "vite";

// Given only a URL, Vite's proxy rewrites Host to it. The server refuses a write
// whose Origin does not match its Host, so the browser's Host has to reach it.
const backend = { target: "http://127.0.0.1:7648", changeOrigin: false };

export default defineConfig(async ({ command }) => {
  const plugins: PluginOption[] = [react()];
  // The mock is a dev-server plugin only: it is imported here, never from src/,
  // so it cannot reach the production bundle.
  const mock = command === "serve" && process.env.VITE_MOCK === "1";
  if (mock) {
    const { mockAdminApi } = await import("./mock/plugin.ts");
    plugins.push(mockAdminApi());
  }
  return {
    plugins,
    resolve: {
      alias: {
        "@": path.resolve(import.meta.dirname, "./src"),
      },
    },
    server: {
      host: "127.0.0.1",
      port: 5173,
      proxy: mock
        ? undefined
        : {
            "/api": backend,
            "/work-index": backend,
          },
    },
    build: {
      rolldownOptions: {
        output: {
          codeSplitting: {
            groups: [
              {
                name: "vendor",
                test: /[\\/]node_modules[\\/](react|react-dom|scheduler|i18next|react-i18next|html-parse-stringify|void-elements|use-sync-external-store|tailwind-merge)[\\/]/,
              },
            ],
          },
        },
      },
    },
  };
});

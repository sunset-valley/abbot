import react from "@vitejs/plugin-react";
import { loadEnv } from "vite";
import { defineConfig } from "vitest/config";

// In development Vite serves the app and forwards server routes to the Go
// server, so the browser sees one origin just like in production.
// BOT_DEV_SERVER points it at a server on another port, to run a second
// instance beside the usual one.
export default defineConfig(({ mode }) => {
  const server =
    loadEnv(mode, ".", "BOT_").BOT_DEV_SERVER ?? "http://127.0.0.1:8091";
  return {
    plugins: [react()],
    server: {
      proxy: {
        "/api": { target: server, ws: true },
        "/healthz": server,
      },
    },
    test: {
      environment: "jsdom",
      setupFiles: ["./src/test-setup.ts"],
    },
  };
});

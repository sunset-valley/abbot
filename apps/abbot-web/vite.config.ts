import react from "@vitejs/plugin-react";
import { fileURLToPath } from "node:url";
import { defineConfig, loadEnv, type ProxyOptions } from "vite";

const appRoot = fileURLToPath(new URL(".", import.meta.url));
const repositoryRoot = fileURLToPath(new URL("../..", import.meta.url));

/** Dev-server proxy: same paths the production static host forwards. */
export function developmentProxy(
  env: Record<string, string>,
): Record<string, ProxyOptions> {
  const teamhub = env.TEAMHUB_BASE_URL || "http://127.0.0.1:8080";
  const documentRuntime =
    env.TEAMHUB_DOCUMENT_RUNTIME_URL || "http://127.0.0.1:4321";
  const agentService = env.TEAMHUB_NODE_SERVICES_URL || "http://127.0.0.1:4319";
  return {
    "/v0": { changeOrigin: true, target: teamhub, ws: true, xfwd: true },
    "/api/agent/": { changeOrigin: true, target: teamhub, xfwd: true },
    "/document-collaboration": {
      changeOrigin: true,
      target: documentRuntime,
      ws: true,
    },
    "/install/": { changeOrigin: true, target: agentService },
  };
}

export default defineConfig(({ command, mode }) => {
  const env = loadEnv(mode, repositoryRoot, "");
  const port = Number(process.env.PORT ?? env.PORT ?? 3000);
  const allowedHosts = ["127.0.0.1", "localhost"].concat(
    (env.WEB_ALLOWED_DEV_HOSTS ?? "")
      .split(",")
      .map((h) => h.trim())
      .filter(Boolean),
  );
  return {
    root: appRoot,
    envDir: repositoryRoot,
    plugins: [react()],
    resolve: {
      alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) },
    },
    build: {
      chunkSizeWarningLimit: 1_000,
      license: { fileName: "third-party-licenses.md" },
      manifest: command === "build",
    },
    server: {
      host: "127.0.0.1",
      port: Number.isInteger(port) ? port : 3000,
      strictPort: true,
      allowedHosts,
      proxy: developmentProxy(env),
    },
  };
});

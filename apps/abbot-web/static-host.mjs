// Abbot web static host.
//
// Serves the built SPA from ./dist and forwards API, collaboration and
// Computer paths to their upstream services, so a browser (or a Computer)
// only ever needs the one web origin. Listens on HOST:PORT; HOST may be a
// comma-separated list.
import { createServer, request as httpRequest } from "node:http";
import { extname } from "node:path";
import process from "node:process";
import { fileURLToPath, pathToFileURL, URL } from "node:url";

import Negotiator from "negotiator";
import sirv from "sirv";

const SERVICE = "abbot-web";
const READY_PROBE_TIMEOUT_MS = 2_000;
const ENCODINGS = ["br", "gzip", "identity"];

/** Paths that never fall back to index.html. */
const RESERVED_PREFIXES = [
  "/api/agent",
  "/assets",
  "/document-collaboration",
  "/healthz",
  "/install",
  "/internal",
  "/readyz",
  "/v0",
  "/v1",
];

/** Upstreams keyed by path prefix; an unset target leaves the path local. */
export function serviceProxyRoutes(env) {
  const agentService = env.TEAMHUB_NODE_SERVICES_URL;
  return {
    "/v0": env.TEAMHUB_BASE_URL,
    "/api/agent": env.TEAMHUB_BASE_URL,
    "/document-collaboration": env.TEAMHUB_DOCUMENT_RUNTIME_URL,
    "/install": agentService,
    "/v1/runner-gateway": agentService,
    "/v1/local-mcp-relay": agentService,
    "/v1/context-content": agentService,
  };
}

const matchesPrefix = (pathname, prefix) =>
  pathname === prefix || pathname.startsWith(`${prefix}/`);

export function createServiceProxy(routes) {
  const targets = Object.entries(routes)
    .filter(([, target]) => Boolean(target))
    .map(([prefix, target]) => [prefix, new URL(target)]);

  const targetFor = (url = "/") => {
    const pathname = url.split("?", 1)[0];
    return targets.find(([prefix]) => matchesPrefix(pathname, prefix))?.[1];
  };

  const open = (req, target) =>
    httpRequest({
      hostname: target.hostname,
      port: target.port,
      method: req.method,
      path: req.url,
      headers: {
        ...req.headers,
        host: target.host,
        "x-forwarded-for": req.socket.remoteAddress ?? "",
      },
    });

  return {
    /** Returns false when no upstream owns the path. */
    request(req, res) {
      const target = targetFor(req.url);
      if (!target) return false;
      const upstream = open(req, target);
      upstream.on("response", (reply) => {
        res.writeHead(
          reply.statusCode ?? 502,
          reply.statusMessage,
          reply.rawHeaders,
        );
        reply.pipe(res);
      });
      upstream.on("error", () => {
        if (!res.headersSent) res.statusCode = 502;
        res.end();
      });
      res.on("close", () => upstream.destroy());
      req.pipe(upstream);
      return true;
    },
    upgrade(req, socket, head) {
      const target = targetFor(req.url);
      if (!target) {
        socket.destroy();
        return;
      }
      const upstream = open(req, target);
      upstream.on("upgrade", (reply, upstreamSocket, upstreamHead) => {
        const lines = [
          `HTTP/1.1 101 ${reply.statusMessage ?? "Switching Protocols"}`,
        ];
        for (let i = 0; i < reply.rawHeaders.length; i += 2) {
          lines.push(`${reply.rawHeaders[i]}: ${reply.rawHeaders[i + 1]}`);
        }
        socket.write(`${lines.join("\r\n")}\r\n\r\n`);
        socket.write(upstreamHead);
        upstreamSocket.write(head);
        upstreamSocket.pipe(socket).pipe(upstreamSocket);
        upstreamSocket.on("error", () => socket.destroy());
        socket.on("close", () => upstreamSocket.destroy());
      });
      upstream.on("response", (reply) => {
        reply.resume();
        socket.end(
          `HTTP/1.1 ${reply.statusCode} ${reply.statusMessage}\r\nconnection: close\r\n\r\n`,
        );
      });
      upstream.on("error", () => socket.destroy());
      socket.on("error", () => upstream.destroy());
      upstream.end();
    },
  };
}

export async function probeTeamHub(teamHubBaseUrl) {
  try {
    const reply = await fetch(new URL("/healthz", teamHubBaseUrl), {
      redirect: "manual",
      signal: AbortSignal.timeout(READY_PROBE_TIMEOUT_MS),
    });
    await reply.body?.cancel();
    return reply.ok
      ? { statusCode: 200, body: { ok: true, service: SERVICE } }
      : {
          statusCode: 503,
          body: { ok: false, service: SERVICE, upstream: "teamhub" },
        };
  } catch {
    return {
      statusCode: 502,
      body: { ok: false, service: SERVICE, upstream: "teamhub" },
    };
  }
}

function cacheControl(pathname) {
  if (pathname.startsWith("/assets/"))
    return "public, max-age=31536000, immutable";
  return extname(pathname) === ".html" ? "no-store" : "no-cache";
}

function sendJson(req, res, statusCode, body) {
  res.statusCode = statusCode;
  res.setHeader("cache-control", "no-store");
  res.setHeader("content-type", "application/json; charset=utf-8");
  res.end(req.method === "HEAD" ? undefined : JSON.stringify(body));
}

function notFound(res) {
  res.statusCode = 404;
  res.setHeader("cache-control", "private, no-store");
  res.end();
}

function isSpaNavigation(req, pathname) {
  return (
    (req.headers.accept ?? "").includes("text/html") &&
    extname(pathname) === "" &&
    !RESERVED_PREFIXES.some((prefix) => matchesPrefix(pathname, prefix))
  );
}

export function createStaticHost({ root, teamHubBaseUrl } = {}) {
  const files = sirv(
    root ?? fileURLToPath(new URL("./dist", import.meta.url)),
    {
      brotli: true,
      gzip: true,
      etag: false, // fingerprinted assets never revalidate; html is no-store
      extensions: [],
      setHeaders(res, pathname) {
        res.setHeader("cache-control", cacheControl(pathname));
        if (pathname.startsWith("/assets/"))
          res.setHeader("access-control-allow-origin", "*");
      },
    },
  );

  // sirv picks an encoding by header order; negotiate q-values ourselves.
  const serve = (req, res, next) => {
    const original = req.headers["accept-encoding"];
    const encoding =
      new Negotiator(req).encoding(ENCODINGS, { preferred: ENCODINGS }) ??
      "identity";
    req.headers["accept-encoding"] = encoding === "identity" ? "" : encoding;
    files(req, res, next);
    if (original === undefined) delete req.headers["accept-encoding"];
    else req.headers["accept-encoding"] = original;
  };

  return async function staticHost(req, res) {
    let pathname;
    try {
      pathname = decodeURI(
        new URL(req.url ?? "/", "http://localhost").pathname,
      );
    } catch {
      notFound(res);
      return;
    }
    res.setHeader(
      "content-security-policy",
      "base-uri 'self'; frame-ancestors 'none'; object-src 'none'",
    );
    res.setHeader("referrer-policy", "same-origin");
    res.setHeader("x-content-type-options", "nosniff");
    res.setHeader("x-frame-options", "DENY");

    if (req.method !== "GET" && req.method !== "HEAD") return notFound(res);
    if (pathname === "/healthz")
      return sendJson(req, res, 200, { ok: true, service: SERVICE });
    if (pathname === "/readyz") {
      const result = teamHubBaseUrl
        ? await probeTeamHub(teamHubBaseUrl)
        : { statusCode: 200, body: { ok: true, service: SERVICE } };
      if (!res.writableEnded)
        sendJson(req, res, result.statusCode, result.body);
      return;
    }

    serve(req, res, () => {
      if (!isSpaNavigation(req, pathname)) return notFound(res);
      const url = req.url;
      req.url = "/index.html";
      serve(req, res, () => notFound(res));
      req.url = url;
    });
  };
}

export async function listenOnHosts(makeServer, port, hosts) {
  const servers = [];
  for (const host of hosts
    .split(",")
    .map((h) => h.trim())
    .filter(Boolean)) {
    const server = makeServer();
    try {
      await new Promise((resolve, reject) => {
        server.once("error", reject);
        server.listen(port, host, () => {
          server.off("error", reject);
          resolve();
        });
      });
    } catch (error) {
      await Promise.all(
        servers.map((s) => new Promise((r) => s.close(() => r()))),
      );
      throw error;
    }
    servers.push(server);
  }
  return servers;
}

const isMain =
  process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url;

if (isMain) {
  const port = Number(process.env.PORT ?? 3000);
  const staticHost = createStaticHost({
    teamHubBaseUrl: process.env.TEAMHUB_BASE_URL,
  });
  const proxy = createServiceProxy(serviceProxyRoutes(process.env));
  listenOnHosts(
    () => {
      const server = createServer((req, res) => {
        if (!proxy.request(req, res)) void staticHost(req, res);
      });
      server.on("upgrade", proxy.upgrade);
      return server;
    },
    port,
    process.env.HOST || "0.0.0.0",
  ).then(
    () =>
      process.stdout.write(`Abbot web listening on http://localhost:${port}\n`),
    (error) => {
      process.stderr.write(`Abbot web cannot listen: ${error.message}\n`);
      process.exit(1);
    },
  );
}

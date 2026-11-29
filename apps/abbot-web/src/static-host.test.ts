// @vitest-environment node
import { mkdtempSync, mkdirSync, writeFileSync } from "node:fs";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { createServiceProxy, createStaticHost } from "../static-host.mjs";

let server: Server;
let upstream: Server;
let base: string;

beforeAll(async () => {
  const root = mkdtempSync(join(tmpdir(), "abbot-web-"));
  writeFileSync(join(root, "index.html"), "<html>app</html>");
  mkdirSync(join(root, "assets"));
  writeFileSync(join(root, "assets", "a.js"), "console.log(1)");

  upstream = createServer((req, res) => res.end(`upstream:${req.url}`));
  await new Promise<void>((r) => upstream.listen(0, "127.0.0.1", r));
  const upstreamUrl = `http://127.0.0.1:${(upstream.address() as AddressInfo).port}`;

  const host = createStaticHost({ root });
  const proxy = createServiceProxy({ "/v0": upstreamUrl });
  server = createServer((req, res) => {
    if (!proxy.request(req, res)) void host(req, res);
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});

afterAll(() => {
  server.close();
  upstream.close();
});

const html = { headers: { accept: "text/html" } };

describe("static host", () => {
  it("answers health checks", async () => {
    const res = await fetch(`${base}/healthz`);
    expect(await res.json()).toEqual({ ok: true, service: "abbot-web" });
  });

  it("falls back to index.html for SPA navigation", async () => {
    const res = await fetch(`${base}/t/abc/chat`, html);
    expect(res.status).toBe(200);
    expect(await res.text()).toBe("<html>app</html>");
    expect(res.headers.get("x-frame-options")).toBe("DENY");
  });

  it("does not fall back for reserved paths or missing files", async () => {
    expect((await fetch(`${base}/install/x`, html)).status).toBe(404);
    expect((await fetch(`${base}/assets/missing.js`)).status).toBe(404);
  });

  it("serves fingerprinted assets as immutable", async () => {
    const res = await fetch(`${base}/assets/a.js`);
    expect(res.headers.get("cache-control")).toContain("immutable");
  });

  it("forwards API paths upstream", async () => {
    const res = await fetch(`${base}/v0/session?x=1`);
    expect(await res.text()).toBe("upstream:/v0/session?x=1");
  });
});

import { mkdir, mkdtemp, readdir, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { afterEach, expect, it } from "vitest";
import { renameUnlessCancelled } from "./fs-retry.js";

const roots: string[] = [];
afterEach(async () => {
  await Promise.all(
    roots.splice(0).map((p) => rm(p, { recursive: true, force: true })),
  );
});

it("fails at once on a rename error", async () => {
  const failure = Object.assign(new Error("EPERM"), { code: "EPERM" });
  let calls = 0;
  await expect(
    renameUnlessCancelled("a.partial", "a", {
      rename: async () => {
        calls++;
        throw failure;
      },
    }),
  ).rejects.toBe(failure);
  expect(calls).toBe(1);
});

it("does not move a file when already aborted", async () => {
  const root = await mkdtemp(path.join(tmpdir(), "linger-rename-"));
  roots.push(root);
  const from = path.join(root, "kit.partial");
  const to = path.join(root, "kit");
  await writeFile(from, "verified bytes");
  const reason = new Error("Installation cancelled.");

  await expect(
    renameUnlessCancelled(from, to, { signal: AbortSignal.abort(reason) }),
  ).rejects.toBe(reason);
  expect(await readdir(root)).toEqual(["kit.partial"]);
});

it("renames a real folder under a non-ASCII path", async () => {
  const root = await mkdtemp(path.join(tmpdir(), "linger-rename-"));
  roots.push(root);
  const parent = path.join(root, "\u65b0\u5efa\u6587\u4ef6\u5939");
  await mkdir(path.join(parent, "v1.partial"), { recursive: true });
  await writeFile(path.join(parent, "v1.partial", "node"), "");
  await renameUnlessCancelled(
    path.join(parent, "v1.partial"),
    path.join(parent, "v1"),
  );
  expect(await readdir(parent)).toEqual(["v1"]);
});

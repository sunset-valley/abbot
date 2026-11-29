import { execFileSync } from "node:child_process";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { zstdCompressSync } from "node:zlib";
import { afterEach, describe, expect, it } from "vitest";

import { extractArchiveFallback } from "./archive.js";

const roots: string[] = [];

afterEach(async () => {
  await Promise.all(
    roots.splice(0).map((root) => rm(root, { recursive: true, force: true })),
  );
});

async function scratch(): Promise<string> {
  const dir = await mkdtemp(path.join(tmpdir(), "linger-archive-"));
  roots.push(dir);
  return dir;
}

describe("extractArchiveFallback", () => {
  it("extracts .tar.gz and .tar.zst archives with strip=1", async () => {
    const root = await scratch();
    const src = path.join(root, "src", "linger-source");
    await mkdir(path.join(src, "nested"), { recursive: true });
    await writeFile(path.join(src, "package.json"), '{"name":"linger"}\n');
    await writeFile(path.join(src, "nested", "marker.txt"), "ok\n");

    const tarPath = path.join(root, "source.tar");
    const tgzPath = path.join(root, "source.tar.gz");
    execFileSync("tar", [
      "-cf",
      tarPath,
      "-C",
      path.join(root, "src"),
      "linger-source",
    ]);
    execFileSync("tar", [
      "-czf",
      tgzPath,
      "-C",
      path.join(root, "src"),
      "linger-source",
    ]);
    const zstPath = path.join(root, "source.tar.zst");
    await writeFile(zstPath, zstdCompressSync(await readFile(tarPath)));

    const tgzOut = path.join(root, "tgz-out");
    await mkdir(tgzOut, { recursive: true });
    await extractArchiveFallback(tgzPath, tgzOut, { strip: 1 });
    expect(await readFile(path.join(tgzOut, "package.json"), "utf8")).toBe(
      '{"name":"linger"}\n',
    );
    expect(
      await readFile(path.join(tgzOut, "nested", "marker.txt"), "utf8"),
    ).toBe("ok\n");

    const zstOut = path.join(root, "zst-out");
    await mkdir(zstOut, { recursive: true });
    await extractArchiveFallback(zstPath, zstOut, { strip: 1 });
    expect(await readFile(path.join(zstOut, "package.json"), "utf8")).toBe(
      '{"name":"linger"}\n',
    );
    expect(
      await readFile(path.join(zstOut, "nested", "marker.txt"), "utf8"),
    ).toBe("ok\n");
  });

  it("rejects unsupported archive extensions", async () => {
    const root = await scratch();
    const file = path.join(root, "bundle.7z");
    await writeFile(file, "bytes");
    await expect(
      extractArchiveFallback(file, root, { strip: 1 }),
    ).rejects.toThrow(/Unsupported archive format: bundle\.7z/);
  });
});

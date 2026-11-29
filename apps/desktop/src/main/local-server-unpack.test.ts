import { execFileSync } from "node:child_process";
import { mkdir, readFile, symlink, writeFile } from "node:fs/promises";
import path from "node:path";
import { zstdCompressSync } from "node:zlib";

import { describe, expect, it, vi } from "vitest";

import { unpackArchive } from "./local-server.js";
import { tempDirectory } from "./test-support.js";

const enoent = (command: string): NodeJS.ErrnoException =>
  Object.assign(new Error(`spawn ${command} ENOENT`), {
    code: "ENOENT",
    errno: -4058,
  });

describe("unpackArchive", () => {
  it("falls back to pure-Node extraction when tar is missing (ENOENT)", async () => {
    const root = tempDirectory();
    const src = path.join(root, "src", "top");
    await mkdir(src, { recursive: true });
    await writeFile(path.join(src, "hello.txt"), "world\n");

    const tarFile = path.join(root, "pkg.tar");
    const tgzFile = path.join(root, "pkg.tar.gz");
    execFileSync("tar", ["-cf", tarFile, "-C", path.join(root, "src"), "top"]);
    execFileSync("tar", ["-czf", tgzFile, "-C", path.join(root, "src"), "top"]);
    const zstFile = path.join(root, "pkg.tar.zst");
    await writeFile(zstFile, zstdCompressSync(await readFile(tarFile)));

    const onFallback = vi.fn();
    const missingTar = "/usr/bin/tar";
    const failEnoent = async () => {
      throw enoent(missingTar);
    };

    const tgzOut = path.join(root, "out-tgz");
    await unpackArchive(tgzFile, tgzOut, new AbortController().signal, {
      command: missingTar,
      runCommand: failEnoent,
      onFallback,
    });
    expect(await readFile(path.join(tgzOut, "hello.txt"), "utf8")).toBe(
      "world\n",
    );

    const zstOut = path.join(root, "out-zst");
    await unpackArchive(zstFile, zstOut, new AbortController().signal, {
      command: missingTar,
      runCommand: failEnoent,
      onFallback,
    });
    expect(await readFile(path.join(zstOut, "hello.txt"), "utf8")).toBe(
      "world\n",
    );

    expect(onFallback).toHaveBeenCalledTimes(2);
    expect(onFallback).toHaveBeenCalledWith(missingTar);
  });

  it("reports an actionable error when tar is missing and fallback fails", async () => {
    const root = tempDirectory();
    const archive = path.join(root, "bundle.bin");
    await writeFile(archive, "not-an-archive");
    const out = path.join(root, "out");
    await expect(
      unpackArchive(archive, out, new AbortController().signal, {
        command: "tar",
        runCommand: async () => {
          throw enoent("tar");
        },
      }),
    ).rejects.toThrow(
      /Failed to unpack bundle\.bin: tar was not found \(ENOENT\).*Install tar or reinstall Linger\./,
    );
  });

  it("rethrows non-ENOENT tar failures without running fallback", async () => {
    const root = tempDirectory();
    const archive = path.join(root, "pkg.tar.gz");
    await writeFile(archive, "corrupt");
    const out = path.join(root, "out");
    const fallback = vi.fn();

    await expect(
      unpackArchive(archive, out, new AbortController().signal, {
        command: "tar",
        runCommand: async () => {
          throw new Error("tar exited with code 2");
        },
        fallback,
      }),
    ).rejects.toThrow("tar exited with code 2");
    expect(fallback).not.toHaveBeenCalled();
  });

  it("unpacks archives when the destination crosses a symlinked directory", async () => {
    const root = tempDirectory();
    const src = path.join(root, "src", "top");
    await mkdir(src, { recursive: true });
    await writeFile(path.join(src, "hello.txt"), "symlink-ok\n");
    const tgzFile = path.join(root, "pkg.tar.gz");
    execFileSync("tar", ["-czf", tgzFile, "-C", path.join(root, "src"), "top"]);

    // Deeper real directory reached through a shallower symlink, matching macOS /tmp -> /private/tmp.
    const deepReal = path.join(root, "a", "b", "c", "target");
    await mkdir(deepReal, { recursive: true });
    const link = path.join(root, "link");
    await symlink(deepReal, link);

    const out = path.join(link, "out");
    await unpackArchive(tgzFile, out, new AbortController().signal);
    expect(await readFile(path.join(out, "hello.txt"), "utf8")).toBe(
      "symlink-ok\n",
    );
  });
});

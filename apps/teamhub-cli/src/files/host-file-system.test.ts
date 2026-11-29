import * as fs from "node:fs/promises";
import { mkdtemp, readFile, realpath, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  createHostFileExclusive,
  replaceHostFile,
} from "./host-file-system.js";

vi.mock("node:fs/promises", async (importOriginal) => {
  const actual = await importOriginal<typeof import("node:fs/promises")>();
  return { ...actual, rename: vi.fn(actual.rename), link: vi.fn(actual.link) };
});

const actual =
  await vi.importActual<typeof import("node:fs/promises")>("node:fs/promises");
const rename = vi.mocked(fs.rename);
const link = vi.mocked(fs.link);
const roots: string[] = [];

function errno(code: string) {
  return Object.assign(new Error(code), { code });
}
async function root() {
  const value = await realpath(
    await mkdtemp(path.join(os.tmpdir(), "host-file-system-")),
  );
  roots.push(value);
  return value;
}

afterEach(async () => {
  rename.mockReset().mockImplementation(actual.rename);
  link.mockReset().mockImplementation(actual.link);
  await Promise.all(
    roots.splice(0).map((value) => rm(value, { recursive: true, force: true })),
  );
});

describe("replaceHostFile", () => {
  it("checks the target before renaming without retrying", async () => {
    const order: string[] = [];
    const error = errno("EBUSY");
    rename.mockImplementation(async () => {
      order.push("rename");
      throw error;
    });
    await expect(
      replaceHostFile("a", "b", async () => {
        order.push("check");
      }),
    ).rejects.toBe(error);
    expect(order).toEqual(["check", "rename"]);
  });
});

describe("createHostFileExclusive", () => {
  async function fixture(directory?: string) {
    const base = directory ?? (await root());
    const source = path.join(base, "source.tmp");
    const target = path.join(base, "target.txt");
    await writeFile(source, "new bytes");
    return { source, target };
  }

  it("installs the source bytes at a new target", async () => {
    const { source, target } = await fixture();
    await createHostFileExclusive(source, target);
    expect(await readFile(target, "utf8")).toBe("new bytes");
  });

  it("refuses an existing target", async () => {
    const { source, target } = await fixture();
    await writeFile(target, "existing");
    await expect(createHostFileExclusive(source, target)).rejects.toMatchObject(
      { code: "EEXIST" },
    );
    expect(await readFile(target, "utf8")).toBe("existing");
  });

  it("copies exclusively when the filesystem has no hard links", async () => {
    const { source, target } = await fixture();
    link.mockRejectedValueOnce(errno("EPERM"));
    await createHostFileExclusive(source, target);
    expect(await readFile(target, "utf8")).toBe("new bytes");
  });

  it("refuses an existing target in the copy fallback", async () => {
    const { source, target } = await fixture();
    await writeFile(target, "existing");
    link.mockRejectedValueOnce(errno("ENOTSUP"));
    await expect(createHostFileExclusive(source, target)).rejects.toMatchObject(
      { code: "EEXIST" },
    );
    expect(await readFile(target, "utf8")).toBe("existing");
  });
});

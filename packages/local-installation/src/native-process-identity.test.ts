import type { ExecFileException } from "node:child_process";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

interface ExecCall {
  file: string;
  args: string[];
  options: Record<string, unknown>;
}

const mockExec = vi.hoisted(() => ({
  calls: [] as ExecCall[],
  handler: null as
    | ((
        file: string,
        args: string[],
        options: Record<string, unknown>,
      ) => { error: ExecFileException | null; stdout: string; stderr: string })
    | null,
}));
const mockProc = vi.hoisted(() => ({
  stats: null as Map<number, string> | null,
}));

vi.mock("node:child_process", async (original) => {
  const actual = await original<typeof import("node:child_process")>();
  const execFile = (
    file: string,
    args: string[],
    options: Record<string, unknown>,
    callback: (
      error: ExecFileException | null,
      stdout: string,
      stderr: string,
    ) => void,
  ) => {
    mockExec.calls.push({ file, args, options });
    const result = mockExec.handler
      ? mockExec.handler(file, args, options)
      : { error: null, stdout: JSON.stringify({ p: [] }), stderr: "" };
    queueMicrotask(() => callback(result.error, result.stdout, result.stderr));
    return undefined as never;
  };
  return { ...actual, execFile };
});
vi.mock("node:fs/promises", async (original) => {
  const actual = await original<typeof import("node:fs/promises")>();
  return {
    ...actual,
    readFile: (async (
      file: Parameters<typeof actual.readFile>[0],
      ...rest: unknown[]
    ) => {
      if (mockProc.stats && typeof file === "string") {
        const match = /^\/proc\/(\d+)\/stat$/.exec(file);
        if (match) {
          const content = mockProc.stats.get(Number(match[1]));
          if (content === undefined) {
            throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
          }
          return content;
        }
      }
      return (actual.readFile as (...args: unknown[]) => unknown)(
        file,
        ...rest,
      );
    }) as typeof actual.readFile,
  };
});

import {
  parseLinuxProcStatState,
  posixLivePids,
  sanitizeInspectionStderr,
} from "./native-process-identity.js";

beforeEach(() => {
  mockExec.calls = [];
  mockExec.handler = null;
  mockProc.stats = null;
});

describe("sanitizeInspectionStderr", () => {
  it("collapses whitespace, redacts secrets, and caps length", () => {
    const sanitized = sanitizeInspectionStderr(
      "ps: Access denied\n token=super-secret-value Bearer abc123\n",
    );
    expect(sanitized).toContain("ps: Access denied");
    expect(sanitized).toContain("token=[REDACTED]");
    expect(sanitized).toContain("Bearer [REDACTED]");
    expect(sanitized).not.toContain("super-secret-value");
    expect(sanitized).not.toContain("abc123");

    const longLine = "x".repeat(500);
    expect(sanitizeInspectionStderr(longLine).length).toBe(240);
  });
});

describe("parseLinuxProcStatState and posixLivePids on Linux", () => {
  const platform = Object.getOwnPropertyDescriptor(process, "platform")!;
  beforeEach(() => {
    Object.defineProperty(process, "platform", { ...platform, value: "linux" });
  });
  afterEach(() => {
    Object.defineProperty(process, "platform", platform);
    mockProc.stats = null;
  });

  it("extracts process state even when comm contains spaces and nested parentheses", () => {
    expect(parseLinuxProcStatState("123 (node) S 1 123 123 0")).toBe("S");
    expect(parseLinuxProcStatState("124 (teamhub) R 1 124 124 0")).toBe("R");
    expect(parseLinuxProcStatState("125 (defunct) Z 1 125 125 0")).toBe("Z");
    expect(parseLinuxProcStatState("126 (foo (bar) baz) S 1 126 126 0")).toBe(
      "S",
    );
    expect(parseLinuxProcStatState("127 (weird ) name) Z 1 127 127 0")).toBe(
      "Z",
    );
    expect(parseLinuxProcStatState("malformed-stat-line")).toBeUndefined();
  });

  it("returns live non-zombie PIDs from /proc/<pid>/stat and ignores zombies, missing, or invalid PIDs", async () => {
    mockProc.stats = new Map([
      [101, "101 (node) S 1 101 101 0"],
      [102, "102 (defunct) Z 1 102 102 0"],
      [103, "103 (foo (bar) baz) R 1 103 103 0"],
      [104, "104 (weird ) name) Z 1 104 104 0"],
      [105, "corrupt-line-without-paren"],
    ]);

    const live = await posixLivePids([
      101, 102, 103, 104, 105, 999, 101, 0, -5,
    ]);
    expect([...live].sort((a, b) => a - b)).toEqual([101, 103]);
    expect(await posixLivePids([])).toEqual(new Set());
  });
});

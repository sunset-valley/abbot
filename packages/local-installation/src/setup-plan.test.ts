import path from "node:path";
import { expect, it, vi } from "vitest";
import { inspectSetup, type SetupOptions } from "./setup-plan.js";
import { WINDOWS_PRIVATE_PATH_UNSAFE } from "./windows-private.js";

const noDaemon = async () => null;
const inspectWithoutDaemon = (options: SetupOptions) =>
  inspectSetup({ probeRuntimes: noDaemon, ...options });

const upstream = (recommendation = "pi") => ({
  schema: "localmodels.setup-report/v1",
  harness: {
    schema: "localmodels.harness-status/v1",
    runtimes: ["codex", "claude", "pi"].map((runtime) => ({
      runtime,
      installed: runtime === "pi",
      authenticated: runtime === "pi",
    })),
  },
  recommendation,
});
const runner = (value: object = upstream()) =>
  vi.fn(async () => ({ code: 0, stdout: JSON.stringify(value), stderr: "" }));
it("delegates runtime detection, estimates and recommendation upstream without a daemon", async () => {
  const localmodels = runner();
  const home = path.resolve("/owned");
  const report = await inspectWithoutDaemon({
    home,
    localmodels,
  });
  expect(localmodels).toHaveBeenCalledWith(
    home,
    [
      "setup",
      "inspect",
      "--root",
      path.join(home, "runtime", "harness"),
      "--model-base-dir",
      path.join(home, "runtime", "localmodels", "models"),
      "--decision",
      "none",
      "--offline",
      "--defer-services",
      "--lang",
      "en",
      "--json",
    ],
    expect.objectContaining({ timeoutMs: 120000, bundledPi: null }),
  );
  expect(report).not.toHaveProperty("hardware");
  expect(report).not.toHaveProperty("localModels");
  expect(report.choices).toEqual(["codex", "claude", "pi"]);
  expect(report.runtimes[2]).toMatchObject({
    installed: true,
    auth: "authenticated",
    estimate: {
      downloadBytes: null,
      diskBytes: null,
      memoryBytes: null,
      durationSeconds: null,
    },
  });
  expect(report.recommendation).toBe("pi");
});
it("recommends an installed runtime when an older kit recommends its local model stack", async () => {
  const report = await inspectWithoutDaemon({
    localmodels: runner(upstream("local-models")),
  });
  expect(report.recommendation).toBe("pi");
  expect(report.choices).not.toContain("local-models");
});
it("fails explicitly and redacts tool output when upstream is unavailable or malformed", async () => {
  for (const response of [
    { code: 1, stdout: "private token", stderr: "secret" },
    { code: 0, stdout: "{}", stderr: "" },
  ]) {
    await expect(
      inspectWithoutDaemon({ localmodels: vi.fn(async () => response) }),
    ).rejects.toMatchObject({ code: "LOCALMODELS_SETUP_UNAVAILABLE" });
  }
});
it("names the upstream cause and logs its redacted output when the check fails", async () => {
  const onEvent = vi.fn();
  await expect(
    inspectWithoutDaemon({
      onEvent,
      localmodels: vi.fn(async () => ({
        code: 1,
        stdout: "",
        // A long traceback ends with its cause.
        stderr: [
          "Traceback (most recent call last):",
          ...Array.from({ length: 40 }, (_, i) => `  File "frame${i}.py"`),
          "sk-abcdefghijklmnopqrstuvwxyz",
          "error: Unsupported or changed Codex provider configuration",
        ].join("\n"),
      })),
    }),
  ).rejects.toMatchObject({
    code: "LOCALMODELS_SETUP_UNAVAILABLE",
    message: expect.stringContaining(
      "Unsupported or changed Codex provider configuration",
    ),
  });
  const messages = onEvent.mock.calls.map(([event]) => event.message);
  // The cause leads, ahead of the long output the desktop may cut off.
  expect(messages[0]).toMatch(
    /^localmodels setup inspect failed: .*Unsupported or changed Codex provider configuration$/,
  );
  const logged = messages.join("\n");
  expect(logged).toContain("localmodels setup inspect exited with code 1");
  expect(logged).not.toContain("sk-abcdefghijklmnopqrstuvwxyz");
});
it("honors cancellation before invoking upstream", async () => {
  const localmodels = runner();
  await expect(
    inspectWithoutDaemon({ signal: AbortSignal.abort(), localmodels }),
  ).rejects.toThrow();
  expect(localmodels).not.toHaveBeenCalled();
});

it("checks the installation target while keeping tool state in the existing home", async () => {
  const home = path.resolve("cached-home");
  const targetHome = path.resolve("candidate");
  const localmodels = runner();
  await inspectWithoutDaemon({ home, targetHome, localmodels });
  expect(localmodels).toHaveBeenCalledWith(
    home,
    expect.arrayContaining([
      "--root",
      path.join(targetHome, "runtime", "harness"),
      "--model-base-dir",
      path.join(targetHome, "runtime", "localmodels", "models"),
    ]),
    expect.anything(),
  );
});

it("preserves WINDOWS_PRIVATE_PATH_UNSAFE refusals instead of wrapping them as LOCALMODELS_SETUP_UNAVAILABLE", async () => {
  const refusalError = Object.assign(
    new Error(
      "Windows private path validation failed: C:\\Shared\\Linger is inside a folder other accounts on this computer can rename or replace. Use a current-user owned local directory without links or shared access.",
    ),
    {
      code: WINDOWS_PRIVATE_PATH_UNSAFE,
      reason: "UNSAFE_PARENT_ACCESS",
      path: "C:\\Shared\\Linger",
    },
  );
  await expect(
    inspectWithoutDaemon({
      localmodels: vi.fn(async () => {
        throw refusalError;
      }),
    }),
  ).rejects.toBe(refusalError);
});

it("uses local-daemon as single source of truth even when localmodels omits harness runtime data", async () => {
  const localmodels = runner({ schema: upstream().schema });
  const probeRuntimes = vi.fn(async () => [
    {
      type: "codex" as const,
      status: "authentication_required" as const,
      installed: true,
      authenticated: false,
      version: "codex-cli 0.171.0",
      requiredVersion: "0.166.0",
      executable: "/Applications/Codex.app/Contents/Resources/codex",
    },
    {
      type: "claude" as const,
      status: "ready" as const,
      installed: true,
      authenticated: true,
      version: "2.1.310 (Claude Code)",
      requiredVersion: "2.1.282",
      executable: "/Users/me/.local/bin/claude",
    },
    {
      type: "pi" as const,
      status: "not_installed" as const,
      installed: false,
      authenticated: false,
      requiredVersion: "1.2.0",
    },
  ]);

  const report = await inspectSetup({ localmodels, probeRuntimes });
  expect(report.recommendation).toBe("claude");
  expect(report.runtimes.find((r) => r.choice === "claude")).toMatchObject({
    installed: true,
    auth: "authenticated",
    status: "ready",
    version: "2.1.310 (Claude Code)",
    requiredVersion: "2.1.282",
  });
  expect(report.runtimes.find((r) => r.choice === "codex")).toMatchObject({
    installed: true,
    auth: "unauthenticated",
    status: "authentication_required",
  });
});

it("prefers daemon-verified CC Switch Codex as ready and surfaces incompatible local Claude", async () => {
  const base = upstream();
  const localmodels = runner({
    ...base,
    harness: {
      schema: "localmodels.harness-status/v1",
      runtimes: [
        { runtime: "codex", installed: true, authenticated: false },
        { runtime: "claude", installed: true, authenticated: true },
        { runtime: "pi", installed: false, authenticated: false },
      ],
    },
    recommendation: "claude",
  });
  const probeRuntimes = vi.fn(async () => [
    {
      type: "codex" as const,
      status: "ready" as const,
      installed: true,
      authenticated: true,
      version: "codex-cli 0.171.0",
      requiredVersion: "0.166.0",
      executable: "/opt/homebrew/bin/codex",
    },
    {
      type: "claude" as const,
      status: "incompatible" as const,
      installed: true,
      authenticated: false,
      version: "2.1.100 (Claude Code)",
      requiredVersion: "2.1.282",
      executable: "/usr/local/bin/claude",
    },
    {
      type: "pi" as const,
      status: "not_installed" as const,
      installed: false,
      authenticated: false,
      requiredVersion: "1.2.0",
    },
  ]);

  const report = await inspectSetup({ localmodels, probeRuntimes });
  expect(report.recommendation).toBe("codex");
  expect(report.runtimes.find((r) => r.choice === "codex")).toMatchObject({
    installed: true,
    auth: "authenticated",
    status: "ready",
  });
  expect(report.runtimes.find((r) => r.choice === "claude")).toMatchObject({
    installed: true,
    auth: "unauthenticated",
    status: "incompatible",
    version: "2.1.100 (Claude Code)",
    requiredVersion: "2.1.282",
  });
});

it("keeps bundled Pi excluded from both localmodels and daemon setup inspection", async () => {
  const base = upstream();
  const localmodels = runner({
    ...base,
    harness: {
      schema: "localmodels.harness-status/v1",
      runtimes: ["codex", "claude", "pi"].map((runtime) => ({
        runtime,
        installed: false,
        authenticated: false,
      })),
    },
    recommendation: "codex",
  });
  const probeRuntimes = vi.fn<NonNullable<SetupOptions["probeRuntimes"]>>(
    async () => [
      {
        type: "codex" as const,
        status: "not_installed" as const,
        installed: false,
        authenticated: false,
        requiredVersion: "0.166.0",
      },
      {
        type: "claude" as const,
        status: "not_installed" as const,
        installed: false,
        authenticated: false,
        requiredVersion: "2.1.282",
      },
      {
        type: "pi" as const,
        status: "not_installed" as const,
        installed: false,
        authenticated: false,
        requiredVersion: "1.2.0",
      },
    ],
  );

  const daemonBacked = await inspectSetup({ localmodels, probeRuntimes });
  expect(localmodels).toHaveBeenCalledWith(
    expect.any(String),
    expect.any(Array),
    expect.objectContaining({ bundledPi: null }),
  );
  expect(probeRuntimes).toHaveBeenCalledTimes(1);
  expect(probeRuntimes.mock.calls[0]?.[0]?.includeBundled).not.toBe(true);
  expect(daemonBacked.recommendation).not.toBe("pi");
  expect(daemonBacked.recommendation).toBe("claude");

  const fallbackLocalmodels = runner({
    ...base,
    harness: {
      schema: "localmodels.harness-status/v1",
      runtimes: ["codex", "claude", "pi"].map((runtime) => ({
        runtime,
        installed: false,
        authenticated: false,
      })),
    },
    recommendation: "codex",
  });
  const legacyFallback = await inspectWithoutDaemon({
    localmodels: fallbackLocalmodels,
  });
  expect(fallbackLocalmodels).toHaveBeenCalledWith(
    expect.any(String),
    expect.any(Array),
    expect.objectContaining({ bundledPi: null }),
  );
  expect(legacyFallback.recommendation).toBe("codex");
});

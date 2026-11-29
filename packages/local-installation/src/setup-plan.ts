import { homedir } from "node:os";
import path from "node:path";
import type { InstallerEvent } from "./events.js";
import { localmodelsFailure } from "./localmodels-failure.js";
import { runLocalmodels } from "./localmodels-tool.js";
import {
  probeRuntimesWithDaemon,
  recommendRuntimeFromDaemon,
  type DaemonRuntimeStatus,
} from "./daemon-runtime-probe.js";
import { windowsPrivateRefusal } from "./windows-private.js";

export type SetupChoice = "codex" | "claude" | "pi";
export type RuntimeChoice = SetupChoice;
/**
 * Runtime and model source are separate: a runtime runs on its own sign-in
 * (`runtime`) or on the person's own provider key behind the BYOK gateway
 * (`byok`).
 */
export type ModelSource = "runtime" | "byok";
export interface SetupSelection {
  runtime: RuntimeChoice;
  modelSource: ModelSource;
}
export function setupSelection(
  choice: SetupChoice | SetupSelection,
): SetupSelection {
  if (typeof choice !== "string") return choice;
  return { runtime: choice, modelSource: "runtime" };
}
export interface SetupEstimate {
  downloadBytes: number | null;
  diskBytes: number | null;
  memoryBytes: number | null;
  durationSeconds: { min: number; max: number } | null;
  assumption: string;
}
export interface SetupReport {
  choices: SetupChoice[];
  runtimes: {
    choice: RuntimeChoice;
    installed: boolean;
    auth: "unknown" | "authenticated" | "unauthenticated";
    status?: DaemonRuntimeStatus;
    version?: string | null;
    requiredVersion?: string;
    estimate: SetupEstimate;
  }[];
  recommendation: SetupChoice;
}
export interface SetupOptions {
  home?: string;
  targetHome?: string;
  userHome?: string;
  env?: NodeJS.ProcessEnv;
  platform?: NodeJS.Platform;
  daemonExecutable?: string;
  signal?: AbortSignal;
  localmodels?: typeof runLocalmodels;
  probeRuntimes?: typeof probeRuntimesWithDaemon;
  onEvent?: (event: InstallerEvent) => void;
}
interface UpstreamReport {
  schema: string;
  harness?: {
    schema: string;
    runtimes: {
      runtime: string;
      installed: boolean;
      authenticated: boolean | null;
      estimate?: SetupEstimate;
    }[];
  };
  recommendation?: string;
}
export const setupChoices: readonly SetupChoice[] = ["codex", "claude", "pi"];
/**
 * Combines the runtime estimates from `localmodels setup inspect` with
 * authoritative CLI Runtime discovery, minimum-version checks, and
 * authentication probing from `linger-computer-daemon probe-runtimes --json`.
 *
 * Ownership boundary:
 * - `local-daemon` owns CLI Runtime discovery, version compatibility, auth
 *   status, and the Runtime recommendation (matching
 *   `apps/web/src/features/local-computer/computer-readiness.ts`:
 *   `ready` -> `authentication_required` -> `incompatible` -> `installed`,
 *   ordered `claude` -> `codex` -> `pi`, falling back to `claude` when none is
 *   installed).
 * - `localmodels` supplies each runtime's install estimate.
 * - When no daemon binary is available (e.g., bare dev environments or unit
 *   tests injecting `probeRuntimes: async () => null`), `inspectSetup` falls
 *   back to upstream `harness` rows and `recommendation`.
 */
export async function inspectSetup(
  options: SetupOptions = {},
): Promise<SetupReport> {
  options.signal?.throwIfAborted();
  const home = path.resolve(
    options.home ?? path.join(options.userHome ?? homedir(), ".simplexai"),
  );
  const targetHome = path.resolve(options.targetHome ?? home);
  let failure: string | undefined;
  try {
    const args = [
      "setup",
      "inspect",
      "--root",
      path.join(targetHome, "runtime", "harness"),
      "--model-base-dir",
      path.join(targetHome, "runtime", "localmodels", "models"),
      "--decision",
      "none",
      "--offline",
      "--defer-services",
      // Reason messages and the summary in English, as the app shows them.
      "--lang",
      "en",
      "--json",
    ];
    const tool = options.localmodels ?? runLocalmodels;
    const probeEnv = options.env ?? process.env;
    const probeRuntimes = options.probeRuntimes ?? probeRuntimesWithDaemon;
    const [result, daemonObservations] = await Promise.all([
      tool(home, args, {
        signal: options.signal,
        ...(options.env ? { env: options.env } : {}),
        timeoutMs: 120000,
        // Keep bundled Pi off setup inspect's PATH so legacy localmodels
        // fallback does not treat bundled Pi as a user-installed runtime.
        bundledPi: null,
        ...(options.onEvent ? { onEvent: options.onEvent } : {}),
      }),
      // Omit includeBundled during setup inspection so machines without
      // Claude or Codex do not recommend bundled Pi.
      probeRuntimes({
        runtimes: ["codex", "claude", "pi"],
        env: probeEnv,
        daemonExecutable: options.daemonExecutable,
        platform: options.platform,
        signal: options.signal,
      }),
    ]);
    options.signal?.throwIfAborted();
    if (result.code !== 0) {
      const { cause, log } = localmodelsFailure(args, result);
      // The cause goes first: the desktop logs only the first stderr lines,
      // and the full output after it can be a long traceback.
      if (cause)
        options.onEvent?.({
          kind: "log",
          message: `localmodels setup inspect failed: ${cause}`,
        });
      for (const message of log) options.onEvent?.({ kind: "log", message });
      failure = cause;
      throw new Error("Upstream setup failed");
    }
    const value = JSON.parse(result.stdout) as UpstreamReport;
    const hasValidHarness =
      value.harness === undefined ||
      (value.harness.schema === "localmodels.harness-status/v1" &&
        Array.isArray(value.harness.runtimes));
    if (
      value.schema !== "localmodels.setup-report/v1" ||
      !hasValidHarness ||
      (!daemonObservations && !value.harness)
    )
      throw new Error("Invalid upstream report");
    const estimate = (budget?: SetupEstimate): SetupEstimate => ({
      downloadBytes: budget?.downloadBytes ?? null,
      diskBytes: budget?.diskBytes ?? null,
      memoryBytes: budget?.memoryBytes ?? null,
      durationSeconds: budget?.durationSeconds ?? null,
      assumption:
        budget?.assumption ??
        "Resource estimates are unavailable from localmodels.",
    });
    const isChoice = (choice: unknown): choice is SetupChoice =>
      setupChoices.includes(choice as SetupChoice);
    const upstreamRuntimes = (value.harness?.runtimes ?? []).filter((row) =>
      isChoice(row.runtime),
    ) as (NonNullable<UpstreamReport["harness"]>["runtimes"][number] & {
      runtime: SetupChoice;
    })[];
    const upstreamEstimates = new Map(
      upstreamRuntimes.map((row) => [row.runtime, row.estimate]),
    );
    // Single source of truth: local-daemon owns AI Runtime discovery, version
    // checks and authentication status. Fall back to upstream harness rows
    // only when no daemon binary is available (e.g., bare dev environments or
    // unit mocks).
    const reportedRuntimes: SetupReport["runtimes"] = daemonObservations
      ? setupChoices.map((choice) => {
          const obs = daemonObservations.find((item) => item.type === choice);
          const status: DaemonRuntimeStatus = obs?.status ?? "not_installed";
          const installed = obs?.installed ?? false;
          const auth =
            status === "ready"
              ? ("authenticated" as const)
              : status === "error"
                ? ("unknown" as const)
                : ("unauthenticated" as const);
          return {
            choice,
            installed,
            auth,
            status,
            ...(obs?.version ? { version: obs.version } : {}),
            ...(obs?.requiredVersion
              ? { requiredVersion: obs.requiredVersion }
              : {}),
            estimate: estimate(upstreamEstimates.get(choice)),
          };
        })
      : upstreamRuntimes.map((row) => ({
          choice: row.runtime,
          installed: row.installed,
          auth:
            row.authenticated === null
              ? "unknown"
              : row.authenticated
                ? "authenticated"
                : "unauthenticated",
          estimate: estimate(row.estimate),
        }));
    // An older kit can still recommend its local model stack, which this
    // installer no longer offers; an installed (preferably signed-in) runtime
    // is recommended instead.
    const installed = upstreamRuntimes.filter((row) => row.installed);
    const recommendation: SetupChoice = daemonObservations
      ? recommendRuntimeFromDaemon(daemonObservations, "claude")
      : isChoice(value.recommendation)
        ? value.recommendation
        : ((installed.find((row) => row.authenticated) ?? installed[0])
            ?.runtime ?? "claude");
    return {
      choices: [...setupChoices],
      runtimes: reportedRuntimes,
      recommendation,
    };
  } catch (error) {
    options.signal?.throwIfAborted();
    if (windowsPrivateRefusal(error)) throw error;
    throw Object.assign(
      new Error(
        failure
          ? `The localmodels setup check failed: ${failure}`
          : "The localmodels setup report is unavailable. Check the verified tool installation and retry.",
      ),
      { code: "LOCALMODELS_SETUP_UNAVAILABLE" },
    );
  }
}

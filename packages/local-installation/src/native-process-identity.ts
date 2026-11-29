import { execFile, type ExecFileException } from "node:child_process";
import { readdir, readFile, stat } from "node:fs/promises";
import { excerptLine, redact } from "@linger/local-installation/redaction";

// The source supervisor imports this module directly, before any build, so
// intra-package imports use the package self-reference in exports.
const leaseKey = "LINGER_NATIVE_PROCESS_LEASE";
const MAX_INSPECTION_BUFFER = 16 * 1024 * 1024;

interface ProcessResult {
  code: number;
  stdout: string;
  stderr: string;
}

/** Condenses and redacts inspector stderr so failure messages stay safe and readable. */
export function sanitizeInspectionStderr(stderr: string): string {
  return excerptLine(redact(stderr).replace(/\s+/g, " ").trim());
}

function formatInspectionFailure(
  error: ExecFileException,
  stderr: string,
): string {
  const parts: string[] = [];
  if (typeof error.code === "string" && error.code) parts.push(error.code);
  else if (typeof error.code === "number") parts.push(`exit ${error.code}`);
  if (error.killed && error.signal) parts.push(`timed out (${error.signal})`);
  else if (error.signal) parts.push(`signal ${error.signal}`);
  const detail = sanitizeInspectionStderr(stderr);
  if (parts.length && detail) return `${parts.join(", ")}: ${detail}`;
  return parts.length ? parts.join(", ") : detail;
}

function runProcess(
  executable: string,
  args: string[],
  options: { timeoutMs: number; locale?: "c" | "inherited" },
): Promise<ProcessResult> {
  // Inspectors must not inherit the lease and appear among the owned processes.
  // ps prints lstart in the caller's locale (a zh-CN Mac prints a different
  // number of fields), and a recorded birth must read the same from every
  // process that checks it, so inspectors run in the C locale.
  const env: NodeJS.ProcessEnv =
    options.locale === "inherited"
      ? { ...process.env }
      : { ...process.env, LC_ALL: "C", LANG: "C" };
  delete env[leaseKey];
  return new Promise<ProcessResult>((resolve, reject) => {
    execFile(
      executable,
      args,
      {
        env,
        timeout: options.timeoutMs,
        maxBuffer: MAX_INSPECTION_BUFFER,
      },
      (error, stdout, stderr) => {
        if (error && error.code !== 1) {
          const detail = formatInspectionFailure(error, stderr);
          reject(
            new Error(
              detail
                ? `Native process identity could not be inspected (${detail}).`
                : "Native process identity could not be inspected.",
              { cause: error },
            ),
          );
        } else resolve({ code: error ? 1 : 0, stdout, stderr });
      },
    );
  });
}
/** Linux reads /proc directly: minimal hosts and containers often lack procps. */
export async function linuxProcessStates(
  ownedOnly = false,
): Promise<Array<{ pid: number; group: number; state: string }>> {
  const pids = (await readdir("/proc")).filter((name) => /^\d+$/.test(name));
  const states = await Promise.all(
    pids.map(async (pid) => {
      try {
        if (
          ownedOnly &&
          (await stat(`/proc/${pid}`)).uid !== process.getuid?.()
        )
          return undefined;
        const line = await readFile(`/proc/${pid}/stat`, "utf8");
        const fields = line.slice(line.lastIndexOf(")") + 2).split(" ");
        return {
          pid: Number(pid),
          group: Number(fields[2]),
          state: fields[0] ?? "",
        };
      } catch {
        return undefined; // Exited while listing.
      }
    }),
  );
  return states.filter((state) => state !== undefined);
}
/**
 * Reads one `ps -o lstart=,uid=,pgid=,stat=` line. The start time is every
 * field before the last three, so its word count never shifts the others.
 */
export function darwinProcessIdentity(
  line: string,
): { birth: string; uid: number; group: number; state: string } | undefined {
  const parts = line.trim().split(/\s+/);
  if (parts.length < 4) return;
  const [uid, group, state] = parts.slice(-3) as [string, string, string];
  if (!/^\d+$/.test(uid) || !/^\d+$/.test(group)) return;
  return {
    birth: `darwin:${parts.slice(0, -1).join(":")}`,
    uid: Number(uid),
    group: Number(group),
    state,
  };
}
/**
 * The birth of a macOS process as Linger 0.1.2 recorded it: lstart in the
 * locale the installer ran in, not the C locale every check now uses. Only
 * for converting such a record; undefined elsewhere.
 */
export function legacyDarwinIdentity(
  pid: number,
  lease: string,
): Promise<string | undefined> {
  if (process.platform !== "darwin") return Promise.resolve(undefined);
  return nativeProcessIdentity(pid, lease, true, "inherited");
}
/** Whether a recorded macOS birth reads lstart in the C locale. */
export function darwinBirthInCLocale(birth: string): boolean {
  return /^darwin:(?:Sun|Mon|Tue|Wed|Thu|Fri|Sat):(?:Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec):\d{1,2}:\d{2}:\d{2}:\d{2}:\d{4}:\d+:\d+$/.test(
    birth,
  );
}
export async function nativeProcessIdentity(
  pid: number,
  lease: string,
  requireLeader = true,
  locale: "c" | "inherited" = "c",
): Promise<string | undefined> {
  try {
    if (process.platform === "linux") {
      const [stat, status, environment] = await Promise.all([
        readFile(`/proc/${pid}/stat`, "utf8"),
        readFile(`/proc/${pid}/status`, "utf8"),
        readFile(`/proc/${pid}/environ`, "utf8"),
      ]);
      const fields = stat.slice(stat.lastIndexOf(")") + 2).split(" ");
      if (fields[0] === "Z" || (requireLeader && Number(fields[2]) !== pid))
        return;
      const uid = /^Uid:\s+(\d+)/m.exec(status)?.[1];
      if (Number(uid) !== process.getuid?.()) return;
      if (!environment.split("\0").includes(`${leaseKey}=${lease}`)) return;
      return `linux:${uid}:${fields[19]}`;
    }
    if (process.platform === "darwin") {
      const [identity, environment] = await Promise.all([
        runProcess(
          "/bin/ps",
          ["-p", String(pid), "-o", "lstart=,uid=,pgid=,stat="],
          { timeoutMs: 5_000, locale },
        ),
        // Read only this candidate. Never print the output: it contains
        // environment values. The unguessable launch lease survives execve.
        runProcess("/bin/ps", ["eww", "-p", String(pid), "-o", "command="], {
          timeoutMs: 5_000,
        }),
      ]);
      if (
        identity.code !== 0 ||
        environment.code !== 0 ||
        !environment.stdout.includes(`${leaseKey}=${lease}`)
      )
        return;
      const parsed = darwinProcessIdentity(identity.stdout);
      if (
        !parsed ||
        parsed.uid !== process.getuid?.() ||
        (requireLeader && parsed.group !== pid) ||
        parsed.state.startsWith("Z")
      )
        return;
      return parsed.birth;
    }
  } catch {
    return;
  }
}

export async function nativeLeaseProcesses(
  lease: string,
): Promise<Array<{ pid: number; birth: string }>> {
  let candidates: number[];
  if (process.platform === "linux")
    // nativeProcessIdentity still checks the real owner and lease per candidate.
    candidates = (await linuxProcessStates(true)).flatMap(({ pid, state }) =>
      pid !== process.pid && state !== "Z" ? [pid] : [],
    );
  else {
    const result = await runProcess("/bin/ps", ["-axo", "pid=,uid=,stat="], {
      timeoutMs: 5000,
    });
    if (result.code !== 0)
      throw new Error("Native processes could not be enumerated.");
    candidates = result.stdout
      .trim()
      .split("\n")
      .flatMap((line) => {
        const [pid, uid, state] = line.trim().split(/\s+/);
        return Number(uid) === process.getuid?.() &&
          Number(pid) !== process.pid &&
          !state?.startsWith("Z")
          ? [Number(pid)]
          : [];
      });
  }
  if (process.platform === "darwin") {
    const leased: number[] = [];
    // Batch the private environment lookup, then fetch a birth identity only
    // for matching leases. One ps per host process makes ordinary down slow,
    // and so does running a busy host's batches one at a time.
    const batches: number[][] = [];
    for (let offset = 0; offset < candidates.length; offset += 32)
      batches.push(candidates.slice(offset, offset + 32));
    for (let offset = 0; offset < batches.length; offset += 4) {
      const listings = await Promise.all(
        batches
          .slice(offset, offset + 4)
          .map((batch) =>
            runProcess(
              "/bin/ps",
              ["eww", "-p", batch.join(","), "-o", "pid=,command="],
              { timeoutMs: 5000 },
            ),
          ),
      );
      for (const listing of listings)
        for (const line of listing.stdout.split("\n")) {
          const pid = /^\s*(\d+)\s/.exec(line)?.[1];
          if (pid && line.includes(`${leaseKey}=${lease}`))
            leased.push(Number(pid));
        }
    }
    candidates = leased;
  }
  const owned: Array<{ pid: number; birth: string }> = [];
  // Bound ps concurrency on hosts with many processes; their environment stays private.
  for (let offset = 0; offset < candidates.length; offset += 8) {
    const batch = await Promise.all(
      candidates.slice(offset, offset + 8).map(async (pid) => {
        const birth = await nativeProcessIdentity(pid, lease, false);
        return birth ? { pid, birth } : undefined;
      }),
    );
    for (const value of batch) if (value) owned.push(value);
  }
  return owned;
}

/** Extracts the single-character process state from a `/proc/<pid>/stat` line. */
export function parseLinuxProcStatState(line: string): string | undefined {
  const closeParen = line.lastIndexOf(")");
  if (closeParen < 0) return undefined;
  return line.slice(closeParen + 2).split(" ")[0] || undefined;
}

/**
 * Targeted POSIX liveness check for known PIDs, excluding zombies. Used while
 * draining signaled processes so every poll tick avoids a full-system scan.
 */
export async function posixLivePids(
  pids: readonly number[],
): Promise<Set<number>> {
  const unique = [
    ...new Set(pids.filter((pid) => Number.isSafeInteger(pid) && pid > 0)),
  ];
  const live = new Set<number>();
  if (!unique.length) return live;
  if (process.platform === "linux") {
    await Promise.all(
      unique.map(async (pid) => {
        try {
          const line = await readFile(`/proc/${pid}/stat`, "utf8");
          const state = parseLinuxProcStatState(line);
          if (state && state !== "Z") live.add(pid);
        } catch {
          // Process exited or /proc entry disappeared.
        }
      }),
    );
    return live;
  }
  if (process.platform === "darwin") {
    const result = await runProcess(
      "/bin/ps",
      ["-p", unique.join(","), "-o", "pid=,stat="],
      { timeoutMs: 5_000 },
    );
    if (result.code !== 0) return live;
    for (const line of result.stdout.split("\n")) {
      const match = /^\s*(\d+)\s+(\S+)/.exec(line);
      if (match && !match[2]!.startsWith("Z")) live.add(Number(match[1]));
    }
    return live;
  }
  return live;
}

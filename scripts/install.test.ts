import { execFile, spawn } from "node:child_process";
import {
  chmod,
  copyFile,
  mkdir,
  mkdtemp,
  readFile,
  rm,
  writeFile,
} from "node:fs/promises";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import { afterEach, describe, expect, it } from "vitest";

const execFileAsync = promisify(execFile);
const repositoryRoot = path.resolve(
  fileURLToPath(new URL("../", import.meta.url)),
);
const installScriptPath = path.join(
  repositoryRoot,
  "scripts/install/install.sh",
);

const temporaryDirectories: string[] = [];
const cleanups: Array<() => Promise<void>> = [];

interface ScriptRunResult {
  code: number | null;
  stdout: string;
  stderr: string;
}

interface ComputerInvocation {
  argv: string[];
  path: string;
}

afterEach(async () => {
  await Promise.all(cleanups.splice(0).map((fn) => fn()));
  await Promise.all(
    temporaryDirectories
      .splice(0)
      .map((dir) => rm(dir, { recursive: true, force: true })),
  );
});

async function createTempRoot(): Promise<string> {
  const dir = await mkdtemp(path.join(os.tmpdir(), "linger-install-test-"));
  temporaryDirectories.push(dir);
  return dir;
}

// A stand-in for the server's /install/linger-computer.sh: it installs a
// linger-computer launcher that records each call it receives.
function computerInstallerScript(
  computerLogPath: string,
  authorized: boolean,
): string {
  return `#!/usr/bin/env bash
# linger-computer-launcher-v2
set -euo pipefail
web_origin="\${LINGER_WEB_URL:?LINGER_WEB_URL is required}"
rest="\${web_origin#*://}"
host="\${rest%%:*}"
port="\${rest#"$host"}"
port="\${port#:}"
env_name="local-\${port}"
bin_dir="\${LINGER_COMPUTER_BIN_DIR:-$HOME/.local/bin}"
mkdir -p "$bin_dir"
launcher="$bin_dir/linger-computer-$env_name"
cat <<'CLI_EOF' > "$launcher"
#!/usr/bin/env bash
# linger-computer-launcher-v2
set -euo pipefail
printf '{"argv":[' >> ${JSON.stringify(computerLogPath)}
first=1
for a in "$@"; do
  if [ "$first" -eq 0 ]; then printf ',' >> ${JSON.stringify(computerLogPath)}; fi
  printf '"%s"' "$(printf '%s' "$a" | sed 's/"/\\"/g')" >> ${JSON.stringify(computerLogPath)}
  first=0
done
printf '],"path":"%s"}\n' \
  "$(printf '%s' "\${PATH:-}" | sed 's/"/\\"/g')" >> ${JSON.stringify(computerLogPath)}

if [ "\${1:-}" = "auth" ] && [ "\${2:-}" = "status" ]; then
  printf '{"version":1,"authorized":${authorized ? "true" : "false"}}\n'
  exit 0
fi
if [ "\${1:-}" = "daemon" ] && [ "\${2:-}" = "status" ]; then
  printf 'Daemon: running\n'
  exit 0
fi
exit 0
CLI_EOF
chmod 0755 "$launcher"
`;
}

async function startMockLingerServer(
  root: string,
  authorized: boolean,
): Promise<{
  baseUrl: string;
  installerRequests: () => number;
  computerLogPath: string;
}> {
  const computerLogPath = path.join(root, "computer-calls.jsonl");
  const binDir = path.join(root, "bin");
  await mkdir(binDir, { recursive: true });
  let requestCount = 0;
  const installerScript = computerInstallerScript(computerLogPath, authorized);

  const server: Server = createServer((req, res) => {
    if (req.url === "/install/linger-computer.sh") {
      requestCount += 1;
      res.writeHead(200, { "content-type": "text/plain; charset=utf-8" });
      res.end(installerScript);
      return;
    }
    res.writeHead(404);
    res.end("not found");
  });

  await new Promise<void>((resolve) => {
    server.listen(0, "127.0.0.1", () => resolve());
  });
  cleanups.push(
    () =>
      new Promise<void>((resolve, reject) => {
        server.close((err) => (err ? reject(err) : resolve()));
      }),
  );

  const address = server.address() as AddressInfo;
  return {
    baseUrl: `http://127.0.0.1:${address.port}`,
    installerRequests: () => requestCount,
    computerLogPath,
  };
}

// Writes a curl stand-in that answers one installer URL with the file at
// installerPath, optionally only once readyPath exists.
async function writeFakeCurl(
  fakeBin: string,
  installerUrl: string,
  installerPath: string,
  readyPath?: string,
): Promise<void> {
  const readyGuard = readyPath
    ? `    if [ ! -f ${JSON.stringify(readyPath)} ]; then exit 22; fi\n`
    : "";
  await writeFile(
    path.join(fakeBin, "curl"),
    `#!/bin/sh
set -eu
out=""
url=""
prev=""
for a in "$@"; do
  case "$prev" in -o|--output) out="$a" ;; esac
  case "$a" in http://*|https://*) url="$a" ;; esac
  prev="$a"
done
case "$url" in
  ${JSON.stringify(installerUrl)})
${readyGuard}    if [ -n "$out" ]; then cat ${JSON.stringify(installerPath)} > "$out"; else cat ${JSON.stringify(installerPath)}; fi
    exit 0
    ;;
  *)
    exit 22
    ;;
esac
`,
    { mode: 0o755 },
  );
}

async function runInstallScript(
  args: string[],
  options: {
    env: NodeJS.ProcessEnv;
    input?: string;
    scriptPath?: string;
    cwd?: string;
  },
): Promise<ScriptRunResult> {
  return await new Promise<ScriptRunResult>((resolve, reject) => {
    const child = spawn(
      "bash",
      [options.scriptPath ?? installScriptPath, ...args],
      {
        cwd: options.cwd ?? repositoryRoot,
        env: options.env,
        stdio: ["pipe", "pipe", "pipe"],
      },
    );
    let stdout = "";
    let stderr = "";
    child.stdout.setEncoding("utf8");
    child.stderr.setEncoding("utf8");
    child.stdout.on("data", (chunk: string) => {
      stdout += chunk;
    });
    child.stderr.on("data", (chunk: string) => {
      stderr += chunk;
    });
    child.on("error", reject);
    child.on("close", (code) => {
      resolve({ code, stdout, stderr });
    });
    child.stdin.end(options.input ?? "");
  });
}

function buildTestEnv(root: string): NodeJS.ProcessEnv {
  return {
    HOME: path.join(root, "home"),
    PATH: `/usr/local/bin:/usr/bin:/bin`,
    LINGER_COMPUTER_BIN_DIR: path.join(root, "bin"),
  };
}

async function readComputerCalls(
  logPath: string,
): Promise<ComputerInvocation[]> {
  const raw = await readFile(logPath, "utf8");
  return raw
    .trim()
    .split("\n")
    .filter(Boolean)
    .map((line) => JSON.parse(line) as ComputerInvocation);
}

describe("root install.sh", () => {
  it("prints help with the connect and status modes only", async () => {
    const root = await createTempRoot();
    const result = await runInstallScript(["--help"], {
      env: buildTestEnv(root),
    });

    expect(result.code).toBe(0);
    expect(result.stdout).toContain("--web-url");
    expect(result.stdout).toContain("--connect");
    expect(result.stdout).toContain("--status");
    for (const retired of ["--up", "--remove", "--purge"]) {
      expect(result.stdout).not.toContain(retired);
    }
    const combined = `${result.stdout}\n${result.stderr}`;
    expect(combined).not.toContain("stack.sh");
    expect(combined).not.toContain("PI_CODING_AGENT_DIR");
  });

  it("checks the server and connects the computer in two steps", async () => {
    const root = await createTempRoot();
    const homeDir = path.join(root, "home");
    const piBin = path.join(homeDir, ".local/bin/pi");
    await mkdir(path.dirname(piBin), { recursive: true });
    await writeFile(piBin, "#!/bin/sh\nexit 0\n");
    await chmod(piBin, 0o755);
    const server = await startMockLingerServer(root, false);

    const result = await runInstallScript(["--web-url", server.baseUrl], {
      env: buildTestEnv(root),
    });

    expect(result.code).toBe(0);
    expect(result.stdout).toContain("[1/2] Checking Linger server");
    expect(result.stdout).toContain("[2/2] Connecting this computer to Linger");
    expect(result.stdout).toContain("Done.");
    expect(result.stdout).not.toMatch(/hardware|local model/i);

    const computerCalls = await readComputerCalls(server.computerLogPath);
    expect(computerCalls.map((c) => c.argv)).toEqual([
      ["auth", "status", "--json"],
      ["login", "--web-url", server.baseUrl, "--pi-path", piBin],
    ]);
    expect(computerCalls[1]?.path).toContain(path.join(homeDir, ".local/bin"));
  });

  it("restarts the daemon of an already linked computer and reports its status", async () => {
    const root = await createTempRoot();
    await mkdir(path.join(root, "home"), { recursive: true });
    const server = await startMockLingerServer(root, true);
    const env = buildTestEnv(root);

    const missing = await runInstallScript(
      ["--status", "--web-url", server.baseUrl],
      { env },
    );
    expect(missing.code).toBe(1);
    expect(missing.stderr).toContain("is not installed");

    const result = await runInstallScript(["--web-url", server.baseUrl], {
      env,
    });
    expect(result.code).toBe(0);
    const computerCalls = await readComputerCalls(server.computerLogPath);
    expect(computerCalls.map((c) => c.argv)).toEqual([
      ["auth", "status", "--json"],
      ["daemon", "restart"],
    ]);

    const connect = await runInstallScript(
      ["--connect", "--web-url", server.baseUrl],
      { env },
    );
    expect(connect.code).toBe(0);
    expect(connect.stdout).toContain("Done.");

    const status = await runInstallScript(
      ["--status", "--web-url", server.baseUrl],
      { env },
    );
    expect(status.code).toBe(0);
    expect(status.stdout).toContain("Daemon: running");
    expect(status.stdout).not.toContain("localmodels");
  });

  it("reassigns colliding Compose ports and preserves LiveKit RTC ports on rerun", async () => {
    const root = await createTempRoot();
    const fakeRepo = path.join(root, "fake-repo");
    const fakeBin = path.join(root, "fake-bin");
    const homeDir = path.join(root, "home");
    const xdgCache = path.join(root, "cache");
    const dockerLogPath = path.join(root, "docker-calls.log");
    const serverStartedPath = path.join(root, "server-started");
    await mkdir(path.join(fakeRepo, "scripts/install"), { recursive: true });
    await mkdir(path.join(fakeRepo, ".linger-runtime"), { recursive: true });
    await chmod(path.join(fakeRepo, ".linger-runtime"), 0o555);
    cleanups.push(async () => {
      await chmod(path.join(fakeRepo, ".linger-runtime"), 0o755);
    });
    await mkdir(fakeBin, { recursive: true });
    await mkdir(homeDir, { recursive: true });
    await mkdir(xdgCache, { recursive: true });
    await chmod(homeDir, 0o700);
    await chmod(xdgCache, 0o700);

    const copiedInstallPath = path.join(fakeRepo, "scripts/install/install.sh");
    await copyFile(installScriptPath, copiedInstallPath);
    await chmod(copiedInstallPath, 0o755);

    await writeFile(fakeRepo + "/docker-compose.yml", "services:\n  web:\n");
    await writeFile(
      path.join(fakeRepo, ".env.example"),
      [
        "WEB_PUBLIC_ORIGIN=http://localhost:3000",
        "AGENT_RUNNER_PUBLIC_GATEWAY_URL=ws://127.0.0.1:4319/v1/runner-gateway",
        "LIVEKIT_URL=ws://127.0.0.1:17880",
        "# POSTGRES_PORT=5432",
        "# TEAMHUB_HTTP_PORT=8080",
        "# WEB_HTTP_PORT=3000",
      ].join("\n") + "\n",
    );

    await writeFile(
      path.join(fakeBin, "docker"),
      `#!/bin/sh
set -eu
printf '%s\n' "$*" >> ${JSON.stringify(dockerLogPath)}
if [ "\${1:-}" = "compose" ] && [ "\${2:-}" = "version" ]; then
  printf '2.24.4\n'
  exit 0
fi
if [ "\${1:-}" = "compose" ] && [ "\${2:-}" = "ps" ]; then
  printf '127.0.0.1:5432->5432/tcp\n'
  exit 0
fi
if [ "\${1:-}" = "compose" ] && [ "\${2:-}" = "up" ]; then
  touch ${JSON.stringify(serverStartedPath)}
fi
exit 0
`,
      { mode: 0o755 },
    );

    const installerPath = path.join(root, "linger-computer.sh");
    const computerLogPath = path.join(root, "computer-calls.jsonl");
    await writeFile(
      installerPath,
      computerInstallerScript(computerLogPath, false),
    );
    await writeFakeCurl(
      fakeBin,
      "http://localhost:3001/install/linger-computer.sh",
      installerPath,
      serverStartedPath,
    );

    const result = await runInstallScript([], {
      scriptPath: copiedInstallPath,
      cwd: fakeRepo,
      env: {
        HOME: homeDir,
        XDG_CACHE_HOME: xdgCache,
        PATH: `${fakeBin}:/usr/local/bin:/usr/bin:/bin`,
        LINGER_INSTALL_BUSY_PORTS: "3000,17880,7881,7882",
      },
      input: ["1", "y", "n"].join("\n") + "\n",
    });

    expect(result.code).toBe(0);
    expect(result.stdout).toContain(
      "Port(s) already in use: 3000, 17880, 7881, 7882",
    );
    expect(result.stdout).toContain("[2/2] Connecting this computer to Linger");
    expect(result.stdout).toContain("Done.");

    const updatedEnv = await readFile(path.join(fakeRepo, ".env"), "utf8");
    expect(updatedEnv).toContain("WEB_HTTP_PORT=3001");
    expect(updatedEnv).toContain("WEB_PUBLIC_ORIGIN=http://localhost:3001");
    expect(updatedEnv).toContain("LIVEKIT_URL=ws://127.0.0.1:17881");
    expect(updatedEnv).not.toMatch(
      /^LIVEKIT_(HTTP_PORT|RTC_TCP_PORT|RTC_UDP_PORT)=/m,
    );
    expect(updatedEnv).toContain(
      "COMPOSE_FILE=docker-compose.yml:.local/compose.ports.yml",
    );
    expect(updatedEnv).not.toContain("POSTGRES_PORT=5433");
    const overridePath = path.join(fakeRepo, ".local/compose.ports.yml");
    const override = await readFile(overridePath, "utf8");
    expect(override).toContain(
      "entrypoint: /livekit-server --rtc.tcp_port 7883 --udp-port 7884",
    );
    expect(override).not.toContain("command:");
    expect(override).toContain("ports: !override");
    expect(override).toContain('"127.0.0.1:17881:7880"');
    expect(override).toContain(
      '"${LIVEKIT_RTC_BIND_ADDRESS:-127.0.0.1}:7883:7883"',
    );
    expect(override).toContain(
      '"${LIVEKIT_RTC_BIND_ADDRESS:-127.0.0.1}:7884:7884/udp"',
    );

    const dockerCalls = await readFile(dockerLogPath, "utf8");
    expect(dockerCalls).toContain("compose up --build --detach --wait");

    await rm(serverStartedPath);
    const repeated = await runInstallScript([], {
      scriptPath: copiedInstallPath,
      cwd: fakeRepo,
      env: {
        HOME: homeDir,
        XDG_CACHE_HOME: xdgCache,
        PATH: `${fakeBin}:/usr/local/bin:/usr/bin:/bin`,
        LINGER_INSTALL_BUSY_PORTS: "3000,17880,7881,7882",
      },
      input: ["1", "n"].join("\n") + "\n",
    });
    expect(repeated.code).toBe(0);
    expect(repeated.stdout).toContain("Starting Linger with Docker Compose...");
    expect(repeated.stdout).not.toContain("Port(s) already in use:");
    expect(await readFile(path.join(fakeRepo, ".env"), "utf8")).toBe(
      updatedEnv,
    );
    expect(await readFile(overridePath, "utf8")).toBe(override);

    const dockerPath = path.join(fakeBin, "docker");
    await writeFile(
      dockerPath,
      (await readFile(dockerPath, "utf8")).replace("2.24.4", "2.24.3"),
    );
    await rm(serverStartedPath);
    const unsupported = await runInstallScript([], {
      scriptPath: copiedInstallPath,
      cwd: fakeRepo,
      env: {
        HOME: homeDir,
        XDG_CACHE_HOME: xdgCache,
        PATH: `${fakeBin}:/usr/local/bin:/usr/bin:/bin`,
        LINGER_INSTALL_BUSY_PORTS: "3001,17881,7883",
      },
      input: ["1", "y"].join("\n") + "\n",
    });
    expect(unsupported.code).toBe(1);
    expect(unsupported.stderr).toContain(
      "requires Docker Compose 2.24.4 or later",
    );
    expect(await readFile(path.join(fakeRepo, ".env"), "utf8")).toBe(
      updatedEnv,
    );
    expect(await readFile(overridePath, "utf8")).toBe(override);
  });

  it("validates CLI flags, conflicting modes, and standalone menu outside repo", async () => {
    const root = await createTempRoot();
    const env = buildTestEnv(root);

    const shortHelp = await runInstallScript(["-h"], { env });
    expect(shortHelp.code).toBe(0);
    expect(shortHelp.stdout).toContain("--web-url");

    const unknown = await runInstallScript(["--bogus"], { env });
    expect(unknown.code).toBe(1);
    expect(unknown.stderr).toContain("Unknown option: --bogus");

    const retired = await runInstallScript(["--remove"], { env });
    expect(retired.code).toBe(1);
    expect(retired.stderr).toContain("Unknown option: --remove");

    const conflict = await runInstallScript(["--connect", "--status"], {
      env,
    });
    expect(conflict.code).toBe(1);
    expect(conflict.stderr).toContain(
      "Options --connect and --status cannot be combined",
    );

    const missingUrl = await runInstallScript(["--web-url"], { env });
    expect(missingUrl.code).toBe(1);
    expect(missingUrl.stderr).toContain("--web-url requires an origin URL");

    const invalidUrl = await runInstallScript(["--web-url", "not-a-url"], {
      env,
    });
    expect(invalidUrl.code).toBe(1);
    expect(invalidUrl.stderr).toContain("Invalid Linger server URL");

    const standaloneDir = path.join(root, "standalone");
    await mkdir(standaloneDir, { recursive: true });
    const standalonePath = path.join(standaloneDir, "install.sh");
    await copyFile(installScriptPath, standalonePath);
    await chmod(standalonePath, 0o755);

    const saHelp = await runInstallScript(["--help"], {
      scriptPath: standalonePath,
      cwd: standaloneDir,
      env,
    });
    expect(saHelp.code).toBe(0);
    expect(saHelp.stdout).toContain("Usage: ./install.sh");

    const saMenu = await runInstallScript(["--web-url", "http://127.0.0.1:9"], {
      scriptPath: standalonePath,
      cwd: standaloneDir,
      env,
      input: "9\n",
    });
    expect(saMenu.code).toBe(1);
    expect(saMenu.stdout).not.toContain("Docker Compose");
    expect(saMenu.stderr).toContain("Invalid choice: 9");
  });

  it("supports custom URL retry and skipping the connection", async () => {
    const root = await createTempRoot();
    await mkdir(path.join(root, "home"), { recursive: true });
    const server = await startMockLingerServer(root, false);
    const standaloneDir = path.join(root, "standalone");
    await mkdir(standaloneDir, { recursive: true });
    const standalonePath = path.join(standaloneDir, "install.sh");
    await copyFile(installScriptPath, standalonePath);
    await chmod(standalonePath, 0o755);

    const customRetry = await runInstallScript(
      ["--web-url", "http://127.0.0.1:9"],
      {
        scriptPath: standalonePath,
        cwd: standaloneDir,
        env: buildTestEnv(root),
        input:
          ["1", "bad-url", "http://127.0.0.1:9", "n", server.baseUrl].join(
            "\n",
          ) + "\n",
      },
    );
    expect(customRetry.code).toBe(0);
    expect(customRetry.stdout).toContain("Invalid URL");
    expect(customRetry.stdout).toContain(
      `Found Linger server at ${server.baseUrl}`,
    );
    expect(customRetry.stdout).toContain("Done.");

    const skipResult = await runInstallScript(
      ["--web-url", "http://127.0.0.1:9"],
      {
        scriptPath: standalonePath,
        cwd: standaloneDir,
        env: buildTestEnv(root),
        input: "2\n",
      },
    );
    expect(skipResult.code).toBe(0);
    expect(skipResult.stdout).toContain(
      "When your Linger server is running, connect with:",
    );
    expect(skipResult.stdout).toContain(
      "./install.sh --connect --web-url http://127.0.0.1:9",
    );
  });

  it("handles Compose port decline, owner retry, and explicit URL reset", async () => {
    const root = await createTempRoot();
    const fakeRepo = path.join(root, "fake-repo");
    const fakeBin = path.join(root, "fake-bin");
    const homeDir = path.join(root, "home");
    const xdgCache = path.join(root, "cache");
    const teamhubLog = path.join(root, "teamhub.log");
    await mkdir(path.join(fakeRepo, "scripts/install"), { recursive: true });
    await mkdir(fakeBin, { recursive: true });
    await mkdir(homeDir, { recursive: true });
    await mkdir(xdgCache, { recursive: true });
    await chmod(homeDir, 0o700);
    await chmod(xdgCache, 0o700);

    const copiedInstallPath = path.join(fakeRepo, "scripts/install/install.sh");
    await copyFile(installScriptPath, copiedInstallPath);
    await chmod(copiedInstallPath, 0o755);

    await writeFile(fakeRepo + "/docker-compose.yml", "services:\n  web:\n");
    await writeFile(
      path.join(fakeRepo, ".env.example"),
      "WEB_PUBLIC_ORIGIN=http://localhost:3000\n# WEB_HTTP_PORT=3000\n",
    );

    const server = await startMockLingerServer(root, false);
    const serverPort = new URL(server.baseUrl).port;

    await writeFile(
      path.join(fakeBin, "docker"),
      `#!/bin/sh
set -eu
if [ "\${1:-}" = "compose" ] && [ "\${2:-}" = "version" ]; then
  printf 'Docker Compose version v2.40.2\n'
  exit 0
fi
if [ "\${1:-}" = "compose" ] && [ "\${2:-}" = "exec" ]; then
  cat > ${JSON.stringify(teamhubLog)}
  exit 0
fi
exit 0
`,
      { mode: 0o755 },
    );

    const installerPath = path.join(root, "linger-computer.sh");
    await writeFile(
      installerPath,
      computerInstallerScript(server.computerLogPath, false),
    );
    await writeFakeCurl(
      fakeBin,
      `${server.baseUrl}/install/linger-computer.sh`,
      installerPath,
    );

    const env: NodeJS.ProcessEnv = {
      HOME: homeDir,
      XDG_CACHE_HOME: xdgCache,
      PATH: `${fakeBin}:/usr/local/bin:/usr/bin:/bin`,
      LINGER_INSTALL_BUSY_PORTS: "3000",
    };

    const declinedPorts = await runInstallScript([], {
      scriptPath: copiedInstallPath,
      cwd: fakeRepo,
      env,
      input: ["1", "n"].join("\n") + "\n",
    });
    expect(declinedPorts.code).toBe(1);
    expect(declinedPorts.stderr).toContain("Free those ports");

    await writeFile(
      path.join(fakeRepo, ".env"),
      `WEB_PUBLIC_ORIGIN=${server.baseUrl}\nWEB_HTTP_PORT=${serverPort}\n`,
    );

    const resetExplicit = await runInstallScript(
      ["--web-url", "http://127.0.0.1:9"],
      {
        scriptPath: copiedInstallPath,
        cwd: fakeRepo,
        env: { ...env, LINGER_INSTALL_BUSY_PORTS: "" },
        input: ["1", "y", "", "short", ""].join("\n") + "\n",
      },
    );
    expect(resetExplicit.code).toBe(0);
    expect(resetExplicit.stdout).toContain(
      "Password must be at least 8 characters",
    );
    expect(resetExplicit.stdout).toContain(
      `Linger server is ready at ${server.baseUrl}`,
    );
    expect((await readFile(teamhubLog, "utf8")).trim()).toBe("test1234");
    expect(resetExplicit.stdout).toContain("Done.");
  });
});

describe("scripts/install/install.ps1", () => {
  it("keeps scripts/install/install.ps1 free of CJK and aligned with CLI flags and helpers", async () => {
    const ps1 = await readFile(
      path.join(repositoryRoot, "scripts", "install", "install.ps1"),
      "utf8",
    );
    expect(ps1.startsWith("#requires -Version 5.1")).toBe(true);
    expect(/[\u3400-\u9fff\uf900-\ufaff]/.test(ps1)).toBe(false);

    for (const flag of [
      "--web-url",
      "--connect",
      "--status",
      "-y",
      "--yes",
      "-h",
      "--help",
    ]) {
      expect(ps1).toContain(flag);
    }
    for (const retired of ["--up", "--remove", "--purge", "--update"]) {
      expect(ps1).not.toContain(`'${retired}'`);
    }

    expect(ps1).toContain("SetAccessRuleProtection($true, $false)");
    expect(ps1).toContain("[IO.Path]::PathSeparator");
    expect(ps1).toContain(
      "Set-DotEnvKey $EnvPath 'COMPOSE_FILE' \"docker-compose.yml$sep$overrideRel\"",
    );
    expect(ps1).toContain("--rtc.tcp_port");
    expect(ps1).toContain("Docker Compose 2.24.4 or later");
    expect(ps1).toContain(
      "Reminder: change the default password in Settings -> Security.",
    );
    expect(ps1).toContain("Test-IsElevated");
    expect(ps1).toContain("SystemRoot");
    expect(ps1).toContain("PATHEXT");
    expect(ps1).toContain("pi.cmd");
    expect(ps1).toContain("@('auth', 'status', '--json')");
    expect(ps1).toContain("[1/2] Checking Linger server");
    expect(ps1).toContain("[2/2] Connecting this computer to Linger");
    for (const retired of [
      "PI_CODING_AGENT_DIR",
      "gateway-home",
      "localmodels",
      "Invoke-Stack",
      "LINGER_STACK_SCRIPT",
    ]) {
      expect(ps1).not.toContain(retired);
    }
  });

  // Linux CI has no PowerShell runtime; scripts/install/install.tests.ps1 runs
  // natively on Windows (PS 5.1 & PS 7) and via this Windows-gated case.
  it.runIf(process.platform === "win32")(
    "runs the PowerShell behavioral branch suite for scripts/install/install.ps1",
    async () => {
      const ps1 = path.join(
        repositoryRoot,
        "scripts",
        "install",
        "install.ps1",
      );
      const suite = path.join(
        repositoryRoot,
        "scripts",
        "install",
        "install.tests.ps1",
      );
      const { stdout } = await execFileAsync(
        "powershell.exe",
        [
          "-NoProfile",
          "-ExecutionPolicy",
          "Bypass",
          "-File",
          suite,
          "-InstallScriptPath",
          ps1,
        ],
        { cwd: repositoryRoot, encoding: "utf8", timeout: 120_000 },
      );
      expect(stdout).toContain("ASSERTIONS PASSED");
    },
    // Longer than the suite's own 120 s limit, so vitest does not end it first.
    180_000,
  );

  it("documents the Windows guided installer command in README.md", async () => {
    const readme = await readFile(
      path.join(repositoryRoot, "README.md"),
      "utf8",
    );
    expect(readme).toContain(
      "powershell -ExecutionPolicy Bypass -File .\\scripts\\install\\install.ps1",
    );
  });
});

// The localmodels release generates stack.sh and stack.ps1 as a pair; the
// desktop distributions read their kit pins from stack.sh.
describe("scripts/installs", () => {
  it("keeps stack.ps1 release pins aligned with stack.sh", async () => {
    const [stackSh, stackPs1] = await Promise.all([
      readFile(
        path.join(repositoryRoot, "scripts", "installs", "stack.sh"),
        "utf8",
      ),
      readFile(
        path.join(repositoryRoot, "scripts", "installs", "stack.ps1"),
        "utf8",
      ),
    ]);
    const shVersion = stackSh.match(/^STACK_VERSION='([^']+)'/m)?.[1];
    const shCommit = stackSh.match(/^STACK_SOURCE_COMMIT='([^']+)'/m)?.[1];
    const shNpm = stackSh.match(/^STACK_NPM_VERSION='([^']+)'/m)?.[1];
    expect(shVersion).toBeTruthy();
    expect(shCommit).toBeTruthy();
    expect(shNpm).toBeTruthy();
    expect(stackPs1).toContain(`$StackVersion = '${shVersion}'`);
    expect(stackPs1).toContain(`$StackSourceCommit = '${shCommit}'`);
    expect(stackPs1).toContain(`$StackNpmVersion = '${shNpm}'`);
  });
});

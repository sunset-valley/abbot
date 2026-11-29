import { execFile } from "node:child_process";
import { readFileSync, lstatSync } from "node:fs";
import { basename, isAbsolute } from "node:path";
// The Daemon puts the Computer tools on NODE_PATH so Pi can load this
// extension. Node has read it by now; put back the value Pi inherited so the
// commands Pi starts never resolve a package from the tools.
if (process.env.LINGER_PI_INHERITED_NODE_PATH !== undefined) {
  if (process.env.LINGER_PI_INHERITED_NODE_PATH)
    process.env.NODE_PATH = process.env.LINGER_PI_INHERITED_NODE_PATH;
  else delete process.env.NODE_PATH;
  delete process.env.LINGER_PI_INHERITED_NODE_PATH;
}
// The Daemon executable that judges a bash command before Pi runs it; the commands Pi starts do not inherit it.
const shellTextHook = process.env.LINGER_PI_SHELL_TEXT_HOOK;
delete process.env.LINGER_PI_SHELL_TEXT_HOOK;
// An installed Pi may alias bare package imports to its own version. Resolve
// the pinned public entry by URL so this adapter keeps its shipped API.
const { createMcpExtension } = await import(
  new URL(
    "../node_modules/@earendil-works/pi-coding-agent/dist/bundle/index.js",
    import.meta.url,
  ).href
);

// This explicit extension uses Pi's public MCP implementation. It does not
// discover ambient configuration or create another Agent execution loop.
export function loadManagedMcpConfig(configPath) {
  if (!configPath || !isAbsolute(configPath)) {
    throw new Error("Managed Pi MCP configuration is missing");
  }
  const stat = lstatSync(configPath);
  if (!stat.isFile() || stat.isSymbolicLink() || stat.size > 1024 * 1024) {
    throw new Error("Managed Pi MCP configuration is unsafe");
  }
  if ((stat.mode & 0o077) !== 0) {
    throw new Error("Managed Pi MCP configuration must be private");
  }
  const parsed = JSON.parse(readFileSync(configPath, "utf8"));
  const servers = Object.entries(parsed.mcpServers ?? {})
    .sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
    .map(([name, config]) => {
      const url = new URL(config.url);
      if (
        config.type !== "http" ||
        url.protocol !== "http:" ||
        url.hostname !== "127.0.0.1" ||
        url.username ||
        url.password ||
        config.command ||
        config.headers ||
        config.auth ||
        config.oauth
      ) {
        throw new Error("Managed Pi MCP requires a bound local proxy");
      }
      return {
        name,
        config: {
          type: "http",
          url: url.href,
          exposure: "direct",
          timeout: config.tool_timeout_sec ?? 180,
        },
        source: configPath,
        scope: "extension",
      };
    });
  return { servers, autoEnableCodemode: false, errors: [] };
}

function isMcpToolName(name) {
  return (
    name.startsWith("mcp__") ||
    name === "list_mcp_resources" ||
    name === "read_mcp_resource"
  );
}

/**
 * Keeps built-in tools in their declared order at the front of the prompt and
 * sorts MCP tools lexicographically at the tail so token-0 tool declarations
 * stay byte-identical across async server connects.
 */
export function sortActiveToolNames(toolNames) {
  const nonMcp = [];
  const mcp = [];
  for (const name of toolNames) {
    if (isMcpToolName(name)) mcp.push(name);
    else nonMcp.push(name);
  }
  mcp.sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
  return [...nonMcp, ...mcp];
}

const TEAMHUB_SUBCOMMAND_PATTERN = /^[a-z][a-z0-9-]*$/u;

/**
 * Refuses a bash call whose TeamHub text the shell would corrupt, by invoking
 * the Daemon's shell-text-hook. A fast path skips the hook unless the command
 * names teamhub and contains characters that bash can expand. A hook that
 * cannot run lets the call proceed.
 */
export async function refuseRewrittenShellText(event, hook = shellTextHook) {
  const command = event?.input?.command;
  if (
    !hook ||
    event?.toolName !== "bash" ||
    typeof command !== "string" ||
    !command.includes("teamhub") ||
    !/[$`]/u.test(command)
  ) {
    return undefined;
  }
  const payload = { tool_name: "bash", tool_input: { command } };
  const reason = await new Promise((resolve) => {
    const child = execFile(
      hook,
      ["shell-text-hook"],
      { timeout: 10_000 },
      (error, _stdout, stderr) => {
        resolve(error?.code === 2 ? stderr.trim() : "");
      },
    );
    child.stdin?.on("error", () => {});
    child.stdin?.end(JSON.stringify(payload));
  });
  return reason ? { block: true, reason } : undefined;
}

function stripHereBodies(script) {
  if (!script.includes("<<")) return script;
  const lines = script.split(/\r?\n/u);
  const kept = [];
  const pending = [];
  for (const line of lines) {
    if (pending.length > 0) {
      const { delim, stripTabs } = pending[0];
      if ((stripTabs ? line.replace(/^\t+/u, "") : line) === delim) {
        pending.shift();
      }
      continue;
    }
    kept.push(line);
    const matches = line.matchAll(
      /(?<!<)<<(?!<)(-?)[ \t]*(?:'([^']+)'|"([^"]+)"|\\?([A-Za-z_][A-Za-z0-9_]*))/gu,
    );
    for (const match of matches) {
      const delim = match[2] ?? match[3] ?? match[4];
      if (delim) pending.push({ delim, stripTabs: match[1] === "-" });
    }
  }
  return kept.join("\n");
}

function findTeamHubTail(segment) {
  let rest = segment.trim();
  let hadParen = false;
  while (rest.length > 0) {
    const next = rest.replace(
      /^(?:(?:\$\(|\()+\s*|[A-Za-z_][A-Za-z0-9_]*=(?:"[^"]*"|'[^']*'|[^\s"'`]*)\s+)/u,
      "",
    );
    if (next.length >= rest.length) break;
    if (/^(?:\$\(|\()/u.test(rest)) hadParen = true;
    rest = next;
  }
  let program;
  let tail;
  if (rest.startsWith('"') || rest.startsWith("'")) {
    const close = rest.indexOf(rest[0], 1);
    if (close < 0) return undefined;
    program = rest.slice(1, close);
    tail = rest.slice(close + 1);
  } else {
    const match = /^(\S+)([\s\S]*)$/u.exec(rest);
    if (!match) return undefined;
    program = match[1];
    tail = match[2];
  }
  if (basename(program.replace(/\/+$/u, "")) !== "teamhub") return undefined;
  const trimmedTail = tail.trim();
  return hadParen ? trimmedTail.replace(/\s*\)+$/u, "") : trimmedTail;
}

function stripQuotedText(text) {
  return text.replace(/'[^']*'|"(?:\\.|[^"\\])*"/gu, '""');
}

/**
 * Normalizes a bash command into a retry signature for the
 * consecutive-failure loop guard. Help/schema lookups return undefined so
 * checking flags never counts toward or triggers a block.
 */
export function shellFailureSignature(toolName, command) {
  if (toolName !== "bash" || typeof command !== "string") {
    return undefined;
  }
  let effective = command;
  if (effective.startsWith(PIPEFAIL_PREFIX)) {
    effective = effective.slice(PIPEFAIL_PREFIX.length);
  }
  const trimmed = effective.trim();
  if (!trimmed) return undefined;
  const cleaned = stripHereBodies(effective).replace(/\\\r?\n/gu, "");
  const segments = cleaned
    .split(/(?:\r?\n|;|&&|\|\||\|&|\||[{}])/u)
    .map((part) => part.trim())
    .filter((part) => part.length > 0 && !part.startsWith("#"));
  let lastTeamHubTail;
  for (const segment of segments) {
    const tail = findTeamHubTail(segment);
    if (tail !== undefined) lastTeamHubTail = tail;
  }
  if (lastTeamHubTail !== undefined) {
    const unquotedTail = stripQuotedText(lastTeamHubTail).trim();
    const words = unquotedTail ? unquotedTail.split(/\s+/u) : [];
    if (
      words.some(
        (word) => word === "--help" || word === "-h" || word === "--schema",
      )
    ) {
      return undefined;
    }
    const subcommands = [];
    for (const word of words) {
      if (!TEAMHUB_SUBCOMMAND_PATTERN.test(word) || subcommands.length >= 2) {
        break;
      }
      subcommands.push(word);
    }
    return subcommands.length > 0
      ? `teamhub ${subcommands.join(" ")}`
      : "teamhub";
  }
  if (
    segments.length === 1 &&
    stripQuotedText(segments[0])
      .split(/\s+/u)
      .some((word) => word === "--help" || word === "--schema")
  ) {
    return undefined;
  }
  return `${toolName}:${trimmed.replace(/\s+/gu, " ")}`;
}

const FAILURE_LOOP_WARN_THRESHOLD = 3;
const FAILURE_LOOP_BLOCK_THRESHOLD = 5;

class FailureLoopTracker {
  #streakSignature = "";
  #streakCount = 0;

  reset() {
    this.#streakSignature = "";
    this.#streakCount = 0;
  }

  beforeToolCall(event) {
    if (event?.toolName !== "bash") {
      return undefined;
    }
    const signature = shellFailureSignature(
      event.toolName,
      event.input?.command,
    );
    if (
      signature &&
      signature === this.#streakSignature &&
      this.#streakCount >= FAILURE_LOOP_BLOCK_THRESHOLD
    ) {
      const isTeamHub = signature.startsWith("teamhub");
      return {
        block: true,
        reason: isTeamHub
          ? `[Linger loop guard] Blocked after ${this.#streakCount} consecutive failures of ${signature}. Stop retrying minor variations: run "${signature} --help" to check file/stdin flags, change approach (for example write input files with the write tool), or stop and explain the blocker to the user.`
          : `[Linger loop guard] Blocked after ${this.#streakCount} consecutive failures of ${signature}. Do not keep retrying the same failing command; inspect the error, change approach, or stop and explain the blocker to the user.`,
      };
    }
    return undefined;
  }

  onToolResult(event) {
    if (event?.isError !== true) {
      this.#streakSignature = "";
      this.#streakCount = 0;
      return undefined;
    }
    if (event.toolName !== "bash") {
      return undefined;
    }
    const signature = shellFailureSignature(
      event.toolName,
      event.input?.command,
    );
    if (!signature) {
      return undefined;
    }
    if (signature === this.#streakSignature) {
      this.#streakCount += 1;
    } else {
      this.#streakSignature = signature;
      this.#streakCount = 1;
    }
    if (this.#streakCount === FAILURE_LOOP_WARN_THRESHOLD) {
      const existingContent = Array.isArray(event.content) ? event.content : [];
      const isTeamHub = signature.startsWith("teamhub");
      const guidance = isTeamHub
        ? `Do not keep retrying minor quoting or syntax tweaks; check "${signature} --help" for file/stdin options, change approach, or report the blocker.`
        : "Do not keep retrying the same failing command; inspect the error, change approach, or report the blocker.";
      return {
        content: [
          ...existingContent,
          {
            type: "text",
            text: `\n\n[Linger loop guard] ${signature} has failed ${this.#streakCount} times in a row. ${guidance}`,
          },
        ],
        ...(event.structuredContent !== undefined
          ? { structuredContent: event.structuredContent }
          : {}),
      };
    }
    return undefined;
  }
}

export function createFailureLoopTracker() {
  return new FailureLoopTracker();
}

const managedMcpExtension = createMcpExtension({
  // Managed servers register through the extension API so a resident process
  // can attach or replace them between Runs without restarting Pi.
  loadConfig: () => ({ servers: [], autoEnableCodemode: false, errors: [] }),
  updateConfig: () => {
    throw new Error("Operation MCP configuration is immutable");
  },
});

// PERMISSION_REVIEW names the Daemon's review dialog. Pi forwards the dialog
// over RPC; the Daemon answers with a JSON verdict, {"allow", "message"}.
export const PERMISSION_REVIEW = "linger.permission_review";

// MCP_SYNC_COMMAND reloads the managed MCP config file into a resident Pi
// process before a Run adopts it; MCP_SYNC_DIALOG reports its structured result.
export const MCP_SYNC_COMMAND = "linger-sync-mcp";
export const MCP_SYNC_DIALOG = "linger.mcp_sync";

// reviewedTool reports whether a call goes to the Daemon's permission review:
// shell commands and MCP tools.
export function reviewedTool(toolName) {
  return toolName === "bash" || toolName.startsWith("mcp__");
}

export const PIPEFAIL_PREFIX =
  'if [ -n "${BASH_VERSION:-}${ZSH_VERSION:-}" ]; then set -o pipefail; fi\n';

/**
 * Enables pipefail for each bash call without spawning an extra subshell,
 * guarded on BASH_VERSION/ZSH_VERSION so a POSIX sh fallback without pipefail
 * does not abort. Runs only after the shell text check and permission review
 * pass so reviewers and allowlists inspect the original command. Under
 * pipefail, pipelines whose downstream reader closes early (such as | head)
 * can exit with SIGPIPE (141); a command that wants to opt out can run
 * `set +o pipefail`.
 */
export function enablePipefail(event) {
  if (event.toolName !== "bash") return;
  const command = event.input?.command;
  if (typeof command !== "string" || command.startsWith(PIPEFAIL_PREFIX))
    return;
  event.input.command = `${PIPEFAIL_PREFIX}${command}`;
}

// reviewToolCall asks the Daemon about one call and blocks it unless the
// verdict allows it. A missing or unreadable answer blocks the call.
// The Daemon allows every call of a Run without permission review.
export async function reviewToolCall(event, ui, signal) {
  if (!reviewedTool(event.toolName)) return undefined;
  const answer = await ui.input(
    PERMISSION_REVIEW,
    JSON.stringify({ toolName: event.toolName, input: event.input ?? {} }),
    signal ? { signal } : undefined,
  );
  let verdict;
  try {
    verdict = JSON.parse(answer ?? "");
  } catch {
    verdict = undefined;
  }
  if (verdict?.allow === true) return undefined;
  return {
    block: true,
    reason:
      typeof verdict?.message === "string" && verdict.message
        ? verdict.message
        : `${event.toolName} was not approved`,
  };
}

/**
 * Mounts Pi's MCP extension behind the managed config file and registers the
 * sync command a resident Pi process uses when a Run attaches or changes its
 * MCP servers.
 */
export async function mountManagedMcp(
  pi,
  configPath,
  mountExtension = managedMcpExtension,
) {
  const pendingChanges = [];
  let syncError = "";
  const shadow = (target, props) =>
    Object.create(
      target,
      Object.fromEntries(
        Object.entries(props).map(([key, value]) => [
          key,
          { value, enumerable: true, configurable: true },
        ]),
      ),
    );
  const mcpPi = shadow(pi, {
    on: (event, handler) => {
      if (event !== "mcp_servers_change") return pi.on(event, handler);
      return pi.on(event, (ev, ctx) => {
        let pending;
        try {
          // Only hard runtime errors fail warm attach; per-server connection
          // warnings pass through just as they do on a cold start.
          const wrappedUi = shadow(ctx.ui, {
            notify: (message, type) => {
              if (type === "error") {
                const text = String(message ?? "").trim();
                if (text)
                  syncError = syncError ? `${syncError}\n${text}` : text;
              }
              ctx.ui.notify(message, type);
            },
          });
          pending = Promise.resolve(
            handler(ev, shadow(ctx, { ui: wrappedUi })),
          );
        } catch (error) {
          pending = Promise.reject(error);
        }
        pendingChanges.push(pending);
        return pending;
      });
    },
  });

  await mountExtension(mcpPi);
  for (const entry of loadManagedMcpConfig(configPath).servers) {
    pi.registerMcpServer(entry.name, entry.config);
  }

  const awaitChanges = async (mutated, phase) => {
    if (mutated === 0) return;
    if (pendingChanges.length === 0) {
      throw new Error(`MCP server change handler did not run on ${phase}`);
    }
    await Promise.all(pendingChanges.splice(0));
  };

  const sync = async () => {
    const desired = new Map(
      loadManagedMcpConfig(configPath).servers.map((entry) => [
        entry.name,
        entry.config,
      ]),
    );
    pendingChanges.length = 0;
    let removed = 0;
    for (const existing of pi.getMcpServers()) {
      const wanted = desired.get(existing.name);
      if (
        wanted &&
        JSON.stringify(existing.config) === JSON.stringify(wanted)
      ) {
        continue;
      }
      pi.unregisterMcpServer(existing.name);
      removed += 1;
    }
    await awaitChanges(removed, "removal");

    syncError = "";
    pendingChanges.length = 0;
    const remaining = new Map(
      pi
        .getMcpServers()
        .map((server) => [server.name, JSON.stringify(server.config)]),
    );
    let added = 0;
    for (const [name, config] of desired) {
      if (remaining.get(name) === JSON.stringify(config)) continue;
      pi.registerMcpServer(name, config);
      added += 1;
    }
    await awaitChanges(added, "registration");
    return syncError ? { ok: false, error: syncError } : { ok: true };
  };

  pi.registerCommand(MCP_SYNC_COMMAND, {
    description: "Synchronize managed MCP servers for the adopted Run",
    handler: async (_args, ctx) => {
      let verdict;
      try {
        verdict = await sync();
      } catch (error) {
        verdict = {
          ok: false,
          error: error instanceof Error ? error.message : String(error),
        };
      }
      await ctx.ui.input(MCP_SYNC_DIALOG, JSON.stringify(verdict));
    },
  });
}

// The Daemon loads this extension for every Pi Run to enforce bash pipefail,
// the shell-text-hook check, the consecutive shell failure loop guard,
// permission review, and managed MCP servers. The review hook stays on
// because a resident Pi process may serve a reviewed Run after an unreviewed
// one. A call a shell guard refuses never reaches review, and a refused call is
// neither run nor rewritten.
export default async function managedExtension(pi) {
  const failureLoop = createFailureLoopTracker();
  pi.on("tool_call", async (event, ctx) => {
    const blocked =
      (await refuseRewrittenShellText(event, shellTextHook)) ??
      failureLoop.beforeToolCall(event) ??
      (await reviewToolCall(event, ctx.ui, ctx.signal));
    if (blocked) return blocked;
    enablePipefail(event);
    return undefined;
  });
  pi.on("tool_result", (event) => failureLoop.onToolResult(event));
  if (process.env.LINGER_PI_MANAGED_MCP_CONFIG) {
    await mountManagedMcp(pi, process.env.LINGER_PI_MANAGED_MCP_CONFIG);
  }
  // Register after mountManagedMcp so createMcpExtension's before_agent_start
  // (waitForDirectServers) finishes initialize + tools/list + registerTool
  // before we sort active tool names.
  pi.on("before_agent_start", () => {
    failureLoop.reset();
    if (
      typeof pi.getActiveTools !== "function" ||
      typeof pi.setActiveTools !== "function"
    ) {
      return undefined;
    }
    const current = pi.getActiveTools();
    const sorted = sortActiveToolNames(current);
    if (
      sorted.length !== current.length ||
      sorted.some((name, index) => name !== current[index])
    ) {
      pi.setActiveTools(sorted);
    }
    return undefined;
  });
}

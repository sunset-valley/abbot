# BYOK and Model Source

Verify Bring-Your-Own-Key (BYOK) endpoint setup and switching, managed Pi provisioning for BYOK on Pi, Desktop quit/resume with BYOK, and model scheduling across Linux, macOS, and Windows. The local model library is retired: a Computer accepts only `subscription` or `byok` as its model source.

Use the [shared execution and evidence rules](README.md).
Desktop app packaging, installer loopback auth, and native service lifecycle live in [Desktop Client and Local Installer](desktop-and-installer.md).
Standalone CLI Computer installation and desktop/browser MCP tools live in [Local Computer](local-computer.md).

Authoritative references:

- [Model Source](../../../../docs/model-source.md)
- [Model Scheduling](../../../../docs/model-scheduling.md)
- [Desktop Release](../../../../docs/desktop-release.md)
- [Model Source / BYOK contract](../../../../contracts/openapi/components/model-source.yaml)
- [Local Installation engine](../../../../packages/local-installation/AGENTS.md)
- [Local Computer Daemon](../../../../apps/computer/local-daemon/README.md)

## Architecture and control planes

Linger delegates harness provisioning and local Bifrost gateway management to the **pinned, self-contained Python 3.12 `localmodels` kit** (`@simplexai/localmodels-<target>`, pinned in `apps/desktop/distribution/*.json` and `scripts/installs/stack.sh` / `stack.ps1`). Neither system Python nor `uv` is used.

Two control planes operate on that kit:

1. **Setup, Resume, Quit and Uninstall:** Desktop or the standalone Installer → `@linger/local-installation` → verified `localmodels` kit for managed harness install/profile descriptors, BYOK, and teardown (`harness status/plan/apply`, `source check/models/apply`), alongside `linger-computer-daemon probe-runtimes --json` (`LINGER_COMPUTER_DAEMON`) as the single source of truth for CLI Runtime discovery, version compatibility, and authentication status.
2. **Post-install management:** TeamHub (`/model-source*`) → Agent Service (`execute` kind `model_source`) → Go Local Computer Daemon (`internal/localmodels/{source,source_gateway,pi_runtime,pi_provisioner}.go`).

Computer version floors enforced by Agent Service (`apps/node-services/src/agent/runner-gateway/local-computer-management.ts`):

- `≥ 0.53.0`: stop a single background `model_invoke` call to yield for foreground chat.
- `≥ 0.54.0`: `model_source` commands.
- `≥ 0.55.0`: Pi background `model_invoke` for Memory/Wiki (runs on Pi's default model without tools/session; never falls back to Codex or Claude Code).
- `≥ 0.56.0`: BYOK endpoint addressing (`base_url`, `path`, `endpoint`, `protocol`) and `byok_endpoint` in `runner.welcome` `service_features`.

## Automated checks to reuse first

No Playwright E2E spec currently covers BYOK form submission against real TeamHub + PostgreSQL; real-stack coverage requires the live journeys below.

Run the cross-platform helper first (`node .agents/skills/verify-linger/scripts/verify-local-client.mjs`), or invoke focused suites directly:

| Scope                                    | Focused command                                                                                                                                                                                                                        |
| ---------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Shared BYOK endpoint & protocol rules    | `pnpm --filter @linger/service-kit exec vitest run src/byok-endpoint.test.ts`                                                                                                                                                          |
| Local Installation BYOK                  | `pnpm --filter @linger/local-installation exec vitest run src/byok-source.test.ts src/localmodels-tool.test.ts`                                                                                                                        |
| Go Daemon `localmodels` & `model_source` | `(cd apps/computer/local-daemon && go test -count=1 ./internal/localmodels ./internal/daemon -run 'Test(PiProvisioner\|EnsurePi\|Overlay\|ModelSource\|AgentRuntimeModel\|HandleModelSource\|ModelInvoke)')`                           |
| Agent Service HTTP, gateway & queue      | `pnpm --filter @linger/node-services exec vitest run tests/agent/executor/http/local-computer-model-source-http.test.ts tests/agent/runner-gateway/runner-gateway-model-source.test.ts tests/agent/runner-gateway/model-queue.test.ts` |
| TeamHub Postgres integration             | `apps/teamhub/scripts/with-test-database.sh go test -C apps/teamhub ./tests/integration -run 'TestLocalComputerModelSource'`                                                                                                           |
| Windows install script Pester tests      | On Windows x64: `scripts/install/install.tests.ps1` and `pnpm --filter @linger/local-installation exec vitest run src/windows-private.native.test.ts`                                                                                  |

## BYOK setup and switching

**Setup:** Online Computer at `≥ 0.56.0` (separately verify `< 0.56.0` returns `MODEL_SOURCE_UNAVAILABLE` when testing upgrade gating). Use a disposable test key against a real OpenAI-compatible or Anthropic endpoint — or, for deterministic loopback smoke only, the kit's stub server (`PYTHONPATH=$K/modules $K/python/bin/python3.12 -P -s -m localmodels.debug_stub_server --bind 127.0.0.1 --port 18950 --model stub-model`, which must be labeled as a simulated endpoint in `proof.json` rather than real provider acceptance).

**Journey:**

1. Open **Settings › Models** (and separately test Setup/Installer BYOK panel). Confirm Settings offers BYOK (no Subscription switch).
2. Switch Runtime across **Claude Code**, **Codex**, and **Pi**: confirm default path is `/v1` and default endpoints update to `/messages` (Anthropic Messages), `/responses` (OpenAI Responses), and `/chat/completions` (OpenAI Chat Completions).
3. Test custom addressing: enter a custom path (such as `/api/paas/v4`) or omit path/endpoint with `-` / empty beside a full URL. Confirm the preview shows exact `base_url + path + endpoint` and derived wire format with zero probing; confirm invalid path characters (`?`, `#`, spaces, `\`) and SSRF/metadata URLs (`http://169.254.169.254/latest`) are rejected.
4. Click **List models** (refresh): confirm request targets `base_url + path + /models` and populates the combobox (with context window labels when returned), while still accepting manually typed model IDs.
5. **Error pass-through:** Test with an invalid API key → confirm the floating danger toast stays visible (does not auto-dismiss) and displays the Computer's exact message with URL and HTTP `401` (`BYOK_AUTH_FAILED`). Test an invalid path/model → confirm HTTP `404` (`BYOK_NOT_FOUND`) with exact URL. Confirm editing inputs clears stale test toasts and changing base URL/path/key clears listed models.
6. Enter valid endpoint, key, and model → click **Test** → confirm success toast shows `Connected`, model ID, context window, wire format, and exact URL.
7. **Active-Run guard:** Start a long-running Agent Run on this Computer, then click **Save & Switch to BYOK**. Confirm `409 AGENT_HAS_ACTIVE_RUNS` opens **End running tasks?** listing the busy Agent. Click **Cancel** (no switch); retry and confirm **Terminate tasks & Switch** (`force_terminate: true`).
8. **Origin-scoped saved-key reuse:** Reload **Settings › Models**. Confirm the API key field is empty with the saved-key hint; change only the model ID on the same origin and save without re-entering the key (`reuse_saved_key: true`). Change the Base URL to a different origin and verify the saved key is not reused across origins.
9. **Execution and secrecy audit:** Open a Room with an Agent on this Computer, confirm its Runtime catalog lists only the BYOK model, send a prompt, and verify the delivered reply (recording both requested and returned model IDs). Audit TeamHub DB, Agent Service logs, installer logs, and Desktop diagnostics zip to confirm the API key is absent everywhere except the owner-only file on the Computer (`0600` POSIX / user+SYSTEM ACL Windows).
10. **Managed Pi on BYOK:** On a Computer where Runtime discovery finds no Pi, switch to BYOK on Pi. Confirm the Daemon provisions Pi under `runtime/harness` (`pi_provisioner.ready` in `computer-daemon.log`) and Pi reaches `ready` in Settings → Computers without restarting the Daemon. A failed install shows Pi as failed and retries on its own.
11. **Retired local source:** `POST .../model-source` with `mode: "local"` returns `400`; a Computer whose kit still records `local` reports `mode: "local"` in `GET .../model-source` until switched.

**Pass:** Exact concatenated URL and declared wire format used; Computer's upstream error text preserved; zero API key leakage; all Agents on the Computer move atomically; fresh Room turn succeeds.

**Evidence:** Screenshots (form, custom path preview, 401/404 failure toast, success toast, busy-Agent dialog), redacted `GET .../model-source` JSON (`key_saved: true`, no `api_key`), Computer credential file permission listing without contents, and persisted Room message ID + Run ID + model identity.

## Quit, reopen and resume with BYOK

**Setup:** Installed Desktop app on macOS, Linux, or Windows configured in BYOK mode.

**Journey:**

1. **BYOK Quit → Reopen (reachable & unreachable upstream):** Switch to BYOK, Quit Desktop (Bifrost exits), then reopen with upstream reachable → confirm `restoreByokSource` remounts Bifrost without re-entering the key and a Room prompt succeeds. Repeat with upstream intentionally blocked/down → confirm Desktop still opens (`local_server.byok_gateway_unavailable` logged) and **Settings › Models** remains reachable to reconfigure.

The release-to-release upgrade of a running gateway is verified in [Upgrade from the previous release](desktop-and-installer.md#upgrade-from-the-previous-release).

## Sleep, wake and quit

**What the code does** (check these against the revision under test):

- `PowerGuard` (`apps/desktop/src/main/power-guard.ts`) holds Electron's `prevent-app-suspension` blocker while Runs, background model calls (and 3 minutes after the last) or an installation run, or while Keep Awake is on. That only stops idle sleep: closing a Mac's lid, the Sleep menu item, Windows' power button and Modern Standby still sleep. `powerMonitor` `suspend`/`resume` are only logged (`power.event`); nothing re-checks the stack on resume.
- After wake, recovery is timer driven: the daemon pings the Runner Gateway every 10 s and drops a stream silent for 30 s (`internal/linger/transport/gateway.go`), the Agent Service drops a Computer whose heartbeat is 15 s late, and a Run waits 30 s for its Computer to reconnect. The daemon's Go timers do not count time asleep on Linux and macOS, but on Windows Go reads interrupt time, which does, so a long timeout can expire at once on wake there.

**Automated:**

| Case                                                                                                                                               | Command                                                                                                                 | Runs on                                     |
| -------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- | ------------------------------------------- |
| The app dies: the daemon and its runtime exit. A daemon frozen and thawed stops cleanly. A daemon still frozen at quit is killed with its runtimes | `pnpm --filter @linger/desktop exec vitest run src/main/computer-daemon-lifecycle.test.ts`                              | Linux, macOS (CI with `make check-desktop`) |
| Desktop-mode daemon shuts down on stdin EOF                                                                                                        | `(cd apps/computer/local-daemon && go test ./cmd/linger-computer-daemon -run TestDesktopChannelShutsDownOnStdinEOF)`    | all                                         |
| A silent gateway peer (the other side asleep) ends the stream                                                                                      | `(cd apps/computer/local-daemon && go test ./internal/linger/transport -run 'TestGateway(SilentPeer\|IdleConnection)')` | all                                         |

**Manual, on real machines.** Close the lid (or sleep Windows) for 5 minutes while idle and again while a Run streams. After wake the tray shows connected within about a minute, the Run either finishes or ends as stopped or failed in the Room within 2 minutes (never stays "running"), and the next Room message replies.

## Model scheduling and background Pi Memory/Wiki

Read [Model Scheduling](../../../../docs/model-scheduling.md) and [Model Source](../../../../docs/model-source.md#background-memory-and-wiki).

- **Adaptive scheduling & preemption (`≥ 0.53.0`):** BYOK endpoints start at concurrency `1` and adapt up to `8` (subscriptions run `10..10`), reserving the last slot (`max(1, hard - 1)`) for interactive work. With a background Wiki/Memory `model_invoke` or Task active on a 1-slot BYOK endpoint, send a Direct Room chat request: confirm the Computer stops the background call (or yields a resumable Task Run), completes the chat reply first, and then requeues and finishes the background work without losing the session or duplicating publications.
- **Background Memory/Wiki on Pi (`≥ 0.55.0`):** On a Computer using BYOK on Pi, verify Memory/Wiki background calls run on Pi's default model without tools or saved sessions, and an unavailable Pi model waits or fails with a Runtime error rather than silently switching to Codex or Claude Code.

## Sources

- [Model Source docs](../../../../docs/model-source.md)
- [Model Scheduling docs](../../../../docs/model-scheduling.md)
- [BYOK shared helpers](../../../../packages/service-kit/src/byok-endpoint.ts)
- [Local Installation model & BYOK modules](../../../../packages/local-installation/src/)
- [Go Daemon localmodels package](../../../../apps/computer/local-daemon/internal/localmodels/)
- [Desktop distribution pins](../../../../apps/desktop/distribution/)
- [Standalone stack install scripts](../../../../scripts/installs/)

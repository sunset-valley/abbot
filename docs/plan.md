# Development plan

Milestones build on each other. Each one ends in something the owner can use
or demo, and the product is usable day to day from M2 on. Design details live
in [design.md](design.md).

| Milestone | Result | Depends on |
| --- | --- | --- |
| M0 Skeleton | Repo builds, runs, and tests in one command | — |
| M1 Core loop | Chat with an Antigravity (agy) agent on the Mac mini in a web room | M0 |
| M2 Deploy | M1 running on Dokploy, botd as a Mac mini service | M1 |
| M3 Files and providers | Shared room files; Claude and Codex agents; agents talk to each other | M2 |
| M4 Browser | Agents operate the shared Chrome profile | M3 |
| M5 Slack | Use rooms from Slack | M2 |
| M6 Wiki memory | Conversations become a wiki every agent reads | M3 |
| M7 Polish | Multiple computers, search, mobile, hardening | M4–M6 |

M4, M5 and M6 are independent of each other and can be built in any order.

## M0 Skeleton

- `server/` Go module with `cmd/bot` (server) and `cmd/botd` (daemon), one
  config package per binary, `slog` logging.
- `web/` React + Vite + TypeScript; the server serves the built assets.
- SQLite with versioned migrations.
- `Makefile`: `dev` (server + Vite with live reload), `build`, `test`, `check`
  (format, lint, unit tests for both sides).
- GitHub Actions runs `make check`.

**Done when:** `make dev` opens a page served by the Go server with
`/healthz` green, and `make check` passes locally and in CI.

## M1 Core loop

The smallest end-to-end path: one owner, one computer, agy only, web only.

- Owner login: password from env, session cookie.
- Rooms and messages: create, list, rename, archive; post a message; message
  history API; SSE stream of room events.
- Computers: pairing code in the web app, `botd pair <code>`, computer token,
  WebSocket with heartbeat; online/offline status in the UI.
- Provider detection in `botd`: is `agy` installed, version, logged in,
  models (`agy models`).
- Agents: create and edit under a computer (name, avatar, system prompt,
  provider, model); add to and remove from rooms.
- Turns: `@mention` routing, one turn per agent per room at a time, run
  `agy -p --output-format stream-json`, stream text into the message,
  store and resume the conversation ID (`--conversation`), cancel a running turn, fail fast when the
  computer is offline.
- Web UI: room sidebar, message list with streaming and Markdown, composer
  with `@` autocomplete, settings for computers and agents.

**Done when:** on a laptop running both binaries, the owner creates an agy
agent, `@mentions` it in a room, sees the reply stream in, and a later turn
remembers the earlier conversation.

## M2 Deploy

- Dockerfile (Go binary + web assets), Dokploy app with a persistent volume
  for `data/`, HTTPS on `bot.ihugo.cc`, `wss://` for `botd`.
- `botd install` writes and loads a `launchd` user agent; `botd uninstall`
  removes it; logs go to `~/Library/Logs/botd/`.
- `botd` reconnects with backoff; turns cut off by a disconnect are marked
  failed.
- Backup: a documented copy of the volume (SQLite `.backup` + room files).

**Done when:** the server runs on Dokploy, the Mac mini's `botd` survives a
reboot and a server redeploy, and the owner chats from a phone browser.

## M3 Files and providers

- Room files: storage under `data/rooms/<id>/files`, upload, download,
  preview (Markdown, text, images), file panel in the room.
- Workspace sync in `botd`: pull changed files before a turn, upload changed
  files after; revision kept on conflict; file-changed chips on messages.
- Tool limits per provider: files, web search and fetch; no shell for Claude;
  `--sandbox` for agy.
- Claude provider (`claude -p --output-format stream-json`, `--resume`) and
  Codex provider (`codex exec --json`, resume), each detected by `botd`.
- Agents `@mention` each other, with a per-room hop limit.
- Agents on the same computer run in parallel.

**Done when:** a Claude agent writes a document in the room folder, a Codex
agent revises it when mentioned, an agy agent summarizes it, and the owner
downloads the result.

## M4 Browser

- `botd` launches and supervises one Chrome on a dedicated profile
  (`~/.bot/chrome-profile`), remote debugging on `127.0.0.1` only.
- "Open browser" action in the web app shows that window so the owner can sign
  in to sites once.
- A browser MCP server inside botd over CDP, one window per agent, tabs kept
  between that agent's turns; wired into all three providers.
- Screenshots as message attachments; live screenshot of an agent's window in
  the web app.

**Done when:** two agents on the Mac mini each use a site the owner is signed
in to, in separate windows, at the same time.

## M5 Slack

- Slack app manifest in the repo; Socket Mode connection in the server.
- Owner-only filter, `/bot link <room>`, DM to a default room.
- Two-way messages; agents post with their own name and avatar; streaming by
  throttled `chat.update`.
- Files both ways.

**Done when:** the owner `@mentions` an agent in a linked Slack channel and
gets a streamed reply there that also appears in the web room, and the reverse.

## M6 Wiki memory

- Wiki storage on the server with revisions and source-message links;
  `index.md`.
- Librarian system agent on a chosen computer; ingest jobs on room idle or
  message count; per-room checkpoints; one job at a time; retries.
- Read-only wiki copy synced by `botd`; wiki directory and prompt line added to
  every agent's turn.
- Wiki view in the web app: browse, search, edit, history, revert; exclude a
  message or room from memory.

**Done when:** a fact stated in one room shows up in the wiki within minutes of
the room going quiet, and an agent in a different room answers a question
using it.

## M7 Polish

- Second computer: pair a laptop, a room with agents from both computers.
- Search across messages and files.
- Mobile layout pass, notifications for finished turns.
- Usage per agent (tokens, turns) from provider events.
- Hardening: rate limits on login, token rotation for computers, audit of
  agent turns.

**Done when:** the owner uses the bot daily from desktop, phone and Slack with
agents on two computers, without touching the server.

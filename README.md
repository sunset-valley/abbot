# Bot

One owner works with AI agents in rooms. Agents belong to computers and run
the owner's own agent CLIs (`agy`, `claude`, `codex`, `opencode`) through the `botd`
daemon; the server keeps rooms, messages, files and the wiki memory.

- Design: [docs/design.md](docs/design.md)
- Development plan: [docs/plan.md](docs/plan.md)
- Deploy (Dokploy server, botd on a Mac): [docs/deploy.md](docs/deploy.md)

## Layout

- `server/`: Go module with `cmd/bot` (server) and `cmd/botd` (daemon).
- `web/`: React + Vite + TypeScript web app.

## Develop

Requires Go (version in `server/go.mod`), Node 24+ and pnpm.

- `make dev`: Go server on `:8091` and Vite on `:5173`; open
  <http://localhost:5173> and sign in with the password `dev`. Data goes to
  `data/`.
- Agents need a paired `botd`: in Settings, generate a pairing code, then run
  `make dev-botd-pair CODE=<code>` once and `make dev-botd` to start it.
- `make check`: format, lint and unit tests for both sides (CI runs this).
- `make build`: `bin/bot`, `bin/botd` and `web/dist`.
- `bot backup <dir>`: consistent copy of the data directory while running.

## Server configuration

| Variable | Default | Meaning |
| --- | --- | --- |
| `BOT_ADDR` | `:8091` | HTTP listen address |
| `BOT_DATA_DIR` | `data` | SQLite database and, later, room files and wiki |
| `BOT_WEB_DIR` | empty | Built web app to serve; empty when Vite serves it |
| `BOT_OWNER_PASSWORD` | required | The owner's sign-in password |
| `BOT_WIKI_IDLE` | `10m` | How long a room stays quiet before the librarian reads it |
| `BOT_SLACK_APP_TOKEN` | empty | Slack app-level token (`xapp-`, `connections:write`) |
| `BOT_SLACK_BOT_TOKEN` | empty | Slack bot token (`xoxb-`) |
| `BOT_SLACK_OWNER_ID` | empty | The owner's Slack member ID; the only user the bridge answers |

The three Slack settings go together; with none set, Slack is off. The app
manifest is [slack/manifest.yaml](slack/manifest.yaml).

## botd

`botd` runs on each computer that hosts agents. It keeps its pairing and room
folders in `~/.bot` (override with `BOTD_HOME`).

- `botd pair <server-url> <code> [--name NAME]`: pair with a code from Settings.
- `botd run`: connect and run agent turns; reconnects on its own.
- `botd install` / `botd uninstall`: run botd at login as a launchd user agent
  (macOS). `botd status` shows pairing and launchd state.
- `botd browser`: open a window of the agents' Chrome to sign in to sites
  (the same as "Open browser" in Settings).
- `botd agy-mode [acp|print]`: run agy over the Agent Client Protocol
  (`agy acp`) or in print mode (`agy -p`, the default). Restart botd after
  changing it.
- `botd agy-browser on|off`: in print mode, give agy agents the browser by
  adding botd's MCP server to agy's global config. In acp mode, and for the
  other providers, agents get it per turn.

Providers, each used through its own CLI login on that computer:

| Provider | Runs | Tools |
| --- | --- | --- |
| `agy` | `agy -p --output-format stream-json`, resumed with `--conversation`; or `agy acp` per turn (`botd agy-mode acp`) | its own, edits auto-accepted |
| `claude` | `claude -p --output-format stream-json`, resumed with `--resume` | files, web search and fetch; no shell |
| `codex` | `codex exec --json`, resumed with `codex exec resume` | workspace-write sandbox (Codex cannot turn its shell off) |
| `opencode` | `opencode run --standalone --format json`, resumed with `-s` | files (writes only in the room folder), web; no shell |

Before each turn botd pulls the room's files into `~/.bot/rooms/<room-id>/`;
after it, botd uploads what the agent created, changed or deleted. The server
keeps replaced versions under `data/rooms/<room-id>/revisions/`.

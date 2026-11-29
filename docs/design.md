# Bot: design draft (v1)

## Goal

One owner works with AI agents in **rooms**. Each agent is a named persona
backed by a coding-agent CLI (Claude Code, Codex, Antigravity). Agents chat,
read and write the room's shared files, search the web, and operate a browser
that shares the host computer's cookies. Agents are independent of each
other. The owner uses the
web app or Slack. The server runs on Dokploy at `bot.ihugo.cc`; agents run on
the owner's computers (first the Mac mini) through `botd`.

Out of scope for v1: other human users, invites, permissions, shell or code
execution, local models, voice, desktop app.

## Concepts

| Concept | Meaning |
| --- | --- |
| Room | A conversation with a message history and a file folder. |
| Computer | A machine that runs agents: the Mac mini, a laptop, a VPS. Runs the `botd` daemon, which reports which providers are installed and logged in. |
| Provider | An agent CLI on a computer: `claude`, `codex`, `agy`. Detected by the daemon (installed, version, logged in, models). |
| Agent | Belongs to one computer and always runs there. Name, avatar, system prompt, one provider of that computer, model. Can join any room. Independent: own CLI sessions, own browser window, own process. |
| Message | Author (owner or agent), text, attachments, timestamp, source (web/slack). |
| Turn | One agent run triggered by a message; streams output into one message. |
| Wiki | The bot's long-term memory: Markdown pages the server keeps up to date from conversations, readable by every agent. |

Relationship: a Computer owns many Providers and many Agents; an Agent uses
one Provider of its own Computer; a Room has many Agents, which may come from
different Computers. The owner can chat in one room with agents running on
several computers at once; each turn runs on the agent's own computer, and
the room's messages and files are what connects them.

## Architecture

```
 Web (React + Vite) ──HTTP/SSE──┐
                                ▼
 Slack ◄──Socket Mode───►  Go server (Dokploy) ──► SQLite (rooms, agents, computers, messages)
                                │          data/rooms/<id>/files (source of truth)
                                │
                     WebSocket (daemon dials out, token auth)
                       ┌────────┴────────┐
                   botd (Mac mini)    botd (laptop) ...
                       │                  │
                 spawn claude/codex/agy in a local room workspace
```

The Go server serves the API, the built web assets, and the Slack bridge,
and dispatches turns. `botd` is a small Go daemon on each computer; it dials
out to the server, so computers behind NAT need no open ports. The server
never runs agents itself; every computer, the Mac mini included, runs `botd`.
SQLite is enough for one user.

## Deployment

- **Server on Dokploy**: one Docker image (Go binary plus built web assets),
  deployed from this repository. A persistent volume holds `data/` (SQLite
  database and room files). Dokploy's Traefik terminates HTTPS for
  `bot.ihugo.cc`; the `botd` WebSocket uses the same domain (`wss://`).
  Secrets (owner password, Slack tokens) are Dokploy environment variables.
- **`botd` on the Mac mini**: a single binary installed as a `launchd` user
  agent so it starts at login and restarts on crash. It runs as the owner's
  macOS user, so it sees the owner's `claude` / `codex` / `agy` logins and can
  show the Chrome window. More computers install the same binary.
- If the server restarts, `botd` reconnects with backoff; a turn that was
  running when the connection dropped is reported as failed in the room.

Pairing a computer: the web app shows a one-time code; `botd pair <code>`
exchanges it for a long-lived computer token.

## Providers

Go interface, implemented inside `botd`:

```go
type Provider interface {
    Detect(ctx context.Context) (ProviderStatus, error) // installed, version, logged in, models
    Run(ctx context.Context, req TurnRequest) (<-chan Event, error)
}
```

`TurnRequest` holds the agent's system prompt, model, the local room workspace
as the working directory, the CLI session ID to resume (stored per agent per
room), and the prompt: the room messages since that agent's last turn.

Workspace sync: before a turn, `botd` pulls changed room files from the server
into `~/.bot/rooms/<room-id>/`; after the turn it uploads files the agent
created or changed. The server copy is the source of truth; when two agents on
different computers write the same file, the later upload wins and the earlier
version is kept as a revision.

If the agent's computer is offline, the turn fails fast with a message in the
room instead of queueing.

Events: `text_delta`, `tool_use` (name + short summary), `file_changed`,
`screenshot`, `done` (with new session ID, usage), `error`.

| Provider | Invocation (to verify while building) | Tool limits |
| --- | --- | --- |
| Claude | `claude -p --output-format stream-json --resume <id> --mcp-config <browser> --strict-mcp-config` | `--allowedTools Read,Write,Edit,MultiEdit,Glob,Grep,WebSearch,WebFetch,mcp__bot-browser`; no Bash |
| Codex | `codex exec --json`, `codex exec resume <id>`, browser MCP via `-c mcp_servers.bot-browser.command=… -c mcp_servers.bot-browser.args=[…]` | sandbox `workspace-write` on the room folder; Codex cannot fully disable its shell |
| Antigravity | `agy -p --output-format stream-json --conversation <id> --model <m> --add-dir <wiki>` (checked with agy 1.5.19/1.5.20) | no per-tool allowlist; browser MCP only through agy's global `~/.gemini/config/mcp_config.json` (see Browser) |

Each CLI uses the owner's own login on that computer; the server stores no API
keys.

## Agent independence

Agents share nothing at runtime except the room's messages and files and the
computer's browser cookie jar:

- Each agent keeps its own CLI session per room; one agent never sees another
  agent's tool calls or reasoning, only the messages it posted.
- Each turn is its own OS process; agents on the same computer run in
  parallel, and one crashing or timing out does not affect the others.
- Each agent gets its own browser window, so agents never drive each other's
  pages.

## Browser

Each computer has one agent Chrome, separate from the owner's own Chrome:

- **Shared cookies.** All agents on a computer use the same persistent Chrome
  profile (`~/.bot/chrome-profile`), so they share its cookies, logins and
  local storage. The owner signs in to sites once in that profile through
  "Open browser" on the computer card in Settings (or `botd browser` on the
  computer), which shows a window of it there.
- **Why a dedicated profile, not the owner's everyday Chrome profile.** Chrome
  refuses remote debugging on its default profile, and its cookie store is
  encrypted with the macOS Keychain, so copying it is fragile. A dedicated
  profile the owner logs into is the reliable way to give agents a logged-in
  host browser.
- **Launch.** Chrome starts on first use with `--remote-debugging-port=0`
  (loopback only; the chosen port is read from `DevToolsActivePort` in the
  profile) and in its own process session, so stopping a turn never takes
  Chrome or the other agents' windows down with it.
- **Control.** `botd browser-mcp` is a small stdio MCP server inside botd that
  speaks the DevTools Protocol directly. Each provider CLI starts it for a turn
  with the agent ID and room folder. Tools: `browser_navigate`,
  `browser_snapshot` (numbered interactive elements plus visible text; password
  values are never read), `browser_click`, `browser_type`,
  `browser_press_key`, `browser_scroll`, `browser_back` and
  `browser_screenshot`. Only http and https URLs open.
- **Isolation.** Each agent gets its own window, created on its first browser
  call and remembered in `~/.bot/browser/windows.json`, so its tabs stay where
  they were between turns. A per-agent lock serializes actions when one agent
  runs in two rooms at once. A link that opens a new tab moves the agent to it.
- **agy.** agy only reads MCP servers from its global config, so the owner
  opts in once with `botd agy-browser on` (`agy mcp add bot-browser <botd>
  browser-mcp`). botd passes the agent and room in the environment, which the
  server inherits; outside a bot turn it offers no tools. Settings shows
  whether each provider has the browser.
- **Visibility.** `browser_screenshot` saves a PNG under `screenshots/` in the
  room files, so it syncs and shows as a file chip. The room's agent list has
  a live view of each agent's window (a JPEG every 2 seconds, fetched from
  botd over the daemon connection).

Because agents share logins, any agent can act as the owner on every site the
profile is signed in to. v1 accepts this (single owner); per-agent profiles
are a later option if needed.

## Message flow

1. The owner posts a message (web or Slack). It is saved and broadcast.
2. The router picks the agents `@mentioned` in the message. A message with
   no mention is saved and shown but wakes no agent.
3. Each selected agent gets one turn. At most one turn per agent per room runs
   at a time; new messages queue behind it.
4. Agent output streams into a new message over SSE (web) and is edited in
   place on Slack.
5. Agents can `@mention` each other; a per-room hop limit stops loops.

## Shared files

Each room owns `data/rooms/<room-id>/files/`, which is the agent's working
directory. The web app lists, previews (Markdown, images, text), uploads, and
downloads these files. File changes made by an agent show as a chip on its
message.

## Wiki memory

The server turns conversations into a wiki that serves as the bot's
long-term memory, shared by all agents in all rooms.

**Storage.** One global wiki in SQLite: every revision of every page
(`wiki_revisions`: path, body, author, note, source messages, job), the
current page being a path's newest revision. `index.md` lists every page with
a one-line summary. Pages are about durable things: people, projects,
decisions, preferences, facts, how-to notes. Each claim cites the room and
message numbers it came from.

**Ingest.** Every 30 seconds the server checks rooms with memory on for
complete messages after the room's checkpoint. A room is due when it has been
quiet for 10 minutes (`BOT_WIKI_IDLE`) or has 50 new messages, and no reply is
streaming. The job hands the librarian up to 200 of those messages (minus
ones the owner excluded), the rule set, and the list of pages the owner last
edited. The librarian creates or updates pages, merges duplicates, and
records contradictions instead of silently overwriting. On success the
room's checkpoint moves forward; on failure it stays, and the room is retried
after 5 minutes. One job runs at a time; one that runs over 30 minutes is
failed. "Remember now" in Settings starts jobs at once, room after room,
until nothing is left.

**Who writes it (the librarian).** An ordinary agent the owner picks in
Settings, run through `botd` like any other turn but with a fresh session per
job. The server never calls an LLM itself: all model use goes through the
owner's subscription CLIs on their own computers, because those subscriptions
may not be re-exposed as an API from a server. botd syncs the wiki into
`~/.bot/wiki-work/`, runs the librarian there, and uploads what changed
through `/api/daemon/wiki/jobs/<job>/files`, which only accepts writes from
the computer running that job while it runs. If the librarian's computer is
offline, jobs wait and catch up later; memory is not on the critical path of
a reply.

**Recall.** Before every room turn `botd` refreshes a read-only copy of the
wiki at `~/.bot/wiki/`. Claude and agy get it with `--add-dir`; Codex already
reads anywhere in its sandbox, so it is not added as a writable root. botd
adds one line to the prompt naming the folder and saying to start at
`index.md`. Agents read pages on demand with their file tools, so nothing is
stuffed into every prompt. Only the librarian writes; an agent that learns
something says it in the room, and the next ingest picks it up.

**Owner control.** The Wiki view in the web app browses, searches, edits and
deletes pages, shows a page's history with each revision's author and source
messages, shows an old revision and restores it. Owner edits are marked as
such and listed to the librarian as text to keep. A room's "Memory on/off"
switch and a message's "Forget" action keep them out of the wiki.

## Slack

- One Slack app in the owner's workspace ([slack/manifest.yaml](../slack/manifest.yaml)),
  connected with **Socket Mode**: the server dials out to Slack over
  WebSocket, so no public webhook URL is needed. Tokens: app-level token
  (`xapp-`) and bot token (`xoxb-`), plus the owner's member ID.
- Only the owner's Slack user ID is accepted; messages and commands from
  anyone else are ignored or refused.
- `/bot link <room>` links a channel or a DM with the app to a room (a room
  can have several channels); `/bot unlink` and `/bot rooms` manage links.
  A DM that is not linked goes to the default room "Slack" (created when
  first needed) and says so once. Settings lists links.
- Each agent posts as itself: the bot uses `chat:write.customize` to set the
  agent's name (with its emoji avatar) on every message. Owner messages
  written in the web app are mirrored as "owner (web)"; messages that came
  from Slack carry `source = slack` and are not echoed back.
- Streaming: an agent's reply is posted once and then updated in place with
  `chat.update`, at most every 1.5 seconds per message, and once more with
  the final text. Markdown is converted to Slack mrkdwn; links to room files
  show as paths.
- `@agent` in the message text works the same as on the web (plain-text agent
  names, since agents are not Slack users).
- Files shared in a linked channel are saved under `slack/` in the room files
  and listed in the message; files an agent's turn produced are uploaded to
  the channel after its reply (the `files.uploadV2` flow).

## Web app

- Sidebar: rooms, a search box (messages by text, room files by path), Wiki,
  Settings. On a phone the sidebar is a drawer behind a menu button and a
  room's agents and files open over the chat.
- Main: message list with streaming, composer with `@` autocomplete; each
  message can be kept out of memory ("Forget"), and owner messages from Slack
  are marked.
- Right panel: room files and room agents, with a live view of each agent's
  browser window.
- Wiki view: browse, search, edit, page history with source messages,
  restore a revision.
- Settings: computers (pair, online status, detected providers and whether
  they get the browser, open the browser, new token) and under each computer
  its agents (create, edit, pick provider + model); usage per agent (turns,
  input and output tokens) and recent activity (each turn's room, status and
  tools); reply notifications for this device; memory (librarian, "Remember
  now", recent jobs); Slack connection status and linked channels.
- Login: one owner password, session cookie. Wrong passwords are limited to
  10 per address and 50 overall per 10 minutes.

## Known limitations

- Agents of one computer in the same room share the room folder. When two
  of them run at once, files one writes can be uploaded at the end of the
  other's turn and show as chips (and Slack uploads) on that other reply.

## Security notes

- Computer tokens are stored hashed. "New token" stages a new token, sends
  it to botd over its connection, and retires the old one once botd confirms
  it saved the new one; a botd that saved it but could not confirm still
  connects, which promotes the new token.
- Every agent turn is recorded with its status, usage and the tools it used.

## Repository layout

```
server/            Go module: cmd/bot (server), cmd/botd (daemon), internal/{api,store,room,computer,provider,browser,slack,wiki,config}
web/               React + Vite + TypeScript
docs/design.md     this file
Makefile           dev, build, test, check
```

## Decisions

- A message with no `@mention` wakes no agent.
- Start with an empty database; nothing is migrated from the old system.
- Browser control is botd's own MCP server over CDP rather than Playwright
  MCP: Playwright attached over CDP cannot keep each agent to its own window,
  and a Go server needs no Node runtime on the computer.
- `agy` has a print mode with `stream-json` output like `claude -p`.
- The server never calls an LLM; see Wiki memory.

## Open questions

1. `agy`: whether its tools can be limited to files, web and browser, and
   whether a future version takes MCP servers per run. Its own built-in
   browser tools are still offered; the prompt steers agents to bot-browser.

# Deploy

The server runs as one container on Dokploy; each computer that hosts agents
runs `botd`, which dials out to the server. Nothing on the computers needs an
open port.

## Server on Dokploy

1. Create a **Docker Compose** app from this repository (branch `main`,
   compose path `docker-compose.yml`). Dokploy builds the root `Dockerfile`.
2. Environment: set `BOT_OWNER_PASSWORD` to a long random password. Optionally
   set `VERSION` to label builds.
3. Domain: `bot.ihugo.cc`, service `bot`, container port `8091`, HTTPS on.
   Traefik forwards WebSocket upgrades, so `botd` connects to
   `wss://bot.ihugo.cc/api/daemon/connect` with no extra settings.
4. Deploy. `https://bot.ihugo.cc/healthz` answers
   `{"status":"ok","version":"..."}`.

The named volume `bot-data` holds `/data`: the SQLite database and, from M3 on,
room files and the wiki. Redeploys keep it.

The server marks replies that were running during a restart as failed;
`botd` reconnects by itself within 30 seconds.

## Slack (optional)

1. At <https://api.slack.com/apps>, create an app "From a manifest" with
   [slack/manifest.yaml](../slack/manifest.yaml) and install it to the
   workspace.
2. Under Basic Information, create an app-level token with
   `connections:write`.
3. Set on the server: `BOT_SLACK_APP_TOKEN` (that `xapp-` token),
   `BOT_SLACK_BOT_TOKEN` (the `xoxb-` OAuth token) and `BOT_SLACK_OWNER_ID`
   (your member ID, from your Slack profile's "Copy member ID"). Redeploy.
4. Settings in the web app shows "Connected". Invite the app to a channel
   (`/invite @Bot`) and run `/bot link <room>` there, or in a DM with the app.

## botd on the Mac mini

1. Build it: `make build` (or copy `bin/botd` from another Mac with the same
   CPU type). Put it somewhere stable, for example `~/.local/bin/botd`.
2. Sign in to the provider CLIs you want agents to use (`agy` first) as the
   same macOS user.
3. In the web app, Settings → Generate pairing code, then run the command it
   shows: `botd pair https://bot.ihugo.cc <code>`.
4. `botd install` registers a launchd user agent: it starts at login, restarts
   if it exits, and logs to `~/Library/Logs/botd/botd.log`. The PATH of the
   shell you install from is recorded so the job finds the same CLIs; run
   `botd install` again after installing a new CLI elsewhere. Only PATH is
   recorded: an OpenCode provider whose key is `{env:NAME}` in its config
   gets no key under launchd, so store such keys with `opencode auth login`
   (or put them in the provider's config) instead.
5. `botd status` shows the pairing and whether the job is loaded;
   `botd uninstall` removes the job.
6. In Settings, under Memory, pick the agent that should act as librarian.
7. Install Google Chrome, Node 20.19+ (for example `brew install node`) and
   Chrome DevTools MCP, which agents drive the browser through:
   `npm install -g chrome-devtools-mcp@1.14.0`. botd looks for it on PATH and
   in `/opt/homebrew/bin`, `/usr/local/bin` and `~/.npm-global/bin`, or at
   `BOT_CHROME_DEVTOOLS_MCP`. Restart botd (`botd install`) so Settings picks
   it up; each provider then shows "browser", or what is missing. Click "Open
   browser" on the computer card in Settings and sign in to the sites agents
   should use. For agy agents, run `botd agy-browser on` and `botd agy-mcp on`
   once.

Because launchd agents run inside the user's login session, keep the Mac mini
signed in to that user (automatic login, or never log out) so `botd` and the
browser it controls (M4) are available.

## Backups

`bot backup <dir>` writes a consistent copy of the database plus the data
directories into a new directory while the server keeps running:

```bash
docker exec <container> bot backup /data/backups/$(date +%Y%m%d-%H%M)
```

Copy that directory off the server (for example with `docker cp`). To restore,
stop the app, replace the contents of the `bot-data` volume with the backup,
and start it again.

# Deploy

The server runs as one container on Dokploy; each computer that hosts agents
runs `botd`, which dials out to the server. Nothing on the computers needs an
open port.

## Server on Dokploy

1. Create a **Docker Compose** app from this repository (branch `main`,
   compose path `docker-compose.yml`). Dokploy builds the root `Dockerfile`.
2. Environment: set `BOT_OWNER_PASSWORD` to a long random password. Leave
   `VERSION` unset: the image stamps the commit it was built from. Set it only
   to override that label.
3. Domain: `bot.ihugo.cc`, service `bot`, container port `8091`, HTTPS on.
   Traefik forwards WebSocket upgrades, so `botd` connects to
   `wss://bot.ihugo.cc/api/daemon/connect` with no extra settings.
4. Deploy. `https://bot.ihugo.cc/healthz` answers
   `{"status":"ok","version":"<commit>"}`.
5. Auto-deploy: keep **Autodeploy** on in the app's General tab, copy the
   webhook URL from its Deployments tab
   (`https://dokploy.ihugo.cc/api/deploy/compose/<refresh token>`), and add it
   to the GitHub repository under Settings → Webhooks (content type
   `application/json`, push events only). Every push to `main` then redeploys.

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

A local server must not reuse the production tokens: Socket Mode hands each
event to just one of the open connections, so the local server would take some
of production's messages. For local work, create a second app from
[slack/manifest.dev.yaml](../slack/manifest.dev.yaml) ("Bot (dev)", command
`/bot-dev`) and put its tokens only in `.env.local`.

## Gmail and Google Calendar (optional)

Agents can read and send the owner's Gmail, and read and schedule events in
their Google Calendar, through the server. Both use one OAuth client of
your own in Google Cloud:

1. At <https://console.cloud.google.com>, create a project (or pick one) and
   enable the **Gmail API** and the **Google Calendar API** (APIs &
   Services → Library), whichever you want to use.
2. OAuth consent screen (Google Auth Platform): user type **External**, add
   your Gmail address as a test user, and add the scopes
   `https://www.googleapis.com/auth/gmail.modify` (Gmail),
   `https://www.googleapis.com/auth/calendar.events` and
   `https://www.googleapis.com/auth/calendar.calendarlist.readonly`
   (Calendar).
   - While the app is in **Testing**, Google expires its refresh tokens after
     7 days and the connection then asks to be reconnected. To avoid that,
     **Publish** the app (Audience → Publish app). For your own account you
     do not need Google's verification: the consent screen shows an
     "unverified app" warning you click through (Advanced → Go to …).
3. Clients → Create client → **Web application**. Authorized redirect URI:
   `https://bot.ihugo.cc/api/connections/gmail/callback` (for local
   development, `http://localhost:5173/api/connections/gmail/callback`).
   Calendar comes back to the same URI, so there is only one to register.
4. Set on the server: `BOT_GOOGLE_CLIENT_ID`, `BOT_GOOGLE_CLIENT_SECRET` and
   `BOT_PUBLIC_URL=https://bot.ihugo.cc`. Redeploy.
5. In the web app, Settings → Gmail → Connect Gmail, sign in and allow
   access. Then choose each agent's access: none, Read, or Read & send
   (which also covers labeling and archiving). Routines that should use Gmail need their Connections box
   ticked.
6. For the calendar, Settings → Calendar → Connect Google Calendar, then
   each agent's access: none, Read, or Read & edit. Calendar times
   use the time zone in Settings → Routines (UTC until set), so set yours. A daily recap or
   a preview of tomorrow is a routine with its Connections box ticked, for
   example at 21:00: "Summarize what I did today from my calendar and list
   tomorrow's events."

If Gmail was connected before the Calendar scopes were added to the consent
screen, nothing needs redoing: the Calendar connection asks for its own
consent.

The refresh token is kept in the database, so treat backups as secrets.

## botd on the Mac mini

1. Build it: `make build` (or copy `bin/botd` from another Mac with the same
   CPU type). Put it somewhere stable, for example `~/.local/bin/botd`.
2. Install OpenCode and sign in (`opencode auth login`, OpenCode Go) as the
   same macOS user. For agy agents, also install Antigravity's `agy` and sign in by
   running `agy` once. agy updates itself; run `agy mcp remove bot-browser`
   if an old botd registered that server globally.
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
   it up; the provider then shows "browser", or what is missing. Click "Open
   browser" on the computer card in Settings and sign in to the sites agents
   should use.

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

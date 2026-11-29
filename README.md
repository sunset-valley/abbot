<p align="center"><img src="apps/abbot-web/public/favicon.svg" width="72" alt="Abbot"></p>

<h1 align="center">Abbot</h1>

<p align="center">English · <a href="README.zh-CN.md">Chinese (zh-CN)</a></p>

<p align="center">A self-hosted workspace for working alongside your agents. Built on <a href="https://github.com/simplexai-labs/linger">Linger</a>.</p>

<p align="center">
  <a href="https://github.com/sunset-valley/abbot/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/sunset-valley/abbot/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/sunset-valley/abbot/issues"><img alt="Issues" src="https://img.shields.io/github/issues/sunset-valley/abbot"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Linger%20OSL%20(Apache%202.0%2B)-blue"></a>
</p>

## Why Abbot

Abbot continues development from the source code of
[simplexai-labs/linger](https://github.com/simplexai-labs/linger).

- **Why not just use Linger:** its features were too basic for my needs. Many
  capabilities I rely on were missing, and the interface did not suit me.
- **Why not start from scratch:** I already run a setup on Linger (accounts,
  agents, rooms, documents) and did not want to migrate it. Abbot keeps
  Linger's backend and data formats, so an existing deployment keeps working
  after switching to Abbot's images.

Main differences from Linger:

|                                            | Linger     | Abbot                                                      |
| ------------------------------------------ | ---------- | ---------------------------------------------------------- |
| Web frontend                               | `apps/web` | Rewritten as `apps/abbot-web`, new UI and branding         |
| Backend (TeamHub, node-services, Computer) | Upstream   | Kept, extended where needed                                |
| New features                               | —          | Remembered read position and more, see [Roadmap](#roadmap) |

## Roadmap

Progress is tracked in [GitHub Issues](https://github.com/sunset-valley/abbot/issues)
and [Milestones](https://github.com/sunset-valley/abbot/milestones).

- [x] New frontend scaffold, design system, sign-in
- [x] Rooms and chat v1 (timeline, live updates, agent status, attachments, mentions): [#2](https://github.com/sunset-valley/abbot/issues/2)
- [ ] Remember and show the last read position (chat done, documents next): [#3](https://github.com/sunset-valley/abbot/issues/3)
- [ ] Document library and Wiki (collaborative editing): [#4](https://github.com/sunset-valley/abbot/issues/4)
- [ ] Computer connection, agent and model settings (computers and agents done; skills and connected apps next): [#5](https://github.com/sunset-valley/abbot/issues/5)
- [ ] Not planned for now: voice

## Quick start (Docker Compose)

You need Docker with Compose and at least 5 GiB of memory for its virtual machine.

```bash
git clone https://github.com/sunset-valley/abbot.git
cd abbot
cp .env.example .env
docker compose up --build --detach --wait
```

Create the owner account (use your own email and password):

```bash
printf '%s\n' 'your-password' | docker compose exec -T teamhub \
  teamhub-account create-owner --email you@example.com --password-stdin
```

Then open <http://localhost:3000> and sign in.

### Models on your computer

The Compose containers run only the server; models and agents run on the
computer you connect. Run the guided installer on that computer:

```bash
# macOS (Apple silicon) or Linux
./scripts/install/install.sh
```

```powershell
# Windows (x64, ordinary non-elevated PowerShell)
powershell -ExecutionPolicy Bypass -File .\scripts\install\install.ps1
```

It checks your hardware, installs a local model after your approval, and
connects the Computer to your server. Pass `--help` for day-2 commands, or see
[docs/local-inference.md](docs/local-inference.md) for other model setups.

**Switching from Linger:** keep your database and configuration. On the machine
that runs your deployment (bot.ihugo.cc runs on a Mac mini), point the checkout
at this repository and rebuild; the other services stay compatible with
Linger's data.

## Development

```bash
pnpm install
pnpm dev                          # web, TeamHub, node-services, LiveKit
pnpm --filter @abbot/web check    # web typecheck + lint + tests
```

Repository layout:

- `apps/abbot-web`: the Abbot web client (Vite, React 19, TanStack Query, Tailwind)
- `apps/teamhub`: Go backend for rooms, documents and permissions
- `apps/node-services`: agent service, document collaboration, memory, Wiki
- `apps/computer`: the Computer Daemon that runs on your machine
- `contracts/`: OpenAPI contracts and generated types

See [docs/architecture.md](docs/architecture.md) for the architecture and
[docs/self-hosting.md](docs/self-hosting.md) for self-hosting details.

UI text lives in `apps/abbot-web/src/i18n/locales/` (English and Simplified
Chinese). Code, comments and docs are in English; Chinese translations of docs
use the `*.zh-CN.md` suffix.

### Syncing with upstream Linger

```bash
git remote add upstream https://github.com/simplexai-labs/linger.git
git fetch upstream
git merge upstream/main
```

Check `LICENSE` before merging: upstream reserves the right to change its terms.

## Contributing

- Bugs and ideas: [open an issue](https://github.com/sunset-valley/abbot/issues/new/choose)
- Code: fork, open a pull request, and merge once CI passes

## Acknowledgements

Abbot's backend and most of its infrastructure come from
**[Linger](https://github.com/simplexai-labs/linger)**, developed and open-sourced
by SIMPLEX AI TECHNOLOGIES PTE. LTD. Thank you for your work.

Linger itself builds on these open-source projects, and Abbot benefits from
them too: [PolyStrata](https://github.com/simplexai-labs/PolyStrata),
[BlockNote](https://github.com/TypeCellOS/BlockNote), [Yjs](https://github.com/yjs/yjs),
[Hocuspocus](https://github.com/ueberdosis/hocuspocus),
[Hindsight](https://github.com/vectorize-io/hindsight), [Cua](https://github.com/trycua/cua),
[LiveKit](https://github.com/livekit/livekit) and [River](https://github.com/riverqueue/river).
[NOTICE](NOTICE) lists every third-party component and its license.

## License

This repository keeps the [Linger Open Source License](LICENSE): Apache 2.0 with
additional conditions. The most important one: **without written permission
from Linger's copyright holder, you may not offer it as a hosted service to
people outside your own organization.** See [LICENSE](LICENSE) and [NOTICE](NOTICE).

# Local Computer

The Local Computer is the resident Daemon on a user's machine, its
`linger-computer` control CLI, the outbound Runner Gateway transport, and the
workspace grants. Both programs are Go binaries built from `local-daemon/`; the
release bundle also ships a pinned Node runtime for the `teamhub` CLI and the
managed Computer tools.

## Install

Install from the Computers page of the Linger Web app, or run the installer
the Web origin serves. On macOS or Linux:

```bash
curl -fsSL "http://localhost:3000/install/linger-computer.sh" | bash
linger-computer login
```

`linger-computer login` authorizes the computer in the browser and starts the
Daemon. A server connection token from the Web app works too:
`linger-computer login --token-stdin`. Then use `linger-computer daemon status`,
`linger-computer runtime check <codex|claude|pi|antigravity>`, and `linger-computer doctor`;
`linger-computer --help` lists every command.

## Runtimes

The Daemon and the CLI share one Runtime environment and launcher path, so
`linger-computer runtime check` reports what the Daemon will run.
`AUTH_REQUIRED` means the Runtime runs but has no provider yet.
`linger-computer runtime login <type>` opens the Runtime the way the Daemon
starts it and works on every platform, for example:

```bash
linger-computer runtime login pi
```

In Pi, enter `/login`. The Runtime's own sign-in command (`codex login`,
`claude auth login`, or `pi` then `/login`) works too. Leaving the Runtime prints the check again; a
configured provider reads `READY`, and the Daemon reports the same state on its
next probe.

Conventions and boundaries are in [AGENTS.md](./AGENTS.md).

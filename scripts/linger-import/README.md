# Linger import

Moves agents and routines from the old Linger deployment (TeamHub) into a
Bot server through its HTTP API.

The exported data holds personal details, so it stays out of git, under
`data/migration/linger/` (ignored):

- `linger-export.json`: the raw export (all agents, routines and skill
  bindings, read from the Linger `linger` Postgres database).
- `plan.json`: the import plan. Edit it before importing.
- `playground/room_…/`: the old rooms' files that routines read. Each
  agent's `files` list uploads them into its DM at the same paths, so prompts
  that read `./playground/room_…/` still find them.
- `documents/`: every active Linger document as Markdown (images as PNG),
  with `index.json` for ids, owners and bindings. `rooms/<agent>/` holds the
  documents of an imported agent's room; its `files` entry
  `{"src": "documents/rooms/<agent>", "dest": "linger-docs"}` uploads them to
  `linger-docs/` in the DM. `wiki/` (the personal wiki's pages and sources)
  and `other/` are kept for reference only and are not imported.

## Plan

`plan.json` has one entry per old agent and routine:

- `import`: only `true` entries are created; `skip_reason` / `note` say why
  an entry is off or paused.
- Agents: `name` must be 1 to 32 ASCII letters, digits, spaces, `-` or `_`.
  Chinese names were given English ones. `model` empty means OpenCode's
  default; `provider` must be `opencode`.
- Routines: `cron` (five fields, in `tz`) or `at` (a one-off); `enabled`,
  `browser`, `prompt` (at most 4000 characters). One-offs whose time has
  passed are skipped when you import.

## Import

```bash
BOT_OWNER_PASSWORD=... python3 scripts/linger-import/import.py \
  --plan data/migration/linger/plan.json \
  --server https://bot.ihugo.cc --computer <computer name> --dry-run
```

Run it only once the new server answers at that address: until the switch,
bot.ihugo.cc still serves Linger. While both run, enabled routines fire in
both. Drop `--dry-run` to apply. Agents are matched by name and routines by agent
and name, so a second run creates only what is missing.

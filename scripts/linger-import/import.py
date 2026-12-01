#!/usr/bin/env python3
"""Import agents and routines from a Linger export plan into a Bot server.

The plan (see README.md next to this file) lists agents and routines with
import=true/false. Agents are matched by name and routines by agent + name,
so running the script again creates only what is missing. Each agent's
files are uploaded into its DM at the same relative paths, so prompts that
read ./playground/room_.../ keep working.

    BOT_OWNER_PASSWORD=... python3 scripts/linger-import/import.py \
        --plan data/migration/linger/plan.json --server https://bot.ihugo.cc \
        --computer mac-mini [--dry-run]

Run it only once the new server is live at that address.
Standard library only.
"""

import argparse
import datetime
import http.cookiejar
import json
import os
import pathlib
import sys
import urllib.error
import urllib.parse
import urllib.request

# Folders that are run output, not inputs a routine needs.
SKIP_DIRS = {"outbox"}


class API:
    def __init__(self, base, dry_run):
        self.base = base.rstrip("/")
        self.dry_run = dry_run
        jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))

    def call(self, method, path, body=None, raw=None, write=False):
        if write and self.dry_run:
            return None
        data, headers = None, {}
        if raw is not None:
            data, headers["Content-Type"] = raw, "application/octet-stream"
        elif body is not None:
            data, headers["Content-Type"] = json.dumps(body).encode(), "application/json"
        req = urllib.request.Request(self.base + path, data=data, method=method, headers=headers)
        try:
            with self.opener.open(req) as resp:
                text = resp.read()
        except urllib.error.HTTPError as e:
            detail = e.read().decode(errors="replace")
            raise RuntimeError(f"{method} {path}: HTTP {e.code} {detail}") from None
        return json.loads(text) if text else None


def pick_computer(computers, wanted):
    if wanted:
        for c in computers:
            if wanted in (c["id"], c["name"]):
                return c
        sys.exit(f"no computer named {wanted!r}; have: {', '.join(c['name'] for c in computers)}")
    if len(computers) != 1:
        sys.exit("pass --computer: the server has " + (", ".join(c["name"] for c in computers) or "no computers"))
    return computers[0]


def upload_files(api, room_id, base, entry):
    """Upload a folder into the room: a plain path keeps its place relative
    to the plan; {"src": ..., "dest": ...} puts src's contents under dest."""
    if isinstance(entry, str):
        root, dest = base / entry, pathlib.PurePosixPath(entry)
    else:
        root, dest = base / entry["src"], pathlib.PurePosixPath(entry["dest"])
    if not root.is_dir():
        print(f"    ! missing folder {root}")
        return
    existing = {f["path"] for f in api.call("GET", f"/api/rooms/{room_id}/files") or []} if room_id else set()
    for p in sorted(root.rglob("*")):
        if not p.is_file() or SKIP_DIRS & set(p.relative_to(root).parts):
            continue
        path = (dest / p.relative_to(root).as_posix()).as_posix()
        if path in existing:
            print(f"    = file {path}")
            continue
        q = urllib.parse.urlencode({"path": path})
        api.call("PUT", f"/api/rooms/{room_id}/files/content?{q}", raw=p.read_bytes(), write=True)
        print(f"    + file {path}")


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--plan", required=True, help="plan.json")
    ap.add_argument("--server", default="http://localhost:8091")
    ap.add_argument("--computer", help="computer name or id for new agents (needed when there are several)")
    ap.add_argument("--dry-run", action="store_true", help="show what would change without writing")
    args = ap.parse_args()

    password = os.environ.get("BOT_OWNER_PASSWORD")
    if not password:
        sys.exit("set BOT_OWNER_PASSWORD")
    plan_path = pathlib.Path(args.plan)
    plan = json.loads(plan_path.read_text())
    base = plan_path.parent

    api = API(args.server, args.dry_run)
    api.call("POST", "/api/session", {"password": password})
    computer = pick_computer(api.call("GET", "/api/computers"), args.computer)
    agents = {a["name"]: a for a in api.call("GET", "/api/agents")}
    print(f"computer {computer['name']} ({computer['id']}){'  [dry run]' if args.dry_run else ''}")

    rooms = {}  # agent name -> DM room id
    for a in plan["agents"]:
        if not a.get("import"):
            continue
        name = a["name"]
        if name in agents:
            print(f"= agent {name}")
        else:
            body = {k: a[k] for k in ("name", "avatar", "color", "system_prompt", "provider", "model")}
            body["computer_id"] = computer["id"]
            agents[name] = api.call("POST", "/api/agents", body, write=True) or {"id": None, "name": name}
            print(f"+ agent {name}")
        agent_id = agents[name]["id"]
        rooms[name] = api.call("GET", f"/api/agents/{agent_id}/dm")["id"] if agent_id else None
        for entry in a.get("files", []):
            upload_files(api, rooms[name], base, entry)

    now = datetime.datetime.now(datetime.timezone.utc)
    failed = 0
    for r in plan["routines"]:
        if not r.get("import"):
            continue
        name, agent = r["name"], r["agent"]
        if agent not in rooms:
            print(f"! routine {name}: agent {agent!r} is not imported")
            failed += 1
            continue
        room_id, agent_id = rooms[agent], agents[agent]["id"]
        existing = api.call("GET", f"/api/routines?room_id={room_id}")["routines"] if room_id else []
        if any(x["name"] == name and x["agent_id"] == agent_id for x in existing):
            print(f"= routine {agent} / {name}")
            continue
        at = None
        if r["at"]:
            try:
                at = datetime.datetime.fromisoformat(r["at"])
            except ValueError:
                pass  # "in 5m" and the like: the server checks it
        if at and at.tzinfo and at <= now:
            print(f"- routine {agent} / {name}: its time {r['at']} has passed, skipped")
            continue
        body = {k: r[k] for k in ("name", "prompt", "tz", "browser", "remember", "missed", "enabled")}
        body["cron" if r["cron"] else "at"] = r["cron"] or r["at"]
        try:
            api.call("POST", "/api/routines", {**body, "room_id": room_id, "agent_id": agent_id}, write=True)
        except RuntimeError as e:
            print(f"! routine {agent} / {name}: {e}")
            failed += 1
            continue
        state = "on" if r["enabled"] else "paused"
        print(f"+ routine {agent} / {name} ({r['cron'] or r['at']} {r['tz']}, {state})")
    if failed:
        sys.exit(f"{failed} routine(s) failed")


if __name__ == "__main__":
    main()

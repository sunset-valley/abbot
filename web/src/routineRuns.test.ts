import { describe, expect, it } from "vitest";
import type { Message, Routine } from "./api";
import {
  foldRuns,
  reminderOf,
  visibleDivider,
  visibleMessages,
  withReminders,
} from "./routineRuns";
import { unreadAfter } from "./roomView";

let seq = 0;
function msg(p: Partial<Message>): Message {
  seq++;
  return {
    seq,
    id: `m${seq}`,
    room_id: "r",
    author_kind: "agent",
    author_name: "Secretary",
    body: "",
    status: "complete",
    files: [],
    memory: true,
    created_at: "2026-12-01T12:00:00Z",
    updated_at: "2026-12-01T12:00:00Z",
    ...p,
  };
}

const trigger = (routine: string, quiet = true, at = "2026-12-01T12:00:00Z") =>
  msg({ author_kind: "system", routine_id: routine, quiet, created_at: at });
const reply = (routine: string, quiet = true) =>
  msg({ routine_id: routine, quiet, body: "x" });

const ids = (ms: Message[]) => ms.map((m) => m.id);

describe("visibleMessages", () => {
  it("drops quiet runs, trigger and reply, and keeps runs with output", () => {
    const a = trigger("r1");
    const ar = reply("r1");
    const loud = trigger("r1", false);
    const loudReply = reply("r1", false);
    const owner = msg({ author_kind: "owner" });
    expect(ids(visibleMessages([a, ar, loud, loudReply, owner]))).toEqual(
      ids([loud, loudReply, owner]),
    );
  });

  it("drops a reply an agent passed on", () => {
    const owner = msg({ author_kind: "owner", body: "anyone?" });
    const passed = msg({ body: "NO_REPLY", quiet: true });
    const answer = msg({ body: "me" });
    expect(ids(visibleMessages([owner, passed, answer]))).toEqual(
      ids([owner, answer]),
    );
  });

  it("keeps a run that is still going", () => {
    const t = trigger("r1", false);
    expect(ids(visibleMessages([t]))).toEqual([t.id]);
  });
});

describe("visibleDivider", () => {
  it("moves the divider off a hidden quiet run", () => {
    const owner = msg({ author_kind: "owner" });
    const q = trigger("r1");
    const qr = reply("r1");
    const answer = msg({ body: "hi" });
    const shown = visibleMessages([owner, q, qr, answer]);
    expect(visibleDivider(shown, qr.seq)).toBe(owner.seq);
  });

  it("drops the divider when only quiet runs follow it", () => {
    const owner = msg({ author_kind: "owner" });
    const q = trigger("r1");
    const shown = visibleMessages([owner, q, reply("r1")]);
    expect(visibleDivider(shown, owner.seq)).toBeNull();
    expect(visibleDivider(shown, null)).toBeNull();
  });

  it("does not count quiet runs as unread", () => {
    const owner = msg({ author_kind: "owner" });
    const shown = visibleMessages([owner, trigger("r1"), reply("r1")]);
    expect(unreadAfter(shown, owner.seq)).toBeNull();
  });
});

describe("reminders", () => {
  const routine = (p: Partial<Routine>): Routine =>
    ({
      id: "rtn",
      name: "Call the clinic",
      cron: "",
      at: null,
      ...p,
    }) as Routine;
  const oneOff = routine({ id: "once", at: "2026-12-04T15:00:00Z" });
  const daily = routine({ id: "daily", cron: "0 7 * * *" });

  it("a reply to a one-off routine is a reminder and hides its trigger", () => {
    const t = msg({ author_kind: "system", routine_id: "once", turn_id: "t1" });
    const r = msg({ routine_id: "once", turn_id: "t1", body: "Call now" });
    const after = msg({ author_kind: "system", body: "@Secretary changed…" });
    const { shown, reminders } = withReminders([t, r, after], [oneOff]);
    expect(ids(shown)).toEqual([r.id, after.id]);
    expect(reminders.get(r.id)).toBe(oneOff);
  });

  it("recurring runs and deleted routines stay plain", () => {
    const t = msg({
      author_kind: "system",
      routine_id: "daily",
      turn_id: "t2",
    });
    const r = msg({ routine_id: "daily", turn_id: "t2", body: "digest" });
    const gone = msg({ routine_id: "deleted", turn_id: "t3", body: "x" });
    const { shown, reminders } = withReminders([t, r, gone], [daily, oneOff]);
    expect(ids(shown)).toEqual([t.id, r.id, gone.id]);
    expect(reminders.size).toBe(0);
    expect(reminderOf(msg({ body: "plain" }), [oneOff])).toBeUndefined();
  });
});

describe("foldRuns", () => {
  // A run that showed output: its trigger line and the agent's reply.
  const run = (routine: string, at = "2026-12-01T12:00:00Z") => [
    trigger(routine, false, at),
    msg({ routine_id: routine, body: "report", created_at: at }),
  ];
  const shape = (items: ReturnType<typeof foldRuns>) =>
    items.map((it) =>
      it.kind === "fold" ? `fold:${it.runs}:${it.key}` : it.m.id,
    );

  it("folds all but the newest of back-to-back runs of one routine", () => {
    const [a, b, c] = [run("p"), run("p"), run("p")];
    const ms = [...a, ...b, ...c];
    const items = foldRuns(ms, ms[ms.length - 1].seq);
    expect(shape(items)).toEqual([`fold:2:${b[1].id}`, ...ids(c)]);
    const fold = items[0];
    expect(fold.kind === "fold" && ids(fold.messages)).toEqual(
      ids([...a, ...b]),
    );
  });

  it("names the fold after the routine's trigger line", () => {
    const ms = [...run("p"), ...run("p")];
    ms[0].author_name = "Gmail patrol";
    const [fold] = foldRuns(ms, ms[ms.length - 1].seq);
    expect(fold.kind === "fold" && fold.name).toBe("Gmail patrol");
  });

  it("folds nothing without a read position", () => {
    const ms = [...run("p"), ...run("p")];
    expect(shape(foldRuns(ms, null))).toEqual(ids(ms));
  });

  it("never folds a run past the read position, and keeps the last read run", () => {
    const [a, b, c, d] = [run("p"), run("p"), run("p"), run("p")];
    const ms = [...a, ...b, ...c, ...d];
    // Read up to b: a folds, b (where the divider goes) and the unread
    // runs after it all show.
    const items = foldRuns(ms, b[1].seq);
    expect(shape(items)).toEqual([
      `fold:1:${a[1].id}`,
      ...ids([...b, ...c, ...d]),
    ]);
  });

  it("keeps the fold the same when a new run arrives", () => {
    const ms = [...run("p"), ...run("p"), ...run("p")];
    const upTo = ms[ms.length - 1].seq;
    const before = shape(foldRuns(ms, upTo));
    const after = shape(foldRuns([...ms, ...run("p")], upTo));
    expect(after.slice(0, before.length)).toEqual(before);
  });

  it("keeps the fold's key when older messages are loaded above", () => {
    const later = [...run("p"), ...run("p"), ...run("p")];
    const upTo = later[later.length - 1].seq;
    const [fold] = foldRuns(later, upTo);
    // Older runs arrive first in the list, as loadEarlier prepends them.
    const older = run("p").map((m) => ({ ...m, seq: m.seq - 1000 }));
    const [grown] = foldRuns([...older, ...later], upTo);
    expect(grown.kind === "fold" && grown.key).toBe(
      fold.kind === "fold" && fold.key,
    );
    expect(grown.kind === "fold" && grown.runs).toBe(3);
  });

  it("breaks the stretch at an owner message, another routine or a new day", () => {
    const a = run("p");
    const owner = msg({ author_kind: "owner", author_name: "You" });
    const b = run("p");
    const other = run("q");
    const c = run("p");
    const d = run("p", "2026-12-02T12:00:00Z");
    const ms = [...a, owner, ...b, ...other, ...c, ...d];
    expect(shape(foldRuns(ms, ms[ms.length - 1].seq))).toEqual(ids(ms));
  });

  it("keeps a run that asks for a choice or an approval in view", () => {
    const a = run("p");
    a[1].cards = [{ id: "c", kind: "approval" } as never];
    const b = run("p");
    const c = run("p");
    const ms = [...a, ...b, ...c];
    expect(shape(foldRuns(ms, ms[ms.length - 1].seq))).toEqual([
      ...ids(a),
      `fold:1:${b[1].id}`,
      ...ids(c),
    ]);
  });

  it("treats a reply whose trigger is on an older page as a run", () => {
    const orphan = msg({ routine_id: "p", body: "report" });
    const b = run("p");
    const ms = [orphan, ...b];
    expect(shape(foldRuns(ms, ms[ms.length - 1].seq))).toEqual([
      `fold:1:${orphan.id}`,
      ...ids(b),
    ]);
  });
});

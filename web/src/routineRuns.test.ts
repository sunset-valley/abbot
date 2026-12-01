import { describe, expect, it } from "vitest";
import type { Message } from "./api";
import { foldQuietRuns } from "./routineRuns";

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

const ids = (ms: Message[] | undefined) => ms?.map((m) => m.id);

describe("foldQuietRuns", () => {
  it("folds consecutive quiet runs of one routine, skipping their replies", () => {
    const a = trigger("gmail");
    const ar = reply("gmail");
    const b = trigger("gmail");
    const br = reply("gmail");
    const c = trigger("gmail");
    const { runs, hidden } = foldQuietRuns([a, ar, b, br, c]);
    expect(ids(runs.get(a.id))).toEqual([a.id, b.id, c.id]);
    expect([...hidden]).toEqual([b.id, c.id]);
  });

  it("breaks on a run with news, another message, another routine or a new day", () => {
    const a = trigger("gmail");
    const loud = trigger("gmail", false);
    const b = trigger("gmail");
    const owner = msg({ author_kind: "owner", author_name: "me" });
    const c = trigger("gmail");
    const other = trigger("news");
    const d = trigger("gmail", true, "2026-12-01T12:00:00Z");
    const e = trigger("gmail", true, "2026-12-03T12:00:00Z");
    const { runs, hidden } = foldQuietRuns([a, loud, b, owner, c, other, d, e]);
    expect(hidden.size).toBe(0);
    expect(runs.size).toBe(6);
  });

  it("ends a fold at the unread divider", () => {
    const a = trigger("gmail");
    const ar = reply("gmail");
    const b = trigger("gmail");
    const { runs } = foldQuietRuns([a, ar, b], ar.seq);
    expect(ids(runs.get(a.id))).toEqual([a.id]);
    expect(ids(runs.get(b.id))).toEqual([b.id]);
  });
});

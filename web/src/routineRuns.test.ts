import { describe, expect, it } from "vitest";
import type { Message } from "./api";
import { visibleDivider, visibleMessages } from "./routineRuns";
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

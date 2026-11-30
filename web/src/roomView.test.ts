import { beforeEach, describe, expect, it } from "vitest";
import {
  lastRoomId,
  mergeView,
  prune,
  readRoomView,
  saveRoomView,
  setLastRoomId,
  unreadAfter,
} from "./roomView";

beforeEach(() => localStorage.clear());

describe("room views", () => {
  it("remembers each room's panel and position separately", () => {
    saveRoomView("a", { panel: true, tab: "files" });
    saveRoomView("b", { panel: false });
    saveRoomView("a", { anchor: 5, offset: 12, atBottom: false, read: 9 });
    expect(readRoomView("a")).toMatchObject({
      panel: true,
      tab: "files",
      anchor: 5,
      read: 9,
    });
    expect(readRoomView("b")).toMatchObject({ panel: false });
    expect(readRoomView("c")).toEqual({});
  });

  it("never moves read backwards", () => {
    const v = mergeView({ read: 10 }, { read: 4, anchor: 2 }, 1);
    expect(v.read).toBe(10);
    expect(mergeView({ read: 10 }, { read: undefined }, 1).read).toBe(10);
    expect(mergeView({ read: 10 }, { read: 12 }, 1).read).toBe(12);
  });

  it("keeps the most recently used rooms", () => {
    const kept = prune({ a: { at: 1 }, b: { at: 3 }, c: { at: 2 } }, 2);
    expect(Object.keys(kept).sort()).toEqual(["b", "c"]);
  });

  it("remembers the last room", () => {
    expect(lastRoomId()).toBeNull();
    setLastRoomId("room_1");
    expect(lastRoomId()).toBe("room_1");
  });
});

describe("unreadAfter", () => {
  const msgs = [
    { seq: 1, author_kind: "owner" },
    { seq: 2, author_kind: "agent" },
    { seq: 3, author_kind: "owner" },
    { seq: 4, author_kind: "agent" },
  ];
  it("marks the last read message when someone wrote after it", () => {
    expect(unreadAfter(msgs, 1)).toBe(1);
    expect(unreadAfter(msgs, 2)).toBe(3);
    expect(unreadAfter(msgs, 3)).toBe(3);
  });
  it("puts the owner's own messages after the read one above the divider", () => {
    const sent = [
      { seq: 1, author_kind: "agent" },
      { seq: 2, author_kind: "owner" },
      { seq: 3, author_kind: "owner" },
      { seq: 4, author_kind: "agent" },
      { seq: 5, author_kind: "owner" },
    ];
    expect(unreadAfter(sent, 1)).toBe(3);
  });
  it("shows nothing when nothing new or never visited", () => {
    expect(unreadAfter(msgs, 4)).toBeNull();
    expect(unreadAfter(msgs, undefined)).toBeNull();
    expect(unreadAfter(msgs.slice(0, 3), 2)).toBeNull();
  });
  it("shows nothing when the read message isn't loaded", () => {
    expect(unreadAfter(msgs.slice(2), 1)).toBeNull();
  });
});

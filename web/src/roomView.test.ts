import { beforeEach, describe, expect, it } from "vitest";
import {
  hasUnread,
  stepConversation,
  jumpThreshold,
  showJump,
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

describe("Jump to latest", () => {
  it("waits for half the list's height, between 200 and 600 pixels", () => {
    expect(jumpThreshold(300)).toBe(200);
    expect(jumpThreshold(800)).toBe(400);
    expect(jumpThreshold(2000)).toBe(600);
  });

  it("hides near the bottom and after a small scroll up", () => {
    expect(showJump(0, 800, 0)).toBe(false);
    expect(showJump(30, 800, 3)).toBe(false);
    expect(showJump(150, 800, 0)).toBe(false);
    expect(showJump(400, 800, 0)).toBe(false);
  });

  it("shows far up, or off the bottom with new messages below", () => {
    expect(showJump(401, 800, 0)).toBe(true);
    expect(showJump(60, 800, 2)).toBe(true);
  });
});

describe("unread conversations", () => {
  it("marks someone else's message past the read mark", () => {
    expect(hasUnread({ seq: 9, author_kind: "agent" }, 8)).toBe(true);
    expect(hasUnread({ seq: 8, author_kind: "agent" }, 8)).toBe(false);
    expect(hasUnread({ seq: 9, author_kind: "owner" }, 8)).toBe(false);
    expect(hasUnread({ seq: 9, author_kind: "agent" }, undefined)).toBe(false);
    expect(hasUnread(undefined, 8)).toBe(false);
  });
});

describe("stepping through conversations", () => {
  const order = ["a", "b", "c", "d"];
  it("moves up and down and stops at the ends", () => {
    expect(stepConversation(order, "b", 1)).toBe("c");
    expect(stepConversation(order, "b", -1)).toBe("a");
    expect(stepConversation(order, "d", 1)).toBeUndefined();
    expect(stepConversation(order, "a", -1)).toBeUndefined();
    expect(stepConversation(order, undefined, 1)).toBe("a");
    expect(stepConversation(order, undefined, -1)).toBe("d");
  });
  it("skips to the next unread one", () => {
    const unread = (id: string) => id === "a" || id === "d";
    expect(stepConversation(order, "b", 1, unread)).toBe("d");
    expect(stepConversation(order, "b", -1, unread)).toBe("a");
    expect(stepConversation(order, "d", 1, unread)).toBeUndefined();
  });
});

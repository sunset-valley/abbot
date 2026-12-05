import { describe, expect, it } from "vitest";
import type { Agent, Room } from "./api";
import { pageTitle, unreadRooms } from "./pageTitle";

const room = (id: string, o: Partial<Room> = {}): Room => ({
  id,
  name: id,
  kind: "room",
  archived: false,
  memory: true,
  brief: "",
  created_at: "2026-12-01T00:00:00Z",
  ...o,
});
const last = (seq: number, author_kind: "agent" | "owner" = "agent") => ({
  seq,
  author_kind,
  author_name: "Ada",
  body: "hi",
  status: "complete" as const,
  created_at: "2026-12-05T00:00:00Z",
});
const agents = [
  { id: "agt_ada", name: "Ada", system: false },
  { id: "agt_lib", name: "Librarian", system: true },
] as Agent[];

describe("page title", () => {
  it("names the screen and leads with the unread count", () => {
    const rooms = [
      room("r1", { name: "Planning" }),
      room("d1", { kind: "dm", agent_id: "agt_ada", name: "dm" }),
    ];
    expect(pageTitle({ name: "room", id: "r1" }, rooms, agents, 0)).toBe(
      "Planning · Bot",
    );
    expect(pageTitle({ name: "room", id: "d1" }, rooms, agents, 2)).toBe(
      "(2) Ada · Bot",
    );
    expect(pageTitle({ name: "todos" }, rooms, agents, 0)).toBe("To-dos · Bot");
    expect(pageTitle({ name: "home" }, rooms, agents, 1)).toBe("(1) Bot");
  });

  it("counts conversations with something new", () => {
    const rooms = [
      room("new", { last_message: last(5) }),
      room("read", { last_message: last(5) }),
      room("mine", { last_message: last(9, "owner") }),
      room("old", { archived: true, last_message: last(5) }),
      room("lib", { kind: "dm", agent_id: "agt_lib", last_message: last(5) }),
      room("open", { last_message: last(5) }),
    ];
    const read = (id: string) => (id === "read" ? 5 : 1);
    expect(unreadRooms(rooms, agents, read, "open", true)).toBe(1);
    // A hidden tab reads nothing, so the open one counts.
    expect(unreadRooms(rooms, agents, read, "open", false)).toBe(2);
  });
});

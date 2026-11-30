import { render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { App } from "./App";
import { mentionQuery } from "./components/Composer";
import { roomFileFromHref } from "./components/MessageView";
import { parseRoute } from "./router";

afterEach(() => vi.unstubAllGlobals());

test("shows the login form when signed out", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(
      async () =>
        new Response(
          JSON.stringify({
            error: { code: "UNAUTHORIZED", message: "sign in" },
          }),
          { status: 401 },
        ),
    ),
  );
  render(<App />);
  expect(await screen.findByLabelText("Password")).toBeInTheDocument();
});

test("mentionQuery finds the partial name before the caret", () => {
  expect(mentionQuery("hi @ad", 6)).toBe("ad");
  expect(mentionQuery("@", 1)).toBe("");
  expect(mentionQuery("mail me@ad", 10)).toBeNull();
  expect(mentionQuery("@test op", 8)).toBe("test op");
  expect(mentionQuery("@ ", 2)).toBeNull();
  expect(mentionQuery("(@cy", 4)).toBe("cy");
});

test("parseRoute", () => {
  expect(parseRoute("/rooms/room_1")).toEqual({ name: "room", id: "room_1" });
  expect(parseRoute("/settings")).toEqual({ name: "settings" });
  expect(parseRoute("/settings/memory")).toEqual({
    name: "settings",
    section: "memory",
  });
  expect(parseRoute("/wiki/people/ana.md")).toEqual({
    name: "wiki",
    path: "people/ana.md",
  });
  expect(parseRoute("/nope")).toEqual({ name: "home" });
});

test("roomFileFromHref", () => {
  expect(roomFileFromHref("notes/plan.md", "room_1")).toBe("notes/plan.md");
  expect(roomFileFromHref("./tea.md", "room_1")).toBe("tea.md");
  expect(
    roomFileFromHref("file:///Users/x/.bot/rooms/room_1/a%20b.md", "room_1"),
  ).toBe("a b.md");
  expect(roomFileFromHref("file:///etc/passwd", "room_1")).toBeNull();
  expect(roomFileFromHref("https://example.com/x.md", "room_1")).toBeNull();
  expect(roomFileFromHref("/api/x", "room_1")).toBeNull();
});

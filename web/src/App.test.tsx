import { render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { App } from "./App";
import { mentionQuery } from "./components/Composer";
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
  expect(mentionQuery("@ada done", 9)).toBeNull();
  expect(mentionQuery("(@cy", 4)).toBe("cy");
});

test("parseRoute", () => {
  expect(parseRoute("/rooms/room_1")).toEqual({ name: "room", id: "room_1" });
  expect(parseRoute("/settings")).toEqual({ name: "settings" });
  expect(parseRoute("/nope")).toEqual({ name: "home" });
});

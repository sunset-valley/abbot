import { describe, expect, it } from "vitest";
import type { Agent } from "../api";
import {
  attachmentPath,
  compose,
  mentionsAny,
  pasteAttaches,
  startsTyping,
} from "./Composer";

const agents = [
  { name: "Ada" },
  { name: "Bo-2" },
  { name: "Test Opencode" },
] as Agent[];

describe("mentionsAny", () => {
  it("matches member names like the server, ignoring case", () => {
    expect(mentionsAny("@ada hi", agents)).toBe(true);
    expect(mentionsAny("ask @BO-2 please", agents)).toBe(true);
    expect(mentionsAny("@test opencode, hi", agents)).toBe(true);
  });

  it("counts @all as addressing everyone", () => {
    expect(mentionsAny("@all status?", agents)).toBe(true);
    expect(mentionsAny("@Everyone hi", agents)).toBe(true);
    expect(mentionsAny("@所有人 看一下", agents)).toBe(true);
    expect(mentionsAny("@allison hi", agents)).toBe(false);
  });

  it("ignores text without a member mention", () => {
    expect(mentionsAny("hi there", agents)).toBe(false);
    expect(mentionsAny("@carol hi", agents)).toBe(false);
    expect(mentionsAny("mail me at x@ada", agents)).toBe(false);
    expect(mentionsAny("@@ada", agents)).toBe(false);
    expect(mentionsAny("@adam hi", agents)).toBe(false);
    expect(mentionsAny("@test hi", agents)).toBe(false);
  });
});

describe("compose", () => {
  const writer = { id: "a1", name: "Writer" } as Agent;
  const c = (agentId?: string) => ({
    id: "c",
    quote: "line one\nline two",
    comment: "too long",
    author: "Writer",
    agentId,
  });

  it("quotes each comment before the text", () => {
    expect(compose("thanks", [c()], [], true)).toBe(
      "> line one\n> line two\n\ntoo long\n\nthanks",
    );
  });

  it("addresses the commented agent when nothing is mentioned", () => {
    expect(compose("", [c("a1")], [writer])).toBe(
      "@Writer\n\n> line one\n> line two\n\ntoo long",
    );
  });

  it("keeps an explicit mention", () => {
    expect(compose("@Writer ok", [c("a1")], [writer])).not.toMatch(
      /^@Writer\n/,
    );
  });
});

describe("attachmentPath", () => {
  it("puts files under uploads/ without overwriting", () => {
    expect(attachmentPath("photo.png", new Set())).toBe("uploads/photo.png");
    const taken = new Set(["uploads/photo.png", "uploads/photo-2.png"]);
    expect(attachmentPath("photo.png", taken)).toBe("uploads/photo-3.png");
    expect(attachmentPath("README", new Set(["uploads/README"]))).toBe(
      "uploads/README-2",
    );
  });

  it("keeps names safe for the room files", () => {
    expect(attachmentPath("../a/b.txt", new Set())).toBe("uploads/_a_b.txt");
    expect(attachmentPath(".env", new Set())).toBe("uploads/env");
    expect(attachmentPath("", new Set())).toBe("uploads/file");
    expect(attachmentPath("截图 1.png", new Set())).toBe("uploads/截图 1.png");
  });
});

describe("pasteAttaches", () => {
  it("attaches screenshots and copied images with no text", () => {
    expect(pasteAttaches(["image.png"], "")).toBe(true);
  });

  it("attaches files copied in Finder, whose names come as text", () => {
    expect(pasteAttaches(["a.pdf"], "a.pdf")).toBe(true);
    expect(pasteAttaches(["a.pdf", "b.png"], "a.pdf\nb.png")).toBe(true);
    expect(pasteAttaches(["a.pdf"], "/Users/me/a.pdf")).toBe(true);
  });

  it("pastes the text when an app adds a picture of it", () => {
    expect(pasteAttaches(["image.png"], "Q3 revenue grew 12%")).toBe(false);
  });

  it("pastes plain text", () => {
    expect(pasteAttaches([], "hello")).toBe(false);
  });
});

describe("startsTyping", () => {
  const press = (target: Element, init: KeyboardEventInit) => {
    let seen: KeyboardEvent | undefined;
    const on = (e: KeyboardEvent) => (seen = e);
    window.addEventListener("keydown", on);
    target.dispatchEvent(
      new KeyboardEvent("keydown", { bubbles: true, ...init }),
    );
    window.removeEventListener("keydown", on);
    return startsTyping(seen!);
  };
  const mount = (html: string) => {
    document.body.innerHTML = html;
    return document.body.firstElementChild!;
  };

  it("takes a letter pressed on the page itself", () => {
    expect(press(mount("<p>text</p>"), { key: "h" })).toBe(true);
  });
  it("leaves shortcuts, named keys and the space bar alone", () => {
    const p = mount("<p>text</p>");
    expect(press(p, { key: "k", metaKey: true })).toBe(false);
    expect(press(p, { key: "c", ctrlKey: true })).toBe(false);
    expect(press(p, { key: "Escape" })).toBe(false);
    expect(press(p, { key: " " })).toBe(false);
  });
  it("leaves keys typed into a field alone", () => {
    expect(press(mount("<input />"), { key: "h" })).toBe(false);
    expect(press(mount("<textarea></textarea>"), { key: "h" })).toBe(false);
  });
  it("takes a letter while a clicked link or button still has the focus", () => {
    expect(press(mount('<a href="/rooms/1">Ada</a>'), { key: "h" })).toBe(true);
    expect(press(mount("<button>b</button>"), { key: "h" })).toBe(true);
  });
  it("stays out of the way while a dialog is open", () => {
    const p = mount('<p>text</p><div role="dialog"></div>');
    expect(press(p, { key: "h" })).toBe(false);
  });
});

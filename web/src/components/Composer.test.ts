import { describe, expect, it } from "vitest";
import type { Agent } from "../api";
import { compose, mentionsAny } from "./Composer";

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

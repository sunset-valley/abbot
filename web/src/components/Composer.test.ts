import { describe, expect, it } from "vitest";
import type { Agent } from "../api";
import { mentionsAny } from "./Composer";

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

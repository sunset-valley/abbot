import { beforeEach, describe, expect, it } from "vitest";
import { readDraft, saveDraft } from "./drafts";

describe("drafts", () => {
  beforeEach(() => localStorage.clear());

  it("keeps a draft per conversation and forgets an empty one", () => {
    saveDraft("room_a", "half a thought");
    saveDraft("room_b", "other");
    expect(readDraft("room_a")).toBe("half a thought");
    saveDraft("room_a", "  ");
    expect(readDraft("room_a")).toBe("");
    expect(readDraft("room_b")).toBe("other");
  });

  it("keeps only the newest 50", () => {
    for (let i = 0; i < 55; i++) saveDraft(`r${i}`, "x", i);
    expect(readDraft("r0")).toBe("");
    expect(readDraft("r4")).toBe("");
    expect(readDraft("r5")).toBe("x");
    expect(readDraft("r54")).toBe("x");
  });
});

import { describe, expect, it } from "vitest";
import { resolveWikiLink } from "./WikiPage";

describe("resolveWikiLink", () => {
  it("resolves page links against the page's folder", () => {
    expect(resolveWikiLink("index.md", "projects/garden.md")).toBe(
      "projects/garden.md",
    );
    expect(resolveWikiLink("people/ana.md", "../projects/garden.md")).toBe(
      "projects/garden.md",
    );
    expect(resolveWikiLink("people/ana.md", "bob.md#work")).toBe(
      "people/bob.md",
    );
  });
  it("leaves external links alone", () => {
    expect(resolveWikiLink("index.md", "https://example.com")).toBeNull();
    expect(resolveWikiLink("index.md", "#top")).toBeNull();
  });
});

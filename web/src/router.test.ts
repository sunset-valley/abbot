import { describe, expect, it } from "vitest";
import { parseRoute } from "./router";

describe("parseRoute", () => {
  it("parses an agent's memory pages", () => {
    expect(parseRoute("/agents/agent_1/memory")).toEqual({
      name: "memory",
      agentId: "agent_1",
      path: "",
    });
    expect(parseRoute("/agents/agent_1/memory/notes/owner.md")).toEqual({
      name: "memory",
      agentId: "agent_1",
      path: "notes/owner.md",
    });
  });
  it("keeps the other routes", () => {
    expect(parseRoute("/wiki/index.md")).toEqual({
      name: "wiki",
      path: "index.md",
    });
    expect(parseRoute("/rooms/r1")).toEqual({ name: "room", id: "r1" });
    expect(parseRoute("/rooms/r1", "?m=42")).toEqual({
      name: "room",
      id: "r1",
      seq: 42,
    });
    expect(parseRoute("/rooms/r1", "?m=nope")).toEqual({
      name: "room",
      id: "r1",
    });
  });
  it("parses the apps page", () => {
    expect(parseRoute("/apps")).toEqual({ name: "apps", app: "" });
    expect(parseRoute("/apps/mail")).toEqual({ name: "apps", app: "mail" });
    expect(parseRoute("/apps/rss/x")).toEqual({ name: "home" });
  });
  it("parses the mail app", () => {
    expect(parseRoute("/mail")).toEqual({
      name: "mail",
      account: "",
      open: "",
    });
    expect(parseRoute("/mail", "?account=conn_1&open=m1")).toEqual({
      name: "mail",
      account: "conn_1",
      open: "m1",
    });
  });
});

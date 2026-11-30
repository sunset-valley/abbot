import { expect, test } from "vitest";
import { AGENT_COLORS, agentColor, bubbleColor, inkOn } from "./Avatar";

test("agentColor uses a set color, else a stable one from the id", () => {
  expect(agentColor({ id: "agt_1", color: "#ABCDEF" })).toBe("#abcdef");
  const derived = agentColor({ id: "agt_1", color: "" });
  expect(AGENT_COLORS).toContain(derived);
  expect(agentColor({ id: "agt_1", color: "🤖" })).toBe(derived);
});

test("bubbleColor darkens until white text passes 4.5:1", () => {
  expect(bubbleColor("#000000")).toBe("#000000");
  const teal = bubbleColor("#3ec5a8");
  expect(teal).not.toBe("#3ec5a8");
  expect(parseInt(teal.slice(1, 3), 16)).toBeLessThan(0x3e);
});

test("inkOn picks dark text on light colors", () => {
  expect(inkOn("#f5a03c")).not.toBe("#ffffff");
  expect(inkOn("#6a6bf5")).toBe("#ffffff");
});

import { expect, test } from "vitest";
import { dayLabel, plainLine, shortTime } from "./time";

test("shortTime and dayLabel name today and yesterday", () => {
  const now = new Date(2026, 10, 30, 12, 0);
  expect(shortTime(new Date(2026, 10, 30, 9, 5).toISOString(), now)).toMatch(
    /9/,
  );
  expect(dayLabel(new Date(2026, 10, 30, 9).toISOString(), now)).toBe("Today");
  expect(dayLabel(new Date(2026, 10, 29, 9).toISOString(), now)).toBe(
    "Yesterday",
  );
});

test("plainLine flattens Markdown to one line", () => {
  expect(plainLine("**Done.**\n\n- a `b`\n```\ncode\n```")).toBe("Done. - a b");
});

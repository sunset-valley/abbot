import { expect, test } from "vitest";
import { systemKind } from "./systemMessage";

// Each body is the server's format string filled in (see the files named
// at the top of systemMessage.ts).

test("routine changes, with spaced agent names and odd routine names", () => {
  expect(
    systemKind(
      "@Secretary created the routine 理发出发提醒（12/4）: once at 2026-12-04 16:00 America/Edmonton.",
    ),
  ).toEqual({
    kind: "routine-created",
    agent: "Secretary",
    routine: "理发出发提醒（12/4）",
    schedule: { once: true, when: "2026-12-04 16:00", tz: "America/Edmonton" },
  });
  expect(
    systemKind(
      "@Secretary changed the routine Manulife 报销处理提醒（今天）: once at 2026-12-03 17:00 America/Edmonton, paused.",
    ),
  ).toMatchObject({
    kind: "routine-changed",
    agent: "Secretary",
    routine: "Manulife 报销处理提醒（今天）",
    paused: true,
  });
  expect(
    systemKind(
      "@Site Scout changed the routine Plan: week one: `0 8 * * 1-5` Asia/Shanghai.",
    ),
  ).toEqual({
    kind: "routine-changed",
    agent: "Site Scout",
    routine: "Plan: week one",
    schedule: { once: false, cron: "0 8 * * 1-5", tz: "Asia/Shanghai" },
    paused: false,
  });
  expect(systemKind("@Site Scout deleted the routine Site check.")).toEqual({
    kind: "routine-deleted",
    agent: "Site Scout",
    routine: "Site check",
  });
});

test("routines running", () => {
  expect(
    systemKind(
      "Routines reached today's token budget (200000 tokens): Daily brief and other routines will not run until tomorrow. Change the budget in Settings → Routines.",
    ),
  ).toEqual({ kind: "routine-budget", tokens: 200000, routine: "Daily brief" });
  expect(
    systemKind(
      "Site Scout's computer is offline, so the routine Site check did not run. You will not be told again until it runs.",
    ),
  ).toEqual({
    kind: "routine-offline",
    agent: "Site Scout",
    routine: "Site check",
    waitHours: 0,
  });
  expect(
    systemKind(
      "Ada's computer is offline, so the routine Site check is waiting: it runs once when the computer is back, if that is within 12 hours. You will not be told again until it runs.",
    ),
  ).toMatchObject({
    kind: "routine-offline",
    routine: "Site check",
    waitHours: 12,
  });
  expect(
    systemKind(
      "Paused the routine Site check after 3 failed runs in a row. Last error: exit (1):\nno network",
    ),
  ).toEqual({
    kind: "routine-failing",
    routine: "Site check",
    runs: 3,
    reason: "exit (1):\nno network",
  });
});

test("tasks", () => {
  expect(systemKind("#4 → @Site Scout: Fix the login: redirect")).toEqual({
    kind: "task-assigned",
    num: 4,
    agent: "Site Scout",
    title: "Fix the login: redirect",
  });
  expect(
    systemKind("#4 is ready and waits for @Ada's computer to come online."),
  ).toEqual({ kind: "task-waiting", num: 4, agent: "Ada" });
  expect(
    systemKind("#4 is blocked: @Ada's reply failed (model error (429))."),
  ).toEqual({
    kind: "task-blocked",
    num: 4,
    agent: "Ada",
    reason: "model error (429)",
  });
  expect(systemKind("@Ada finished without updating #4.")).toEqual({
    kind: "task-unfinished",
    num: 4,
    agent: "Ada",
  });
  expect(systemKind("All 6 tasks on the board are done.")).toEqual({
    kind: "tasks-done",
    count: 6,
  });
});

test("conversation control and the brief", () => {
  expect(
    systemKind(
      "Paused: agents started 8 replies here on their own since your last message. Write in the room to let them continue.",
    ),
  ).toEqual({ kind: "auto-paused", replies: 8 });
  expect(
    systemKind(
      "The owner updated the room's brief:\n\nShip v2.\n\n- tests first",
    ),
  ).toEqual({ kind: "brief", brief: "Ship v2.\n\n- tests first" });
  expect(systemKind("The owner cleared the room's brief.")).toEqual({
    kind: "brief",
    brief: "",
  });
});

test("unknown text stays a plain message", () => {
  expect(systemKind("Something new happened.")).toBeNull();
  expect(systemKind("@Ada created the routine X: every day.")).toBeNull();
});

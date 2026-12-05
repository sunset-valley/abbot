import { describe, expect, it } from "vitest";
import {
  groupRoutines,
  defaultSchedule,
  describeSchedule,
  fromSchedule,
  routineState,
  toSchedule,
} from "./routineSchedule";

describe("routine schedules", () => {
  it("turns presets into cron and back", () => {
    for (const f of [
      { ...defaultSchedule, preset: "daily" as const, time: "07:30" },
      { ...defaultSchedule, preset: "weekdays" as const, time: "08:00" },
      { ...defaultSchedule, preset: "weekly" as const, time: "18:05", day: 5 },
      { ...defaultSchedule, preset: "hours" as const, hours: 6 },
    ]) {
      const { cron } = toSchedule(f);
      const back = fromSchedule(cron);
      expect(back.preset).toBe(f.preset);
      expect(toSchedule(back).cron).toBe(cron);
    }
    expect(toSchedule({ ...defaultSchedule, preset: "weekdays" }).cron).toBe(
      "0 8 * * 1-5",
    );
  });

  it("keeps one-offs and unusual expressions", () => {
    expect(
      toSchedule({
        ...defaultSchedule,
        preset: "once",
        at: "2026-12-01T09:00",
      }),
    ).toEqual({ cron: "", at: "2026-12-01 09:00" });
    expect(fromSchedule("", "2026-12-01 09:00").preset).toBe("once");
    expect(fromSchedule("0 9 1 * *").preset).toBe("custom");
    expect(fromSchedule("0 9 * * 1,3").preset).toBe("custom");
    expect(describeSchedule("0 8 * * 1-5")).toBe("weekdays at 08:00");
    expect(describeSchedule("0 9 * * 7")).toBe("Sundays at 09:00");
    expect(describeSchedule("15 9 1 * *")).toBe("cron 15 9 1 * *");
  });
});

describe("routine state", () => {
  const now = new Date("2026-11-30T12:00:00Z");
  const base = { enabled: true, failures: 0, next_runs: [] as string[] };
  it("tells scheduled, done, failed and paused apart", () => {
    expect(
      routineState({ ...base, next_runs: ["2026-12-01T08:00:00Z"] }, now),
    ).toBe("scheduled");
    expect(routineState(base, now)).toBe("done");
    expect(routineState({ ...base, enabled: false, failures: 3 }, now)).toBe(
      "failed",
    );
    expect(
      routineState(
        { ...base, enabled: false, at: "2026-11-29T08:00:00Z" },
        now,
      ),
    ).toBe("done");
    expect(
      routineState(
        { ...base, enabled: false, at: "2026-12-29T08:00:00Z" },
        now,
      ),
    ).toBe("paused");
    expect(routineState({ ...base, enabled: false }, now)).toBe("paused");
  });
});

describe("grouping routines", () => {
  const now = new Date("2026-12-05T12:00:00Z");
  const r = (
    name: string,
    o: Partial<{
      enabled: boolean;
      at: string;
      failures: number;
      next_runs: string[];
      updated_at: string;
    }> = {},
  ) => ({
    name,
    enabled: true,
    failures: 0,
    next_runs: [] as string[],
    updated_at: "2026-12-01T00:00:00Z",
    ...o,
  });

  it("puts the soonest first and finished one-offs apart", () => {
    const { current, finished } = groupRoutines(
      [
        r("paused", { enabled: false }),
        r("old reminder", { enabled: false, at: "2026-12-01T09:00:00Z" }),
        r("evening", { next_runs: ["2026-12-05T18:00:00Z"] }),
        r("broken", { enabled: false, failures: 3 }),
        r("new reminder", { enabled: false, at: "2026-12-04T09:00:00Z" }),
        r("soon", { next_runs: ["2026-12-05T13:00:00Z"] }),
      ],
      now,
    );
    expect(current.map((x) => x.name)).toEqual([
      "soon",
      "evening",
      "broken",
      "paused",
    ]);
    expect(finished.map((x) => x.name)).toEqual([
      "new reminder",
      "old reminder",
    ]);
  });
});

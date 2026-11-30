import { describe, expect, it } from "vitest";
import {
  defaultSchedule,
  describeSchedule,
  fromSchedule,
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

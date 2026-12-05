// Schedule presets for the routine form. Each fills in a cron expression
// (or a one-off time), and an existing routine's schedule is read back into
// the preset that produced it, or "custom".

export type Preset =
  "daily" | "weekdays" | "weekly" | "hours" | "once" | "custom";

export interface ScheduleForm {
  preset: Preset;
  /** "HH:MM" for daily, weekdays and weekly. */
  time: string;
  /** 0 (Sunday) to 6, for weekly. */
  day: number;
  /** Every N hours. */
  hours: number;
  /** "YYYY-MM-DDTHH:MM" for once (a datetime-local value). */
  at: string;
  /** The expression for custom. */
  cron: string;
}

export const DAYS = [
  "Sunday",
  "Monday",
  "Tuesday",
  "Wednesday",
  "Thursday",
  "Friday",
  "Saturday",
];

export const defaultSchedule: ScheduleForm = {
  preset: "daily",
  time: "08:00",
  day: 1,
  hours: 4,
  at: "",
  cron: "0 8 * * *",
};

function hm(time: string): [number, number] {
  const m = /^(\d{1,2}):(\d{2})$/.exec(time.trim());
  if (!m) return [8, 0];
  return [Math.min(23, Number(m[1])), Math.min(59, Number(m[2]))];
}

/** The cron expression or one-off time the form describes. */
export function toSchedule(f: ScheduleForm): { cron: string; at: string } {
  const [h, m] = hm(f.time);
  switch (f.preset) {
    case "daily":
      return { cron: `${m} ${h} * * *`, at: "" };
    case "weekdays":
      return { cron: `${m} ${h} * * 1-5`, at: "" };
    case "weekly":
      return { cron: `${m} ${h} * * ${f.day}`, at: "" };
    case "hours":
      return {
        cron: `0 */${Math.max(1, Math.min(23, Math.round(f.hours)))} * * *`,
        at: "",
      };
    case "once":
      return { cron: "", at: f.at.replace("T", " ") };
    case "custom":
      return { cron: f.cron.trim(), at: "" };
  }
}

const pad = (n: number) => String(n).padStart(2, "0");

/**
 * Reads a routine's schedule back into the form. at is the one-off time
 * already in the routine's zone ("YYYY-MM-DD HH:MM"), if any.
 */
export function fromSchedule(cron: string, at?: string): ScheduleForm {
  const f = { ...defaultSchedule, cron };
  if (!cron && at) return { ...f, preset: "once", at: at.replace(" ", "T") };
  const p = cron.trim().split(/\s+/);
  if (p.length !== 5) return { ...f, preset: "custom" };
  const [min, hour, dom, mon, dow] = p;
  const num = /^\d+$/;
  if (dom !== "*" || mon !== "*") return { ...f, preset: "custom" };
  const every = /^\*\/(\d+)$/.exec(hour);
  if (min === "0" && every && dow === "*")
    return { ...f, preset: "hours", hours: Number(every[1]) };
  if (!num.test(min) || !num.test(hour)) return { ...f, preset: "custom" };
  const time = `${pad(Number(hour))}:${pad(Number(min))}`;
  if (dow === "*") return { ...f, preset: "daily", time };
  if (dow === "1-5") return { ...f, preset: "weekdays", time };
  if (/^[0-7]$/.test(dow))
    return { ...f, preset: "weekly", time, day: Number(dow) % 7 };
  return { ...f, preset: "custom" };
}

/** A one-line description, such as "weekdays at 08:00". */
export function describeSchedule(cron: string, at?: string): string {
  const f = fromSchedule(cron, at);
  switch (f.preset) {
    case "daily":
      return `every day at ${f.time}`;
    case "weekdays":
      return `weekdays at ${f.time}`;
    case "weekly":
      return `${DAYS[f.day]}s at ${f.time}`;
    case "hours":
      return f.hours === 1 ? "every hour" : `every ${f.hours} hours`;
    case "once":
      return `once, ${f.at.replace("T", " ")}`;
    case "custom":
      return `cron ${cron}`;
  }
}

/** Formats a time in a zone, such as "Mon 1 Dec 08:00". */
export function inZone(iso: string, tz: string) {
  try {
    return new Date(iso).toLocaleString([], {
      timeZone: tz,
      weekday: "short",
      day: "numeric",
      month: "short",
      hour: "2-digit",
      minute: "2-digit",
    });
  } catch {
    return new Date(iso).toLocaleString();
  }
}

/** "in 5 min", "in 3 h", "tomorrow 08:00", or a date: when a run is due. */
export function untilRun(iso: string, tz: string, now = new Date()): string {
  const t = new Date(iso);
  const mins = Math.round((t.getTime() - now.getTime()) / 60000);
  if (mins < 1) return "now";
  if (mins < 60) return `in ${mins} min`;
  if (mins < 12 * 60) return `in ${Math.round(mins / 60)} h`;
  const day = (d: Date) =>
    new Intl.DateTimeFormat("en-CA", { timeZone: tz }).format(d);
  const time = t.toLocaleTimeString([], {
    timeZone: tz,
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  });
  if (day(t) === day(now)) return `today ${time}`;
  if (day(t) === day(new Date(now.getTime() + 864e5)))
    return `tomorrow ${time}`;
  return inZone(iso, tz);
}

export type RoutineState = "scheduled" | "done" | "failed" | "paused";

/** Where a routine stands: due again, a one-off that has run, turned off
 * after failing, or paused by hand. */
export function routineState(
  r: {
    enabled: boolean;
    at?: string;
    failures: number;
    next_runs: string[];
  },
  now = new Date(),
): RoutineState {
  if (r.enabled) return r.next_runs.length > 0 ? "scheduled" : "done";
  if (r.failures >= 3) return "failed";
  // A one-off turns itself off once its time has passed.
  if (r.at && new Date(r.at) <= now) return "done";
  return "paused";
}

/**
 * Splits a conversation's routines for the side panel: current ones first
 * (those that will run, soonest at the top, then failed and paused ones),
 * and finished one-offs apart, newest first.
 */
export function groupRoutines<
  R extends {
    name: string;
    enabled: boolean;
    at?: string;
    failures: number;
    next_runs: string[];
    updated_at: string;
  },
>(routines: R[], now = new Date()): { current: R[]; finished: R[] } {
  const rank = { scheduled: 0, failed: 1, paused: 2, done: 3 };
  const current: R[] = [];
  const finished: R[] = [];
  for (const r of routines) {
    (routineState(r, now) === "done" ? finished : current).push(r);
  }
  current.sort((a, b) => {
    const d = rank[routineState(a, now)] - rank[routineState(b, now)];
    if (d !== 0) return d;
    const na = a.next_runs[0] ?? "";
    const nb = b.next_runs[0] ?? "";
    if (na && nb && na !== nb) return Date.parse(na) - Date.parse(nb);
    return a.name.localeCompare(b.name);
  });
  const when = (r: R) => Date.parse(r.at ?? r.updated_at) || 0;
  finished.sort((a, b) => when(b) - when(a));
  return { current, finished };
}

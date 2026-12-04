// System messages are plain text from the server (dispatch/tasks.go,
// dispatch/routine_tools.go, dispatch/routines.go, dispatch/dispatch.go,
// api/notes.go): Slack, the room list and agents' history read the body as
// it is. The web reads the same text back into a kind so it can draw each
// one, old messages included. Text it does not recognise stays a plain
// system message, so a changed server string only loses its styling.

/** A routine's schedule as the server writes it (DescribeSchedule). */
export type Schedule =
  | { once: true; when: string; tz: string }
  | { once: false; cron: string; tz: string };

export type SystemKind =
  // Routine changes an agent made with its routine tools.
  | {
      kind: "routine-created";
      agent: string;
      routine: string;
      schedule: Schedule;
    }
  | {
      kind: "routine-changed";
      agent: string;
      routine: string;
      schedule: Schedule;
      paused: boolean;
    }
  | { kind: "routine-deleted"; agent: string; routine: string }
  // Routines running.
  | { kind: "routine-budget"; tokens: number; routine: string }
  | {
      kind: "routine-offline";
      agent: string;
      routine: string;
      /** A one-off waits this many hours for the computer; 0 means skipped. */
      waitHours: number;
    }
  | { kind: "routine-failing"; routine: string; runs: number; reason: string }
  // Tasks.
  | { kind: "task-assigned"; num: number; agent: string; title: string }
  | { kind: "task-waiting"; num: number; agent: string }
  | { kind: "task-blocked"; num: number; agent: string; reason: string }
  | { kind: "task-unfinished"; num: number; agent: string }
  | { kind: "tasks-done"; count: number }
  // Conversation control.
  | { kind: "auto-paused"; replies: number }
  // The room's brief.
  | { kind: "brief"; brief: string };

const schedule = (s: string): Schedule | null => {
  const once = /^once at (\d{4}-\d\d-\d\d \d\d:\d\d) (\S*)$/.exec(s);
  if (once) return { once: true, when: once[1], tz: once[2] };
  const cron = /^`([^`]*)` (\S*)$/.exec(s);
  if (cron) return { once: false, cron: cron[1], tz: cron[2] };
  return null;
};

// The schedule is the last ": " part that reads as one, so a routine name
// with its own ": " stays whole.
const SCHEDULE =
  "(once at \\d{4}-\\d\\d-\\d\\d \\d\\d:\\d\\d \\S*|`[^`]*` \\S*)";
const routineChange = new RegExp(
  `^@(.+?) (created|changed) the routine (.+): ${SCHEDULE}(, paused)?\\.$`,
  "s",
);

/** Reads a system message's body; null when it is not one of the known kinds. */
export function systemKind(body: string): SystemKind | null {
  let m: RegExpExecArray | null;
  if ((m = routineChange.exec(body))) {
    const s = schedule(m[4])!;
    return m[2] === "created"
      ? { kind: "routine-created", agent: m[1], routine: m[3], schedule: s }
      : {
          kind: "routine-changed",
          agent: m[1],
          routine: m[3],
          schedule: s,
          paused: !!m[5],
        };
  }
  if ((m = /^@(.+?) deleted the routine (.+)\.$/s.exec(body)))
    return { kind: "routine-deleted", agent: m[1], routine: m[2] };
  if (
    (m =
      /^Routines reached today's token budget \((\d+) tokens\): (.+) and other routines will not run until tomorrow\./s.exec(
        body,
      ))
  )
    return { kind: "routine-budget", tokens: Number(m[1]), routine: m[2] };
  if (
    (m =
      /^(.+?)'s computer is offline, so the routine (.+?) (?:did not run|is waiting: it runs once when the computer is back, if that is within (\d+) hours)/s.exec(
        body,
      ))
  )
    return {
      kind: "routine-offline",
      agent: m[1],
      routine: m[2],
      waitHours: Number(m[3] ?? 0),
    };
  if (
    (m =
      /^Paused the routine (.+) after (\d+) failed runs in a row\. Last error: (.*)$/s.exec(
        body,
      ))
  )
    return {
      kind: "routine-failing",
      routine: m[1],
      runs: Number(m[2]),
      reason: m[3].trim(),
    };
  if ((m = /^#(\d+) → @(.+?): (.+)$/s.exec(body)))
    return {
      kind: "task-assigned",
      num: Number(m[1]),
      agent: m[2],
      title: m[3],
    };
  if (
    (m =
      /^#(\d+) is ready and waits for @(.+)'s computer to come online\.$/s.exec(
        body,
      ))
  )
    return { kind: "task-waiting", num: Number(m[1]), agent: m[2] };
  if ((m = /^#(\d+) is blocked: @(.+?)'s reply failed \((.*)\)\.$/s.exec(body)))
    return {
      kind: "task-blocked",
      num: Number(m[1]),
      agent: m[2],
      reason: m[3].trim(),
    };
  if ((m = /^@(.+?) finished without updating #(\d+)\.$/s.exec(body)))
    return { kind: "task-unfinished", num: Number(m[2]), agent: m[1] };
  if ((m = /^All (\d+) tasks on the board are done\.$/.exec(body)))
    return { kind: "tasks-done", count: Number(m[1]) };
  if (
    (m =
      /^Paused: agents started (\d+) replies here on their own since your last message\./.exec(
        body,
      ))
  )
    return { kind: "auto-paused", replies: Number(m[1]) };
  if (body === "The owner cleared the room's brief.")
    return { kind: "brief", brief: "" };
  if ((m = /^The owner updated the room's brief:\n\n([\s\S]*)$/.exec(body)))
    return { kind: "brief", brief: m[1] };
  return null;
}

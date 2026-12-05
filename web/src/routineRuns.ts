import type { Message, Routine } from "./api";

// A routine run that found nothing new (it replied NOTHING_NEW or posted
// nothing) is quiet: its trigger and reply stay on the server, in the
// routine's run history, but the room does not show them at all.

export const isQuietRun = (m: Message) => !!m.routine_id && !!m.quiet;

/**
 * The messages the room shows: everything but quiet ones, which are routine
 * runs that found nothing and replies an agent passed on (or has not yet
 * decided to give) because the message @mentioned no one.
 */
export const visibleMessages = (messages: Message[]) =>
  messages.filter((m) => !m.quiet);

/**
 * Where the unread divider goes among the visible messages: after the last
 * one at or before dividerAt, and only when a visible message follows it.
 */
export function visibleDivider(
  visible: Message[],
  dividerAt: number | null,
): number | null {
  if (dividerAt == null) return null;
  let at: number | null = null;
  for (const m of visible) {
    if (m.seq <= dividerAt) at = m.seq;
    else return at;
  }
  return null;
}

/**
 * The one-off routine an agent's reply ran for: a reminder, shown as a card.
 * Replies to recurring routines (a patrol, a daily digest) stay plain, and
 * so does one whose routine was deleted.
 */
export function reminderOf(
  m: Message,
  routines: Routine[],
): Routine | undefined {
  if (!m.routine_id || m.author_kind !== "agent") return undefined;
  const r = routines.find((r) => r.id === m.routine_id);
  return r && !r.cron && r.at ? r : undefined;
}

/**
 * The messages a room shows, with each reminder's reply mapped to its
 * routine. A reminder's trigger line is left out: the card names the
 * routine already.
 */
export function withReminders(visible: Message[], routines: Routine[]) {
  const reminders = new Map<string, Routine>();
  const turns = new Set<string>();
  for (const m of visible) {
    const r = reminderOf(m, routines);
    if (!r) continue;
    reminders.set(m.id, r);
    if (m.turn_id) turns.add(m.turn_id);
  }
  const shown = visible.filter(
    (m) =>
      !(
        m.author_kind === "system" &&
        m.routine_id &&
        m.turn_id &&
        turns.has(m.turn_id)
      ),
  );
  return { shown, reminders };
}

/** A message the room shows, or earlier runs of one routine folded away. */
export type RoomItem =
  | { kind: "message"; m: Message }
  | {
      kind: "fold";
      /** The last folded message's id: stays put when older pages load. */
      key: string;
      /** The routine's name, from its trigger line. */
      name: string;
      runs: number;
      messages: Message[];
    };

const isTrigger = (m: Message) => m.author_kind === "system" && !!m.routine_id;
const dayOf = (m: Message) => new Date(m.created_at).toDateString();

/** A run asks for the owner (a choice or an approval) or is still going. */
const needsEye = (run: Message[]) =>
  run.some(
    (m) =>
      m.status === "streaming" ||
      m.cards?.some((c) => c.kind === "choice" || c.kind === "approval"),
  );

/**
 * Folds earlier runs of a routine that repeats back to back (a patrol every
 * half hour): of each same-day stretch of one routine's runs, all but the
 * newest fold into one line. Only runs wholly at or before foldUpTo fold,
 * the newest message read when the room opened, so a run that arrives
 * later, or one not yet seen, always shows, and so does the message the
 * "new since you left" divider follows.
 */
export function foldRuns(
  shown: Message[],
  foldUpTo: number | null,
): RoomItem[] {
  // Split into runs: a trigger and the messages of the same routine after
  // it. A reply whose trigger is on an older page starts a run too.
  const runs: Message[][] = [];
  for (const m of shown) {
    const last = runs[runs.length - 1];
    const tail = last?.[last.length - 1];
    if (
      m.routine_id &&
      tail &&
      tail.routine_id === m.routine_id &&
      !isTrigger(m) &&
      dayOf(tail) === dayOf(m)
    )
      last.push(m);
    else runs.push([m]);
  }

  const items: RoomItem[] = [];
  const foldable = (run: Message[]) =>
    foldUpTo != null &&
    !!run[0].routine_id &&
    run[run.length - 1].seq <= foldUpTo &&
    !needsEye(run);
  let i = 0;
  while (i < runs.length) {
    const run = runs[i];
    if (!foldable(run)) {
      for (const m of run) items.push({ kind: "message", m });
      i++;
      continue;
    }
    // The stretch of foldable runs of the same routine on the same day.
    let j = i + 1;
    while (
      j < runs.length &&
      foldable(runs[j]) &&
      runs[j][0].routine_id === run[0].routine_id &&
      dayOf(runs[j][0]) === dayOf(run[0])
    )
      j++;
    const earlier = runs.slice(i, j - 1);
    if (earlier.length > 0) {
      const messages = earlier.flat();
      const trigger = messages.find(isTrigger);
      items.push({
        kind: "fold",
        key: messages[messages.length - 1].id,
        name: trigger?.author_name ?? "Routine",
        runs: earlier.length,
        messages,
      });
    }
    for (const m of runs[j - 1]) items.push({ kind: "message", m });
    i = j;
  }
  return items;
}

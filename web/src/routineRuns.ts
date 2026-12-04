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

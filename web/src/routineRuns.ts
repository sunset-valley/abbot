import type { Message } from "./api";

// A routine run that found nothing new (it replied NOTHING_NEW or posted
// nothing) is quiet: its trigger and reply stay on the server, in the
// routine's run history, but the room does not show them at all.

export const isQuietRun = (m: Message) => !!m.routine_id && !!m.quiet;

/** The messages the room shows: everything but quiet routine runs. */
export const visibleMessages = (messages: Message[]) =>
  messages.filter((m) => !isQuietRun(m));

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

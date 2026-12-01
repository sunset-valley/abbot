import type { Message } from "./api";

// Repeated quiet routine runs ("nothing new") fold into one line. Only
// runs of the same routine that follow each other on the same day fold
// together: any other message, a run that found something, or a new day
// starts a fresh line. The unread divider also ends a fold, so it still
// sits right after the last run the owner had seen.

export interface QuietFolds {
  /** The first trigger of each fold, keyed by id, with every trigger in it. */
  runs: Map<string, Message[]>;
  /** Triggers drawn inside an earlier fold's line, not on their own. */
  hidden: Set<string>;
}

const isQuietTrigger = (m: Message) =>
  !!m.routine_id && m.author_kind === "system" && !!m.quiet;

// A quiet run's reply never shows; it does not break a fold.
const isQuietReply = (m: Message) =>
  !!m.routine_id && m.author_kind !== "system" && !!m.quiet;

const day = (m: Message) => new Date(m.created_at).toDateString();

export function foldQuietRuns(
  messages: Message[],
  breakAfter?: number | null,
): QuietFolds {
  const runs = new Map<string, Message[]>();
  const hidden = new Set<string>();
  let open: Message[] | null = null;
  for (const m of messages) {
    if (isQuietTrigger(m)) {
      const first = open?.[0];
      if (
        open &&
        first &&
        first.routine_id === m.routine_id &&
        day(first) === day(m)
      ) {
        open.push(m);
        hidden.add(m.id);
      } else {
        open = [m];
        runs.set(m.id, open);
      }
    } else if (!(
      open &&
      isQuietReply(m) &&
      m.routine_id === open[0]?.routine_id
    )) {
      open = null;
    }
    if (breakAfter != null && m.seq === breakAfter) open = null;
  }
  return { runs, hidden };
}

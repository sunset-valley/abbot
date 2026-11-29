import type { Schemas } from "@/lib/api";

export type Message = Schemas["Message"];
export type MessagePage = Schemas["MessagePage"];
export type RoomEvent = Schemas["RoomEventEnvelope"];
export type RoomRunStatus = Schemas["RoomRunStatus"];

/**
 * What the Room event stream has added on top of the fetched Message pages.
 * `appliedSeq` is the stream cursor: every Room Event at or below it is
 * reflected either in the pages (snapshot) or here.
 */
export interface RoomLiveState {
  appliedSeq: number;
  messages: Message[];
  /** room_seq of each Message whose message.created event this client saw. */
  seqByMessageId: Record<string, number>;
}

/** Projections an applied event batch made stale; the caller refetches them. */
export interface StaleProjections {
  room: boolean;
  members: boolean;
}

export function emptyLiveState(appliedSeq: number): RoomLiveState {
  return { appliedSeq, messages: [], seqByMessageId: {} };
}

/**
 * Pages arrive newest window first; each window is already oldest-to-newest.
 * Returns the whole history oldest first, without duplicates.
 */
export function historyFromPages(pages: readonly MessagePage[]): Message[] {
  const seen = new Set<string>();
  const history: Message[] = [];
  for (let index = pages.length - 1; index >= 0; index--) {
    for (const message of pages[index]!.items) {
      if (seen.has(message.id)) continue;
      seen.add(message.id);
      history.push(message);
    }
  }
  return history;
}

/** History followed by live Messages the pages do not contain yet. */
export function mergeTimeline(
  history: readonly Message[],
  live: readonly Message[],
): Message[] {
  const ids = new Set(history.map((message) => message.id));
  const merged = [...history];
  for (const message of live) {
    if (ids.has(message.id)) continue;
    ids.add(message.id);
    merged.push(message);
  }
  return merged;
}

/**
 * Re-bases live state on a freshly fetched first page: the cursor never moves
 * back, and live Messages the page now contains are dropped.
 */
export function rebaseLiveState(
  state: RoomLiveState | undefined,
  page: MessagePage,
): RoomLiveState {
  if (!state) return emptyLiveState(page.snapshot_room_seq);
  const fetched = new Set(page.items.map((message) => message.id));
  return {
    appliedSeq: Math.max(state.appliedSeq, page.snapshot_room_seq),
    messages: state.messages.filter((message) => !fetched.has(message.id)),
    seqByMessageId: state.seqByMessageId,
  };
}

/** Adds a Message this client just created, before its event arrives. */
export function addOwnMessage(
  state: RoomLiveState,
  message: Message,
): RoomLiveState {
  if (state.messages.some((existing) => existing.id === message.id))
    return state;
  return { ...state, messages: [...state.messages, message] };
}

const roomEventTypes = new Set([
  "room.updated",
  "room.participation.changed",
  "room.deleted",
]);
const memberEventTypes = new Set([
  "room.member.added",
  "room.member.role_changed",
  "room.member.removed",
]);

/**
 * Applies Room Events in room_seq order. Delivery is at least once, so events
 * at or below the cursor are skipped. Every event advances the cursor, even
 * types this client does not project (message.hidden, unknown types).
 */
export function applyRoomEvents(
  state: RoomLiveState,
  events: readonly RoomEvent[],
  onRunStatus?: (run: RoomRunStatus) => void,
): { state: RoomLiveState; stale: StaleProjections } {
  const stale: StaleProjections = { room: false, members: false };
  const sorted = [...events].sort((a, b) => a.room_seq - b.room_seq);
  let { appliedSeq, messages, seqByMessageId } = state;
  for (const event of sorted) {
    if (event.room_seq <= appliedSeq) continue;
    appliedSeq = event.room_seq;
    if (event.event_type === "message.created") {
      const message = (event.payload as { message?: Message }).message;
      if (!message) continue;
      seqByMessageId = { ...seqByMessageId, [message.id]: event.room_seq };
      if (!messages.some((existing) => existing.id === message.id))
        messages = [...messages, message];
    } else if (event.event_type === "agent_run.status_changed") {
      const run = (event.payload as { run?: RoomRunStatus }).run;
      if (run) onRunStatus?.(run);
    } else if (roomEventTypes.has(event.event_type)) {
      stale.room = true;
    } else if (memberEventTypes.has(event.event_type)) {
      stale.members = true;
    }
  }
  if (appliedSeq === state.appliedSeq) return { state, stale };
  return { state: { appliedSeq, messages, seqByMessageId }, stale };
}

/** Replaces a Run by run_id, or adds it. */
export function upsertRun(
  runs: readonly RoomRunStatus[],
  run: RoomRunStatus,
): RoomRunStatus[] {
  const index = runs.findIndex((existing) => existing.run_id === run.run_id);
  if (index < 0) return [...runs, run];
  // Status events may repeat or arrive late; keep the newest ordinal.
  if (runs[index]!.event_ordinal > run.event_ordinal) return [...runs];
  const next = [...runs];
  next[index] = run;
  return next;
}

/** Runs whose Agent is still working on a reply. */
export function activeRuns(runs: readonly RoomRunStatus[]): RoomRunStatus[] {
  return runs.filter((run) => run.status === "active" && !run.replied);
}

/** Agent runtime input Messages are for Agents, not the Human timeline. */
export function visibleMessages(messages: readonly Message[]): Message[] {
  return messages.filter((message) => message.message_kind !== "agent_runtime");
}

/** True when an event skips past the next expected room_seq. */
export function hasGap(state: RoomLiveState, event: RoomEvent): boolean {
  return event.room_seq > state.appliedSeq + 1;
}

/**
 * The first Message created after the reader's cursor, from a catch-up page
 * of Room Events, plus the room_seq of every Message the page names.
 */
export function unreadAnchor(
  events: readonly RoomEvent[],
  readThroughRoomSeq: number,
): { messageId?: string; seqByMessageId: Record<string, number> } {
  const seqByMessageId: Record<string, number> = {};
  let messageId: string | undefined;
  let anchorSeq = Number.POSITIVE_INFINITY;
  for (const event of events) {
    if (event.event_type !== "message.created") continue;
    if (event.room_seq <= readThroughRoomSeq) continue;
    const message = (event.payload as { message?: Message }).message;
    if (!message) continue;
    seqByMessageId[message.id] = event.room_seq;
    // The timeline never shows Agent runtime inputs, so one cannot anchor it.
    if (message.message_kind === "agent_runtime") continue;
    if (event.room_seq < anchorSeq) {
      anchorSeq = event.room_seq;
      messageId = message.id;
    }
  }
  return { messageId, seqByMessageId };
}

/** Text segments joined around mention references, as TeamHub requires. */
export interface Mention {
  actorId: string;
  kind: "human" | "agent";
  label: string;
}

/**
 * Splits composer text into Message segments. Each `@label` of a mention the
 * user picked becomes a reference segment; everything else is text. The
 * segment contents always concatenate back to `text`.
 */
export function buildSegments(
  text: string,
  mentions: readonly Mention[],
): Schemas["MessageSegment"][] {
  const tokens = [
    ...new Map(mentions.map((mention) => [`@${mention.label}`, mention])),
  ].sort((a, b) => b[0].length - a[0].length);
  const segments: Schemas["MessageSegment"][] = [];
  let buffer = "";
  let index = 0;
  while (index < text.length) {
    const match = tokens.find(([token]) => text.startsWith(token, index));
    if (match) {
      if (buffer) segments.push({ type: "text", content: buffer });
      buffer = "";
      const [token, mention] = match;
      segments.push({
        type: "reference",
        content: token,
        target: mention.actorId,
        target_type: mention.kind === "agent" ? "agent" : "user",
      });
      index += token.length;
      continue;
    }
    buffer += text[index];
    index += 1;
  }
  if (buffer) segments.push({ type: "text", content: buffer });
  return segments;
}

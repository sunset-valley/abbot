// Where the owner left each conversation, kept in this browser so the app
// reopens where they were: the last open room, the scroll position and the
// newest message read in each room, and each room's side panel choice.

const VIEWS_KEY = "bot.roomViews";
const LAST_KEY = "bot.lastRoom";
const MAX_VIEWS = 200;

export interface RoomView {
  /** The first message in view and its distance from the list's top. */
  anchor?: number;
  offset?: number;
  /** The reader was following the newest message. */
  atBottom?: boolean;
  /** The newest message that has been on screen. */
  read?: number;
  /** The side panel was open, and on which tab. */
  panel?: boolean;
  tab?: string;
  /** When this entry last changed, for dropping the oldest. */
  at?: number;
}

type Views = Record<string, RoomView>;

function readViews(): Views {
  try {
    const raw = localStorage.getItem(VIEWS_KEY);
    const v: unknown = raw ? JSON.parse(raw) : null;
    return v && typeof v === "object" ? (v as Views) : {};
  } catch {
    return {};
  }
}

export function readRoomView(roomId: string): RoomView {
  return readViews()[roomId] ?? {};
}

/** Merges patch into the room's saved view; read never moves backwards. */
export function saveRoomView(roomId: string, patch: RoomView) {
  const views = readViews();
  views[roomId] = mergeView(views[roomId], patch, Date.now());
  try {
    localStorage.setItem(VIEWS_KEY, JSON.stringify(prune(views)));
  } catch {
    // The position just won't stick.
  }
}

export function mergeView(
  prev: RoomView | undefined,
  patch: RoomView,
  now: number,
): RoomView {
  const next: RoomView = { ...prev, ...patch, at: now };
  if (prev?.read !== undefined && (next.read ?? 0) < prev.read)
    next.read = prev.read;
  return next;
}

/** Keeps the most recently used rooms. */
export function prune(views: Views, max = MAX_VIEWS): Views {
  const ids = Object.keys(views);
  if (ids.length <= max) return views;
  ids.sort((a, b) => (views[b].at ?? 0) - (views[a].at ?? 0));
  return Object.fromEntries(ids.slice(0, max).map((id) => [id, views[id]]));
}

export function lastRoomId(): string | null {
  try {
    return localStorage.getItem(LAST_KEY);
  } catch {
    return null;
  }
}

export function setLastRoomId(roomId: string) {
  try {
    localStorage.setItem(LAST_KEY, roomId);
  } catch {
    // Opening the app just won't resume here.
  }
}

/**
 * The seq of the message after which a "new since you left" divider goes:
 * the newest message read (or the owner's own messages right after it),
 * when someone else wrote after that. Null when nothing is new or the read
 * message isn't among those loaded.
 */
export function unreadAfter(
  messages: { seq: number; author_kind: string }[],
  read: number | undefined,
): number | null {
  if (read === undefined || !messages.length) return null;
  if (messages[0].seq > read) return null;
  const fresh = messages.some((m) => m.seq > read && m.author_kind !== "owner");
  if (!fresh) return null;
  let at: number | null = null;
  for (const m of messages) {
    if (m.seq <= read || (at !== null && m.author_kind === "owner")) at = m.seq;
    else if (at !== null) break;
  }
  return at;
}

/**
 * Whether a conversation in the sidebar has something new: its newest
 * message, from someone else, is past the newest one read here. A room
 * never opened in this browser has no read mark and shows nothing, so a
 * new browser doesn't light up every conversation.
 */
export function hasUnread(
  last: { seq: number; author_kind: string } | undefined,
  read: number | undefined,
): boolean {
  if (!last || read === undefined) return false;
  return last.author_kind !== "owner" && last.seq > read;
}

/**
 * How far above the newest message the reader must be before "Jump to
 * latest" shows: half the list's height, kept between 200 and 600 pixels.
 * A small scroll up to reread a line doesn't call for it.
 */
export function jumpThreshold(listHeight: number): number {
  return Math.min(600, Math.max(200, Math.round(listHeight / 2)));
}

/**
 * Whether to offer "Jump to latest": far enough up, or anywhere off the
 * bottom with new messages below.
 */
export function showJump(
  fromBottom: number,
  listHeight: number,
  unreadBelow: number,
): boolean {
  if (fromBottom < 40) return false;
  return unreadBelow > 0 || fromBottom > jumpThreshold(listHeight);
}

/**
 * The conversation a step up or down the sidebar lands on: the next one in
 * order, or with onlyUnread the next with something new. Stays put at
 * either end; from nowhere, starts at the top (or bottom going up).
 */
export function stepConversation(
  order: string[],
  current: string | undefined,
  dir: 1 | -1,
  onlyUnread?: (id: string) => boolean,
): string | undefined {
  const at = current ? order.indexOf(current) : -1;
  let i = at < 0 ? (dir === 1 ? -1 : order.length) : at;
  for (i += dir; i >= 0 && i < order.length; i += dir) {
    if (!onlyUnread || onlyUnread(order[i])) return order[i];
  }
  return undefined;
}

import { getLocale, t } from "@/i18n";
import type { RoomListItem } from "./queries";

const DAY = 24 * 60 * 60 * 1000;

const formatters = new Map<string, Intl.DateTimeFormat>();

/** Formatters are costly to build, so one per locale and option set. */
function formatter(options: Intl.DateTimeFormatOptions) {
  const key = `${getLocale()} ${JSON.stringify(options)}`;
  let cached = formatters.get(key);
  if (!cached) {
    cached = new Intl.DateTimeFormat(getLocale(), options);
    formatters.set(key, cached);
  }
  return cached;
}

function startOfDay(date: Date) {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate());
}

export function sameDay(a: string, b: string) {
  return (
    startOfDay(new Date(a)).getTime() === startOfDay(new Date(b)).getTime()
  );
}

export function formatTime(iso: string) {
  return formatter({ hour: "numeric", minute: "2-digit" }).format(
    new Date(iso),
  );
}

/** Day separator label: Today, Yesterday, or a date. */
export function formatDay(iso: string, now = new Date()) {
  const days = Math.round(
    (startOfDay(now).getTime() - startOfDay(new Date(iso)).getTime()) / DAY,
  );
  if (days === 0) return t("chat.today");
  if (days === 1) return t("chat.yesterday");
  return formatter({
    month: "long",
    day: "numeric",
    weekday: "short",
    year:
      new Date(iso).getFullYear() === now.getFullYear() ? undefined : "numeric",
  }).format(new Date(iso));
}

/** Compact timestamp for the Room list: time today, else a short date. */
export function formatListTime(iso: string, now = new Date()) {
  if (sameDay(iso, now.toISOString())) return formatTime(iso);
  return formatter({ month: "short", day: "numeric" }).format(new Date(iso));
}

export function roomTitle(
  room: Pick<RoomListItem, "kind" | "name"> & {
    direct_peer?: { display_name: string };
  },
) {
  return room.kind === "direct" && room.direct_peer
    ? room.direct_peer.display_name
    : room.name;
}

/** Newest activity first; pinned Rooms stay on top. */
export function sortRooms(rooms: readonly RoomListItem[]) {
  const activity = (room: RoomListItem) =>
    room.latest_message?.created_at ?? room.updated_at;
  return [...rooms].sort((a, b) => {
    if (!!a.pinned_at !== !!b.pinned_at) return a.pinned_at ? -1 : 1;
    return activity(b).localeCompare(activity(a));
  });
}

export function formatBytes(bytes: number) {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB"];
  let value = bytes / 1024;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${value < 10 ? value.toFixed(1) : Math.round(value)} ${units[unit]}`;
}

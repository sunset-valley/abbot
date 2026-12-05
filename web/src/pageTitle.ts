import type { Agent, Room } from "./api";
import type { Route } from "./router";
import { hasUnread } from "./roomView";

const APP = "Bot";

/**
 * The browser tab's title: the screen, then the app, led by how many
 * conversations have something new, so a background tab shows it.
 */
export function pageTitle(
  route: Route,
  rooms: Room[],
  agents: Agent[],
  unread: number,
): string {
  const page = pageName(route, rooms, agents);
  const base = page ? `${page} · ${APP}` : APP;
  return unread > 0 ? `(${unread}) ${base}` : base;
}

function pageName(route: Route, rooms: Room[], agents: Agent[]): string {
  switch (route.name) {
    case "room": {
      const room = rooms.find((r) => r.id === route.id);
      if (!room) return "";
      if (room.kind === "dm" && !room.mail)
        return agents.find((a) => a.id === room.agent_id)?.name ?? room.name;
      return room.name;
    }
    case "mail":
      return "Mail";
    case "todos":
      return "To-dos";
    case "routines":
      return "Routines";
    case "settings":
      return "Settings";
    case "search":
      return route.q ? `Search: ${route.q}` : "Search";
    case "wiki":
      return "Wiki";
    case "memory":
      return "Memory";
    case "apps":
      return "Apps";
    case "home":
      return "";
  }
}

/**
 * How many conversations in the sidebar have something new, leaving out the
 * one on screen while the owner is looking at it. While the tab is hidden
 * nothing is read, so the open one counts too.
 */
export function unreadRooms(
  rooms: Room[],
  agents: Agent[],
  readOf: (roomId: string) => number | undefined,
  openId: string | undefined,
  looking: boolean,
): number {
  const system = new Set(agents.filter((a) => a.system).map((a) => a.id));
  return rooms.filter(
    (r) =>
      !r.archived &&
      !r.mail &&
      !(r.agent_id && system.has(r.agent_id)) &&
      !(looking && r.id === openId) &&
      hasUnread(r.last_message, readOf(r.id)),
  ).length;
}

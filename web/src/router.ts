import { useSyncExternalStore } from "react";
import { lastRoomId } from "./roomView";

// A minimal path router: the app has a few screens and needs nothing more.

export type Route =
  | { name: "home" }
  | {
      name: "room";
      id: string;
      /** A message to show: ?m=<seq>. */ seq?: number;
    }
  | { name: "settings"; section?: string }
  | { name: "wiki"; path: string }
  | { name: "memory"; agentId: string; path: string }
  | { name: "search"; q: string }
  | { name: "routines"; roomId: string }
  | { name: "apps"; app: string }
  | { name: "mail"; account: string; open: string }
  | { name: "todos" };

export function parseRoute(path: string, search = ""): Route {
  if (path === "/search")
    return { name: "search", q: new URLSearchParams(search).get("q") ?? "" };
  const room = /^\/rooms\/([^/]+)$/.exec(path);
  if (room) {
    const seq = Number(new URLSearchParams(search).get("m"));
    return seq > 0
      ? { name: "room", id: decodeURIComponent(room[1]), seq }
      : { name: "room", id: decodeURIComponent(room[1]) };
  }
  if (path === "/settings") return { name: "settings" };
  if (path === "/todos") return { name: "todos" };
  const app = /^\/apps(?:\/([a-z-]+))?$/.exec(path);
  if (app) return { name: "apps", app: app[1] ?? "" };
  if (path === "/mail") {
    const q = new URLSearchParams(search);
    return {
      name: "mail",
      account: q.get("account") ?? "",
      open: q.get("open") ?? "",
    };
  }
  if (path === "/routines")
    return {
      name: "routines",
      roomId: new URLSearchParams(search).get("room") ?? "",
    };
  const memory = /^\/agents\/([^/]+)\/memory(?:\/(.*))?$/.exec(path);
  if (memory)
    return {
      name: "memory",
      agentId: decodeURIComponent(memory[1]),
      path: decodeURIComponent(memory[2] ?? ""),
    };
  const section = /^\/settings\/([a-z-]+)$/.exec(path);
  if (section) return { name: "settings", section: section[1] };
  if (path === "/wiki" || path.startsWith("/wiki/"))
    return {
      name: "wiki",
      path: decodeURIComponent(path.slice("/wiki/".length)),
    };
  return { name: "home" };
}

function subscribe(cb: () => void) {
  window.addEventListener("popstate", cb);
  return () => window.removeEventListener("popstate", cb);
}

export function useRoute(): Route {
  const loc = useSyncExternalStore(
    subscribe,
    () => window.location.pathname + window.location.search,
  );
  const i = loc.indexOf("?");
  const route =
    i < 0 ? parseRoute(loc) : parseRoute(loc.slice(0, i), loc.slice(i));
  if (route.name === "room")
    lastChat = `/rooms/${encodeURIComponent(route.id)}`;
  return route;
}

/** The top-level sections of the app rail. */
export type Section = "chat" | "todos" | "mail" | "routines" | "settings";

export const SECTION_HOME: Record<Section, string> = {
  chat: "/",
  todos: "/todos",
  mail: "/mail",
  routines: "/routines",
  settings: "/settings",
};

export function sectionOf(route: Route): Section {
  switch (route.name) {
    case "mail":
      return "mail";
    case "todos":
      return "todos";
    case "routines":
      return "routines";
    case "settings":
    case "apps":
    case "wiki":
    case "memory":
      return "settings";
    default:
      return "chat";
  }
}

let lastChat: string | null = null;

/** The last conversation opened, for "Back to chats". */
export function lastChatPath(): string | null {
  if (lastChat) return lastChat;
  const id = lastRoomId();
  return id ? `/rooms/${encodeURIComponent(id)}` : null;
}

export function navigate(path: string, opts: { replace?: boolean } = {}) {
  if (window.location.pathname + window.location.search === path) return;
  if (opts.replace) window.history.replaceState(null, "", path);
  else window.history.pushState(null, "", path);
  window.dispatchEvent(new PopStateEvent("popstate"));
}

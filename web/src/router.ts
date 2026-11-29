import { useSyncExternalStore } from "react";

// A minimal path router: the app has three screens and needs nothing more.

export type Route =
  { name: "home" } | { name: "room"; id: string } | { name: "settings" };

export function parseRoute(path: string): Route {
  const room = /^\/rooms\/([^/]+)$/.exec(path);
  if (room) return { name: "room", id: decodeURIComponent(room[1]) };
  if (path === "/settings") return { name: "settings" };
  return { name: "home" };
}

function subscribe(cb: () => void) {
  window.addEventListener("popstate", cb);
  return () => window.removeEventListener("popstate", cb);
}

export function useRoute(): Route {
  const path = useSyncExternalStore(subscribe, () => window.location.pathname);
  return parseRoute(path);
}

export function navigate(path: string) {
  if (window.location.pathname === path) return;
  window.history.pushState(null, "", path);
  window.dispatchEvent(new PopStateEvent("popstate"));
}

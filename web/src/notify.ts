import { useEffect } from "react";
import { subscribe } from "./events";
import { navigate } from "./router";

const key = "bot.notify";

export const notificationsSupported = () =>
  typeof window !== "undefined" && "Notification" in window;

export const notificationsOn = () =>
  notificationsSupported() &&
  Notification.permission === "granted" &&
  localStorage.getItem(key) === "1";

/** Asks for permission and turns reply notifications on or off. */
export async function setNotifications(on: boolean): Promise<boolean> {
  if (!on) {
    localStorage.removeItem(key);
    return false;
  }
  if (!notificationsSupported()) return false;
  const p = await Notification.requestPermission();
  if (p !== "granted") return false;
  localStorage.setItem(key, "1");
  return true;
}

/**
 * Shows a system notification when an agent finishes a reply, or the room
 * posts a system message (a task handed on, a pause, the board done), while
 * the app is in the background. Clicking it opens the room.
 */
export function useReplyNotifications() {
  useEffect(
    () =>
      subscribe((e) => {
        if (!notificationsOn() || !document.hidden) return;
        if (
          e.type === "message.created" &&
          e.data.author_kind === "system" &&
          !e.data.routine_id // a routine's trigger; its reply notifies
        ) {
          show(e.data.room_id, e.data.id, "Bot", e.data.body);
          return;
        }
        if (e.type !== "message.updated") return;
        const m = e.data;
        if (m.author_kind !== "agent" || m.quiet) return;
        if (m.status !== "complete" && m.status !== "failed") return;
        const body =
          m.status === "failed"
            ? `Failed: ${m.error ?? ""}`
            : m.body.replace(/\s+/g, " ").slice(0, 160);
        show(m.room_id, m.id, m.author_name, body);
      }),
    [],
  );
}

function show(roomId: string, tag: string, title: string, body: string) {
  const n = new Notification(title, {
    body: body.replace(/\s+/g, " ").slice(0, 160),
    tag,
    icon: "/logo.svg",
  });
  n.onclick = () => {
    window.focus();
    navigate(`/rooms/${roomId}`);
    n.close();
  };
}

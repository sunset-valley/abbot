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
 * Shows a system notification when an agent finishes a reply while the app
 * is in the background. Clicking it opens the room.
 */
export function useReplyNotifications() {
  useEffect(
    () =>
      subscribe((e) => {
        if (e.type !== "message.updated" || !notificationsOn()) return;
        const m = e.data;
        if (m.author_kind !== "agent" || !document.hidden) return;
        if (m.status !== "complete" && m.status !== "failed") return;
        const body =
          m.status === "failed"
            ? `Failed: ${m.error ?? ""}`
            : m.body.replace(/\s+/g, " ").slice(0, 160);
        const n = new Notification(m.author_name, { body, tag: m.id });
        n.onclick = () => {
          window.focus();
          navigate(`/rooms/${m.room_id}`);
          n.close();
        };
      }),
    [],
  );
}

import { useEffect } from "react";
import type { NewMail } from "./api";
import { senderName } from "./components/MailPreview";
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
        if (e.type === "mail.new") {
          showMail(e.data);
          return;
        }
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

/**
 * Announces new mail unless the owner is looking at the mail app. Each tab
 * shows it with the same tag, so the system shows it once.
 */
function showMail(d: {
  connection_id: string;
  account: string;
  count: number;
  messages: NewMail[];
}) {
  if (!notificationsOn() || d.messages.length === 0) return;
  if (!document.hidden && window.location.pathname === "/mail") return;
  const first = d.messages[0];
  const one = d.count === 1;
  const title = one
    ? senderName(first.from)
    : `${d.count} new emails · ${d.account}`;
  const body = one
    ? `${first.subject || "(no subject)"}\n${first.snippet}`
    : d.messages
        .slice(0, 4)
        .map((m) => `${senderName(m.from)}: ${m.subject || "(no subject)"}`)
        .join("\n");
  const n = new Notification(title, {
    body: body.slice(0, 300), // keeps its line breaks
    tag: `mail-${d.connection_id}-${first.id}`,
    icon: "/logo.svg",
  });
  const q = new URLSearchParams({ account: d.connection_id });
  if (one) q.set("open", first.id);
  n.onclick = () => {
    window.focus();
    navigate(`/mail?${q.toString()}`);
    n.close();
  };
}

/** Mail discussions seen this visit: their replies open the mail app. */
const mailRooms = new Set<string>();

/** Notes that a room is a mail discussion, which has no room page. */
export function markMailRoom(id: string) {
  mailRooms.add(id);
}

function show(roomId: string, tag: string, title: string, body: string) {
  const n = new Notification(title, {
    body: body.replace(/\s+/g, " ").slice(0, 160),
    tag,
    icon: "/logo.svg",
  });
  n.onclick = () => {
    window.focus();
    navigate(mailRooms.has(roomId) ? "/mail" : `/rooms/${roomId}`);
    n.close();
  };
}

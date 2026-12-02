import { Fragment, useCallback, useEffect, useRef, useState } from "react";
import {
  api,
  errorMessage,
  type Agent,
  type Card,
  type ConnectionAccess,
  type Message,
  type Room,
} from "../api";
import { useData } from "../data";
import { subscribe } from "../events";
import { markMailRoom } from "../notify";
import { clock, dayLabel } from "../time";
import { AgentAvatar, agentColor, bubbleColor } from "./Avatar";
import { Composer } from "./Composer";
import { confirmDialog } from "./Dialog";
import { Icon } from "./Icon";
import { MessageView } from "./MessageView";
import { useResizablePane } from "./ResizablePane";

// The mail app's discussion column: a conversation with one agent about the
// open email's thread. Each agent keeps its own discussion of each thread;
// the first message starts it. The agent reads the thread with its Gmail
// tools and, when its grant allows, sends or drafts replies.

const AGENT_KEY = "bot.mail.agent";

/** Sends that start a discussion with one click. */
const STARTERS = [
  "Summarize this email and tell me what it asks of me.",
  "Draft a reply for me to review.",
];

function savedAgent(): string {
  try {
    return localStorage.getItem(AGENT_KEY) ?? "";
  } catch {
    return "";
  }
}

function saveAgent(id: string) {
  try {
    localStorage.setItem(AGENT_KEY, id);
  } catch {
    // The choice just won't stick.
  }
}

type Eligible = { agent: Agent; access: ConnectionAccess };

export function MailDiscussion({
  conn,
  messageId,
  account,
  onClose,
  onOpenMail,
}: {
  conn: string;
  messageId: string;
  /** The email's account, for the notes. */
  account: string;
  onClose: () => void;
  /** Opens an email from a mail card the agent showed. */
  onOpenMail: (card: Card, id: string) => void;
}) {
  const { agents } = useData();
  const [grants, setGrants] = useState<
    { agent_id: string; access: ConnectionAccess }[] | null
  >(null);
  const [rooms, setRooms] = useState<Room[]>([]);
  const [agentId, setAgentId] = useState("");
  const [messages, setMessages] = useState<Message[]>([]);
  const [tools, setTools] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const listRef = useRef<HTMLDivElement>(null);
  // The column is as wide as the owner last dragged it, in this browser.
  const pane = useResizablePane({
    storageKey: "bot.mail.discuss.ratio",
    minPx: 320,
    label: "Resize discussion",
  });
  const stick = useRef(true);

  // Agents are matched at render, so a refresh of the agent list does not
  // reset the column (and the draft in its composer).
  const eligible: Eligible[] | null = grants
    ? grants.flatMap((g) => {
        const agent = agents.find((a) => a.id === g.agent_id);
        return agent ? [{ agent, access: g.access }] : [];
      })
    : null;

  useEffect(() => {
    let live = true;
    setError("");
    api
      .mailDiscussions(conn, messageId)
      .then((d) => {
        if (!live) return;
        setGrants(d.agents);
        setRooms(d.rooms);
        d.rooms.forEach((r) => markMailRoom(r.id));
        // The agent last used, if it can read this account; else one that
        // already discussed this thread; else one that can send from it.
        const ids = d.agents.map((g) => g.agent_id);
        const pick =
          [
            savedAgent(),
            ...d.rooms.map((r) => r.agent_id ?? ""),
            ...d.agents
              .filter((g) => g.access === "write")
              .map((g) => g.agent_id),
          ].find((id) => ids.includes(id)) ??
          ids[0] ??
          "";
        setAgentId((cur) => (ids.includes(cur) ? cur : pick));
      })
      .catch((e) => live && setError(errorMessage(e)));
    return () => {
      live = false;
    };
  }, [conn, messageId]);

  const room = rooms.find((r) => r.agent_id === agentId);
  const roomId = room?.id ?? "";
  const current = eligible?.find((e) => e.agent.id === agentId);

  const load = useCallback(async () => {
    if (!roomId) {
      setMessages([]);
      return;
    }
    try {
      setMessages(await api.messages(roomId));
    } catch (e) {
      setError(errorMessage(e));
    }
  }, [roomId]);

  useEffect(() => {
    setTools({});
    stick.current = true;
    void load();
    if (!roomId) return;
    return subscribe((e) => {
      switch (e.type) {
        case "ready":
          void load();
          break;
        case "room.deleted":
          if (e.data.room_id === roomId)
            setRooms((rs) => rs.filter((r) => r.id !== roomId));
          break;
        case "message.created":
          if (e.data.room_id !== roomId) return;
          setMessages((ms) =>
            ms.some((m) => m.id === e.data.id) ? ms : [...ms, e.data],
          );
          break;
        case "message.updated":
          if (e.data.room_id !== roomId) return;
          setMessages((ms) => ms.map((m) => (m.id === e.data.id ? e.data : m)));
          setTools((t) => {
            const { [e.data.id]: _, ...rest } = t;
            return rest;
          });
          break;
        case "message.delta":
          if (e.data.room_id !== roomId) return;
          setMessages((ms) =>
            ms.map((m) =>
              m.id === e.data.id ? { ...m, body: m.body + e.data.delta } : m,
            ),
          );
          break;
        case "turn.tool":
          if (e.data.room_id !== roomId) return;
          setTools((t) => ({
            ...t,
            [e.data.message_id]: e.data.state === "start" ? e.data.name : "",
          }));
          break;
      }
    });
  }, [roomId, load]);

  // Follow new output until the reader scrolls up.
  useEffect(() => {
    const el = listRef.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [messages, tools]);

  function choose(id: string) {
    setAgentId(id);
    saveAgent(id);
  }

  async function send(body: string, interrupt: boolean) {
    let id = roomId;
    if (!id) {
      const r = await api.startMailDiscussion(conn, messageId, agentId);
      markMailRoom(r.id);
      setRooms((rs) => (rs.some((x) => x.id === r.id) ? rs : [...rs, r]));
      id = r.id;
    }
    stick.current = true;
    const m = await api.postMessage(id, body, interrupt);
    setMessages((ms) => (ms.some((x) => x.id === m.id) ? ms : [...ms, m]));
  }

  async function starter(text: string) {
    setError("");
    try {
      await send(text, false);
    } catch (e) {
      setError(errorMessage(e));
    }
  }

  async function restart() {
    if (!room || !current) return;
    const yes = await confirmDialog(
      `Start over with ${current.agent.name}? This discussion of the email is deleted for good; mail already sent stays sent.`,
      { danger: true },
    );
    if (!yes) return;
    try {
      await api.deleteRoom(room.id);
      setRooms((rs) => rs.filter((r) => r.id !== room.id));
    } catch (e) {
      setError(errorMessage(e));
    }
  }

  const agent = current?.agent;
  const busy = messages.some((m) => m.status === "streaming" && !!m.agent_id);
  const tint = agent ? bubbleColor(agentColor(agent)) : undefined;
  const style = tint
    ? ({ "--send": tint, "--send-fg": "#fff" } as React.CSSProperties)
    : undefined;
  const shown = messages.filter((m) => !m.quiet);

  return (
    <aside
      ref={pane.paneRef}
      className={pane.dragging ? "mail-discuss resizing" : "mail-discuss"}
      aria-label="Discuss this email"
      style={{ ...style, ...pane.style }}
      // Escape stays here: the email's pane closes on it, which would
      // take the draft with it.
      onKeyDown={(e) => {
        if (e.key === "Escape") e.stopPropagation();
      }}
    >
      {pane.handle}
      <header className="mail-discuss-head">
        {agent ? (
          <AgentAvatar agent={agent} size={24} />
        ) : (
          <Icon name="message" size={16} />
        )}
        {eligible && eligible.length > 1 ? (
          <select
            className="mail-discuss-agent"
            value={agentId}
            onChange={(e) => choose(e.target.value)}
            aria-label="Agent"
          >
            {eligible.map((e) => (
              <option key={e.agent.id} value={e.agent.id}>
                {e.agent.name}
                {rooms.some((r) => r.agent_id === e.agent.id) ? " •" : ""}
              </option>
            ))}
          </select>
        ) : (
          <strong className="mail-discuss-title">
            {agent ? agent.name : "Discuss"}
          </strong>
        )}
        <span className="mail-discuss-spacer" />
        {room && (
          <button
            className="icon-btn"
            onClick={() => void restart()}
            aria-label="Start over"
            title="Start over"
          >
            <Icon name="refresh" size={15} />
          </button>
        )}
        <button
          className="icon-btn"
          onClick={onClose}
          aria-label="Close the discussion"
          title="Close"
        >
          <Icon name="x" />
        </button>
      </header>
      {current?.access === "read" && (
        <p className="mail-note small">
          {current.agent.name} can read {account} but not send from it. Give it
          write access in Settings → Gmail to let it send.
        </p>
      )}
      <div
        className="mail-discuss-list scroll"
        ref={listRef}
        onScroll={(e) => {
          const el = e.currentTarget;
          stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
        }}
      >
        {eligible === null && !error && (
          <p className="meta small mail-msg">Loading…</p>
        )}
        {eligible && eligible.length === 0 && (
          <div className="mail-discuss-empty">
            <p>
              <strong>No agent can read {account}</strong>
            </p>
            <p className="meta small">
              Grant an agent this account in Settings → Gmail, with write access
              to let it send replies.
            </p>
          </div>
        )}
        {agent && shown.length === 0 && (
          <div className="mail-discuss-empty">
            <AgentAvatar agent={agent} size={36} />
            <p className="meta small">
              Ask {agent.name} about this email.{" "}
              {current?.access === "write"
                ? "It can draft or send replies when you ask."
                : ""}
            </p>
            <div className="mail-discuss-starters">
              {STARTERS.map((s) => (
                <button
                  key={s}
                  className="ghost small"
                  onClick={() => void starter(s)}
                >
                  {s}
                </button>
              ))}
            </div>
          </div>
        )}
        <div className="thread">
          {shown.map((m, i) => {
            const prev = shown[i - 1];
            const newDay =
              !prev ||
              new Date(prev.created_at).toDateString() !==
                new Date(m.created_at).toDateString();
            const cont =
              !newDay &&
              !!prev &&
              prev.author_kind === m.author_kind &&
              prev.author_name === m.author_name;
            return (
              <Fragment key={m.id}>
                {newDay && (
                  <div className="day meta">
                    {dayLabel(m.created_at)} {clock(m.created_at)}
                  </div>
                )}
                <MessageView
                  message={m}
                  tool={tools[m.id]}
                  agent={
                    m.agent_id
                      ? agents.find((a) => a.id === m.agent_id)
                      : undefined
                  }
                  cont={cont}
                  onOpenFile={() => {}}
                  onOpenMail={onOpenMail}
                />
              </Fragment>
            );
          })}
        </div>
      </div>
      {error && <p className="error small mail-msg">{error}</p>}
      {agent && (
        <div className="composer-wrap">
          <Composer
            agents={[agent]}
            onSend={(body, interrupt) => send(body, interrupt)}
            busy={busy}
            canAttach={false}
            dm
            roomName={agent.name}
          />
        </div>
      )}
    </aside>
  );
}

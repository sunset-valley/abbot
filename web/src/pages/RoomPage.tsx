import { Fragment, useCallback, useEffect, useRef, useState } from "react";
import { api, errorMessage, type Agent, type Message } from "../api";
import { Composer } from "../components/Composer";
import { FilePreview } from "../components/FilePreview";
import { MessageView } from "../components/MessageView";
import { RoomFiles } from "../components/RoomFiles";
import { RoomContext } from "../components/RoomContext";
import { RoomMembers } from "../components/RoomMembers";
import { RoomMemory } from "../components/RoomMemory";
import { RoomBrief, RoomNotes } from "../components/RoomNotes";
import { RoomTasks } from "../components/RoomTasks";
import { RoomRoutines } from "../components/RoomRoutines";
import { useData } from "../data";
import { subscribe } from "../events";
import { promptDialog } from "../components/Dialog";
import { AgentAvatar, agentColor, bubbleColor } from "../components/Avatar";
import { Icon } from "../components/Icon";
import { clock, dayLabel } from "../time";

const PAGE = 100;
const PANEL_KEY = "bot.room.panel";

type Tab = "agents" | "work" | "context" | "memory" | "files";
const TABS: { key: Tab; label: string }[] = [
  { key: "agents", label: "Agents" },
  { key: "work", label: "Work" },
  { key: "context", label: "Context" },
  { key: "memory", label: "Memory" },
  { key: "files", label: "Files" },
];

/** The panel starts open on wide screens unless the owner closed it. */
function readPanel(): boolean {
  try {
    const saved = localStorage.getItem(PANEL_KEY);
    if (saved !== null) return saved === "1" && window.innerWidth > 960;
  } catch {
    // Fall through to the default.
  }
  return window.innerWidth > 1200;
}

export function RoomPage({ roomId }: { roomId: string }) {
  const { rooms, setRooms, agents, computers, loaded } = useData();
  const room = rooms.find((r) => r.id === roomId);
  const [messages, setMessages] = useState<Message[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [members, setMembers] = useState<Agent[]>([]);
  const [tools, setTools] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const [preview, setPreview] = useState<string | null>(() =>
    new URLSearchParams(window.location.search).get("file"),
  );
  const [panelOpen, setPanelOpen] = useState(readPanel);
  const [tab, setTab] = useState<Tab>("agents");
  const [menu, setMenu] = useState(false);
  const menuRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!menu) return;
    const close = (e: MouseEvent) => {
      if (!menuRef.current?.contains(e.target as Node)) setMenu(false);
    };
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, [menu]);
  const listRef = useRef<HTMLDivElement>(null);
  const stickToBottom = useRef(true);

  const load = useCallback(async () => {
    try {
      const [msgs, agents] = await Promise.all([
        api.messages(roomId),
        api.roomAgents(roomId),
      ]);
      setMessages(msgs);
      setHasMore(msgs.length === PAGE);
      setMembers(agents);
    } catch (err) {
      setError(errorMessage(err));
    }
  }, [roomId]);

  useEffect(() => {
    void load();
    return subscribe((e) => {
      switch (e.type) {
        case "ready":
          void load();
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

  // Follow new output until the reader scrolls up; scrolling back to the
  // bottom resumes following. Content growing under an automatic scroll must
  // not count as the reader leaving the bottom.
  const lastAutoTop = useRef(0);
  useEffect(() => {
    const el = listRef.current;
    if (el && stickToBottom.current) {
      el.scrollTop = el.scrollHeight;
      lastAutoTop.current = el.scrollTop;
    }
  }, [messages, tools]);

  async function loadEarlier() {
    const first = messages[0];
    if (!first) return;
    const older = await api.messages(roomId, first.seq);
    setHasMore(older.length === PAGE);
    stickToBottom.current = false;
    setMessages((ms) => [...older, ...ms]);
  }

  async function send(body: string) {
    stickToBottom.current = true;
    const m = await api.postMessage(roomId, body);
    setMessages((ms) => (ms.some((x) => x.id === m.id) ? ms : [...ms, m]));
  }

  async function rename() {
    setMenu(false);
    if (!room) return;
    const name = (await promptDialog("Room name", room.name))?.trim();
    if (!name || name === room.name) return;
    const updated = await api.updateRoom(room.id, { name });
    setRooms((rs) =>
      rs.map((r) => (r.id === updated.id ? { ...r, ...updated } : r)),
    );
  }

  async function toggleArchive() {
    setMenu(false);
    if (!room) return;
    const updated = await api.updateRoom(room.id, { archived: !room.archived });
    setRooms((rs) =>
      rs.map((r) => (r.id === updated.id ? { ...r, ...updated } : r)),
    );
  }

  async function attach(list: FileList) {
    const names = Array.from(list).map((f) => f.name);
    for (const f of Array.from(list)) await api.uploadFile(roomId, f.name, f);
    return `Added ${names.join(", ")} to the room files.`;
  }

  function togglePanel(next = !panelOpen) {
    setPanelOpen(next);
    try {
      localStorage.setItem(PANEL_KEY, next ? "1" : "0");
    } catch {
      // The choice just won't stick.
    }
  }

  if (!room) {
    return (
      <p className="center muted">
        {error || (loaded ? "Room not found." : "Loading…")}
      </p>
    );
  }
  const dm = room.kind === "dm";
  const dmAgent = dm
    ? (agents.find((a) => a.id === room.agent_id) ?? members[0])
    : undefined;
  const dmComputer =
    dmAgent && computers.find((c) => c.id === dmAgent.computer_id);
  const agentOf = (id?: string) =>
    id
      ? (agents.find((a) => a.id === id) ?? members.find((a) => a.id === id))
      : undefined;
  // In a DM the send button takes the agent's color.
  const tint = dmAgent ? bubbleColor(agentColor(dmAgent)) : undefined;
  const tintStyle = tint
    ? ({
        "--send": tint,
        "--send-fg": "#fff",
      } as React.CSSProperties)
    : undefined;

  return (
    <div className="room">
      <div className="room-body">
        <div className="conversation" style={tintStyle}>
          <header className="room-head">
            <span className="head-left" />
            <div className="title-wrap" ref={menuRef}>
              <button
                className="title-pill glass"
                onClick={() => setMenu((v) => !v)}
                aria-haspopup="menu"
                aria-expanded={menu}
              >
                {dmAgent ? (
                  <AgentAvatar agent={dmAgent} size={28} />
                ) : (
                  <span className="avatar room-icon">
                    <Icon name={room.archived ? "archive" : "hash"} />
                  </span>
                )}
                <span
                  className="trunc"
                  title={!dm && room.brief ? room.brief : undefined}
                >
                  {room.name}
                </span>
                <span className="meta">
                  {dm
                    ? dmComputer
                      ? `${dmAgent?.provider} · ${dmComputer.name}`
                      : dmAgent?.provider
                    : room.archived
                      ? "archived"
                      : `${members.length} agent${members.length === 1 ? "" : "s"}`}
                </span>
                <Icon name="chevronDown" size={14} className="muted" />
              </button>
              {menu && (
                <div className="menu" role="menu">
                  <button
                    role="menuitem"
                    onClick={() => {
                      setMenu(false);
                      togglePanel(true);
                    }}
                  >
                    <Icon name="panelRight" />
                    {dm
                      ? "Agent, routines, context and files"
                      : "Agents, work, context and files"}
                  </button>
                  {!dm && (
                    <>
                      <button role="menuitem" onClick={() => void rename()}>
                        <Icon name="pencil" />
                        Rename
                      </button>
                      <button
                        role="menuitem"
                        onClick={() => void toggleArchive()}
                      >
                        <Icon name="archive" />
                        {room.archived ? "Unarchive" : "Archive"}
                      </button>
                    </>
                  )}
                </div>
              )}
            </div>
            <div className="head-right">
              <button
                className="round-btn glass"
                onClick={() => togglePanel()}
                aria-pressed={panelOpen}
                aria-label={
                  panelOpen ? "Hide the room panel" : "Show the room panel"
                }
                title={panelOpen ? "Hide panel" : "Show panel"}
              >
                <Icon name="panelRight" />
              </button>
            </div>
          </header>
          <div
            className="messages scroll"
            ref={listRef}
            onScroll={(e) => {
              const el = e.currentTarget;
              if (el.scrollHeight - el.scrollTop - el.clientHeight < 40) {
                stickToBottom.current = true;
              } else if (el.scrollTop < lastAutoTop.current - 4) {
                stickToBottom.current = false;
              }
            }}
          >
            <div className="thread">
              {hasMore && (
                <button
                  className="ghost small load-earlier"
                  onClick={() => void loadEarlier()}
                >
                  Load earlier messages
                </button>
              )}
              {messages.length === 0 && (
                <div className="empty" style={{ margin: "18vh auto 0" }}>
                  {dmAgent ? (
                    <AgentAvatar agent={dmAgent} size={44} />
                  ) : (
                    <span className="empty-icon">
                      <Icon name="hash" size={20} />
                    </span>
                  )}
                  <h2>
                    {dm ? `Start with ${room.name}` : `Welcome to ${room.name}`}
                  </h2>
                  <p className="muted">
                    {dm
                      ? "Every message here gets a reply."
                      : members.length
                        ? "Write @name to ask an agent."
                        : "Add agents from the panel, then write @name to ask one."}
                  </p>
                </div>
              )}
              {messages.map((m, i) => {
                const prev = messages[i - 1];
                const newDay =
                  !prev ||
                  new Date(prev.created_at).toDateString() !==
                    new Date(m.created_at).toDateString();
                const cont =
                  !newDay &&
                  !!prev &&
                  prev.author_kind === m.author_kind &&
                  prev.author_name === m.author_name &&
                  new Date(m.created_at).getTime() -
                    new Date(prev.created_at).getTime() <
                    5 * 60_000;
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
                      agent={agentOf(m.agent_id)}
                      cont={cont}
                      onOpenFile={setPreview}
                    />
                  </Fragment>
                );
              })}
            </div>
          </div>
          {error && (
            <p className="error center" style={{ margin: 8 }}>
              {error}
            </p>
          )}
          <div className="composer-wrap">
            {room.archived ? (
              <p className="composer-archived">
                This room is archived.{" "}
                <button className="link" onClick={() => void toggleArchive()}>
                  Unarchive
                </button>{" "}
                to post.
              </p>
            ) : (
              <Composer
                agents={members}
                onSend={send}
                onAttach={attach}
                dm={dm}
                roomName={room.name}
              />
            )}
          </div>
        </div>
        {panelOpen && (
          <aside className="side-panel" aria-label="Room panel">
            <div className="panel-head">
              <div className="seg" role="tablist">
                {TABS.map((t) => (
                  <button
                    key={t.key}
                    role="tab"
                    aria-selected={tab === t.key}
                    onClick={() => setTab(t.key)}
                  >
                    {t.key === "agents" && dm ? "Agent" : t.label}
                  </button>
                ))}
              </div>
              <button
                className="icon-btn"
                onClick={() => togglePanel(false)}
                aria-label="Close panel"
              >
                <Icon name="x" />
              </button>
            </div>
            <div className="panel-body scroll" role="tabpanel">
              {tab === "agents" && (
                <RoomMembers
                  roomId={roomId}
                  members={members}
                  onChange={setMembers}
                  fixed={dm}
                  working={
                    new Set(
                      messages
                        .filter((m) => m.status === "streaming" && m.agent_id)
                        .map((m) => m.agent_id!),
                    )
                  }
                />
              )}
              {tab === "work" && (
                <>
                  {!dm && <RoomBrief room={room} />}
                  {!dm && <RoomTasks roomId={roomId} members={members} />}
                  {!dm && <RoomNotes room={room} />}
                  <RoomRoutines roomId={roomId} />
                </>
              )}
              {tab === "context" && (
                <RoomContext roomId={roomId} members={members} />
              )}
              {tab === "memory" && <RoomMemory roomId={roomId} />}
              {tab === "files" && (
                <RoomFiles roomId={roomId} onOpen={setPreview} />
              )}
            </div>
          </aside>
        )}
      </div>
      {preview && (
        <FilePreview
          roomId={roomId}
          path={preview}
          onClose={() => setPreview(null)}
        />
      )}
    </div>
  );
}

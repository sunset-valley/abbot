import { useEffect, useRef, useState } from "react";
import { api, errorMessage, type Room, type RoomPreview } from "../api";
import { useData } from "../data";
import { navigate, type Route } from "../router";
import { plainLine, shortTime } from "../time";
import { AgentAvatar } from "./Avatar";
import { Icon } from "./Icon";

const COLLAPSED_KEY = "bot.sidebar.collapsed";

function readCollapsed(): boolean {
  try {
    return localStorage.getItem(COLLAPSED_KEY) === "1";
  } catch {
    return false;
  }
}

const NARROW = "(max-width: 720px)";

function useNarrow(): boolean {
  const [narrow, setNarrow] = useState(
    () =>
      typeof window.matchMedia === "function" &&
      window.matchMedia(NARROW).matches,
  );
  useEffect(() => {
    if (typeof window.matchMedia !== "function") return;
    const mq = window.matchMedia(NARROW);
    const on = () => setNarrow(mq.matches);
    mq.addEventListener("change", on);
    return () => mq.removeEventListener("change", on);
  }, []);
  return narrow;
}

function lastActive(r: Room): string {
  return r.last_message?.created_at ?? r.created_at;
}

/** The preview line under a conversation: who said what last. */
function previewText(p: RoomPreview, dm: boolean): string {
  if (p.status === "failed") return "Reply failed";
  if (p.status === "streaming") return "Writing…";
  const text = plainLine(p.body);
  if (dm && p.author_kind !== "owner") return text;
  const who = p.author_kind === "owner" ? "You" : p.author_name;
  return `${who}: ${text}`;
}

export function Sidebar({
  route,
  onSignedOut,
  onSearch,
}: {
  route: Route;
  onSignedOut: () => void;
  onSearch: () => void;
}) {
  const { rooms, setRooms, agents, computers } = useData();
  const [collapsedPref, setCollapsed] = useState(readCollapsed);
  // On a phone the sidebar is a drawer and never collapses to a rail.
  const narrow = useNarrow();
  const collapsed = collapsedPref && !narrow;
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState("");
  const [error, setError] = useState("");
  const [showArchived, setShowArchived] = useState(false);
  const [open, setOpen] = useState({ agents: true, rooms: true });
  const [ownerMenu, setOwnerMenu] = useState(false);

  useEffect(() => {
    try {
      localStorage.setItem(COLLAPSED_KEY, collapsedPref ? "1" : "0");
    } catch {
      // Private windows may refuse storage; the choice just won't stick.
    }
  }, [collapsedPref]);

  async function createRoom(e: React.FormEvent) {
    e.preventDefault();
    if (!name.trim()) {
      setError("Enter a room name.");
      return;
    }
    try {
      const room = await api.createRoom(name.trim());
      setRooms((rs) => [room, ...rs]);
      setName("");
      setCreating(false);
      navigate(`/rooms/${room.id}`);
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  const byRecent = (a: Room, b: Room) =>
    lastActive(b).localeCompare(lastActive(a));
  const roomsOnly = rooms.filter((r) => r.kind !== "dm").sort(byRecent);
  // System agents (the librarian) take no direct messages.
  const chatAgents = agents.filter((a) => !a.system);
  const visible = roomsOnly.filter((r) => showArchived || !r.archived);
  const archivedCount = roomsOnly.filter((r) => r.archived).length;
  const dmOf = (agentId: string) =>
    rooms.find((r) => r.kind === "dm" && r.agent_id === agentId);
  const computerOf = (computerId: string) =>
    computers.find((c) => c.id === computerId);
  const isActive = (roomId?: string) =>
    !!roomId && route.name === "room" && route.id === roomId;
  // Agents with recent messages first, then the rest by name.
  const sortedAgents = [...chatAgents].sort((a, b) => {
    const ta = dmOf(a.id)?.last_message?.created_at ?? "";
    const tb = dmOf(b.id)?.last_message?.created_at ?? "";
    return tb.localeCompare(ta) || a.name.localeCompare(b.name);
  });

  // A DM is opened (created on the server) the first time it is clicked.
  async function openDM(agentId: string) {
    const known = dmOf(agentId);
    if (known) {
      navigate(`/rooms/${known.id}`);
      return;
    }
    try {
      const room = await api.agentDM(agentId);
      setRooms((rs) => (rs.some((r) => r.id === room.id) ? rs : [room, ...rs]));
      navigate(`/rooms/${room.id}`);
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <nav
      className={`sidebar${collapsed ? " collapsed" : ""}`}
      aria-label="Conversations"
    >
      <div className="side-top">
        <span className="brand">
          <img className="brand-mark" src="/logo.svg" alt="" />
          <span className="brand-name">Bot</span>
        </span>
        <button
          className="icon-btn"
          onClick={onSearch}
          aria-label="Search"
          title="Search (⌘K)"
        >
          <Icon name="search" />
        </button>
        <button
          className="icon-btn collapse-btn"
          onClick={() => setCollapsed((v) => !v)}
          aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
          title={collapsed ? "Expand sidebar" : "Collapse sidebar"}
        >
          <Icon name="panelLeft" />
        </button>
        <button
          className="icon-btn new-room-btn"
          onClick={() => {
            setCreating((v) => !v);
            setError("");
          }}
          aria-label="New room"
          aria-expanded={creating}
          title="New room"
        >
          <Icon name="plus" />
        </button>
      </div>
      {creating && !collapsed && (
        <form onSubmit={createRoom} className="side-new">
          <input
            autoFocus
            placeholder="Room name"
            aria-label="Room name"
            value={name}
            onChange={(e) => {
              setName(e.target.value);
              setError("");
            }}
            onKeyDown={(e) => {
              if (e.key === "Escape") setCreating(false);
            }}
          />
          <button type="submit" className="primary">
            Create
          </button>
        </form>
      )}
      {error && (
        <p className="error small" style={{ margin: "0 10px" }}>
          {error}
        </p>
      )}

      <div className="side-scroll scroll">
        {chatAgents.length > 0 && (
          <>
            <button
              className="side-group"
              aria-expanded={open.agents}
              onClick={() => setOpen((o) => ({ ...o, agents: !o.agents }))}
            >
              Agents
              <Icon name="chevronDown" size={14} />
            </button>
            {(open.agents || collapsed) && (
              <ul className="conv-list">
                {sortedAgents.map((a) => {
                  const dm = dmOf(a.id);
                  const c = computerOf(a.computer_id);
                  const online = c?.online ?? false;
                  const last = dm?.last_message;
                  return (
                    <li key={a.id}>
                      <a
                        href={dm ? `/rooms/${dm.id}` : "#"}
                        className={`conv${isActive(dm?.id) ? " active" : ""}${online ? "" : " offline"}`}
                        title={collapsed ? a.name : undefined}
                        aria-label={collapsed ? a.name : undefined}
                        onClick={(e) => {
                          e.preventDefault();
                          void openDM(a.id);
                        }}
                      >
                        <AgentAvatar
                          agent={a}
                          size={36}
                          online={online}
                          dim={!online}
                        />
                        <span className="conv-text">
                          <span className="conv-line">
                            <span className="conv-name trunc">{a.name}</span>
                            {last && (
                              <span className="meta">
                                {shortTime(last.created_at)}
                              </span>
                            )}
                          </span>
                          <span
                            className={`conv-preview trunc${last?.status === "failed" ? " failed" : ""}`}
                            style={{ display: "block" }}
                          >
                            {!online
                              ? `Offline · ${c?.name ?? "no computer"}`
                              : last
                                ? previewText(last, true)
                                : `${a.provider} · ${c?.name ?? ""}`}
                          </span>
                        </span>
                      </a>
                    </li>
                  );
                })}
              </ul>
            )}
          </>
        )}

        <button
          className="side-group"
          aria-expanded={open.rooms}
          onClick={() => setOpen((o) => ({ ...o, rooms: !o.rooms }))}
        >
          Rooms
          <Icon name="chevronDown" size={14} />
        </button>
        {(open.rooms || collapsed) && (
          <ul className="conv-list">
            {visible.length === 0 && !collapsed && (
              <li className="conv-preview" style={{ padding: "4px 10px" }}>
                No rooms yet. Press + to create one.
              </li>
            )}
            {visible.map((r) => {
              const last = r.last_message;
              return (
                <li key={r.id}>
                  <a
                    href={`/rooms/${r.id}`}
                    className={`conv${isActive(r.id) ? " active" : ""}`}
                    title={collapsed ? r.name : undefined}
                    aria-label={collapsed ? r.name : undefined}
                    onClick={(e) => {
                      e.preventDefault();
                      navigate(`/rooms/${r.id}`);
                    }}
                  >
                    <span
                      className="avatar room-icon"
                      style={{ width: 36, height: 36 }}
                    >
                      <Icon name={r.archived ? "archive" : "hash"} />
                    </span>
                    <span className="conv-text">
                      <span className="conv-line">
                        <span className="conv-name trunc">{r.name}</span>
                        {last && (
                          <span className="meta">
                            {shortTime(last.created_at)}
                          </span>
                        )}
                      </span>
                      <span
                        className={`conv-preview trunc${last?.status === "failed" ? " failed" : ""}`}
                        style={{ display: "block" }}
                      >
                        {r.archived
                          ? "Archived"
                          : last
                            ? previewText(last, false)
                            : "No messages yet"}
                      </span>
                    </span>
                  </a>
                </li>
              );
            })}
          </ul>
        )}
        {archivedCount > 0 && (
          <button
            className="side-more"
            onClick={() => setShowArchived((v) => !v)}
          >
            {showArchived ? "Hide archived" : `Archived · ${archivedCount}`}
          </button>
        )}
      </div>

      <div className="side-foot">
        <OwnerMenu
          open={ownerMenu}
          setOpen={setOwnerMenu}
          onSignOut={() => {
            void api.logout().then(onSignedOut);
          }}
        />
        <span style={{ flex: 1 }} />
        <a
          href="/mail"
          className="icon-btn"
          style={{
            display: "inline-flex",
            alignItems: "center",
            justifyContent: "center",
            borderRadius: 8,
            color: route.name === "mail" ? "var(--fg)" : undefined,
          }}
          aria-label="Mail"
          title="Mail"
          onClick={(e) => {
            e.preventDefault();
            navigate("/mail");
          }}
        >
          <Icon name="mail" />
        </a>
        <a
          href="/routines"
          className="icon-btn"
          style={{
            display: "inline-flex",
            alignItems: "center",
            justifyContent: "center",
            borderRadius: 8,
            color: route.name === "routines" ? "var(--fg)" : undefined,
          }}
          aria-label="Routines"
          title="Routines"
          onClick={(e) => {
            e.preventDefault();
            navigate("/routines");
          }}
        >
          <Icon name="clock" />
        </a>
        <a
          href="/apps"
          className="icon-btn"
          style={{
            display: "inline-flex",
            alignItems: "center",
            justifyContent: "center",
            borderRadius: 8,
            color: route.name === "apps" ? "var(--fg)" : undefined,
          }}
          aria-label="Apps"
          title="Apps"
          onClick={(e) => {
            e.preventDefault();
            navigate("/apps");
          }}
        >
          <Icon name="apps" />
        </a>
        <a
          href="/settings"
          className="icon-btn"
          style={{
            display: "inline-flex",
            alignItems: "center",
            justifyContent: "center",
            borderRadius: 8,
            color:
              route.name === "settings" ||
              route.name === "wiki" ||
              route.name === "memory"
                ? "var(--fg)"
                : undefined,
          }}
          aria-label="Settings"
          title="Settings"
          onClick={(e) => {
            e.preventDefault();
            navigate("/settings");
          }}
        >
          <Icon name="settings" />
        </a>
      </div>
    </nav>
  );
}

function OwnerMenu({
  open,
  setOpen,
  onSignOut,
}: {
  open: boolean;
  setOpen: (v: boolean) => void;
  onSignOut: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, [open, setOpen]);
  return (
    <div ref={ref} style={{ position: "relative" }}>
      <button
        className="owner"
        aria-label="Account"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <Icon name="key" size={14} />
      </button>
      {open && (
        <div className="menu" role="menu" style={{ bottom: 40, left: 0 }}>
          <span className="menu-note">Signed in as the owner</span>
          <button role="menuitem" onClick={onSignOut}>
            <Icon name="logout" />
            Sign out
          </button>
        </div>
      )}
    </div>
  );
}

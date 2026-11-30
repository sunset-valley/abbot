import { useState } from "react";
import { api, errorMessage } from "../api";
import { useData } from "../data";
import { navigate, type Route } from "../router";

export function Sidebar({
  route,
  onSignedOut,
}: {
  route: Route;
  onSignedOut: () => void;
}) {
  const { rooms, setRooms, agents, computers } = useData();
  const [name, setName] = useState("");
  const [error, setError] = useState("");
  const [showArchived, setShowArchived] = useState(false);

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
      navigate(`/rooms/${room.id}`);
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  const roomsOnly = rooms.filter((r) => r.kind !== "dm");
  // System agents (the librarian) take no direct messages.
  const chatAgents = agents.filter((a) => !a.system);
  const visible = roomsOnly.filter((r) => showArchived || !r.archived);
  const archivedCount = roomsOnly.filter((r) => r.archived).length;
  const dmOf = (agentId: string) =>
    rooms.find((r) => r.kind === "dm" && r.agent_id === agentId);
  const online = (computerId: string) =>
    computers.find((c) => c.id === computerId)?.online ?? false;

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
    <nav className="sidebar">
      <div className="brand">Bot</div>
      <form onSubmit={createRoom} className="new-room">
        <input
          placeholder="New room"
          value={name}
          onChange={(e) => {
            setName(e.target.value);
            setError("");
          }}
        />
        <button type="submit" aria-label="Create room">
          +
        </button>
      </form>
      {error && <p className="error small">{error}</p>}
      {chatAgents.length > 0 && (
        <>
          <h4 className="sidebar-heading">Direct messages</h4>
          <ul className="room-list dm-list">
            {chatAgents.map((a) => {
              const dm = dmOf(a.id);
              const active =
                !!dm && route.name === "room" && route.id === dm.id;
              return (
                <li key={a.id}>
                  <a
                    href={dm ? `/rooms/${dm.id}` : "#"}
                    className={active ? "active" : ""}
                    onClick={(e) => {
                      e.preventDefault();
                      void openDM(a.id);
                    }}
                  >
                    <span
                      className={`presence ${online(a.computer_id) ? "online" : "offline"}`}
                      title={online(a.computer_id) ? "Online" : "Offline"}
                    />
                    {a.avatar && <span className="avatar">{a.avatar}</span>}
                    {a.name}
                  </a>
                </li>
              );
            })}
          </ul>
          <h4 className="sidebar-heading">Rooms</h4>
        </>
      )}
      <ul className="room-list">
        {visible.map((r) => (
          <li key={r.id}>
            <a
              href={`/rooms/${r.id}`}
              className={
                route.name === "room" && route.id === r.id ? "active" : ""
              }
              onClick={(e) => {
                e.preventDefault();
                navigate(`/rooms/${r.id}`);
              }}
            >
              {r.name}
              {r.archived && <span className="muted"> (archived)</span>}
            </a>
          </li>
        ))}
      </ul>
      {archivedCount > 0 && (
        <button
          className="link small"
          onClick={() => setShowArchived((v) => !v)}
        >
          {showArchived ? "Hide archived" : `Show archived (${archivedCount})`}
        </button>
      )}
      <form
        className="sidebar-search"
        onSubmit={(e) => {
          e.preventDefault();
          const q = new FormData(e.currentTarget).get("q")?.toString().trim();
          if (q) navigate(`/search?q=${encodeURIComponent(q)}`);
        }}
      >
        <input
          name="q"
          type="search"
          placeholder="Search messages and files"
          aria-label="Search messages and files"
          defaultValue={route.name === "search" ? route.q : ""}
          key={route.name === "search" ? route.q : ""}
        />
      </form>
      <div className="sidebar-foot">
        <a
          href="/wiki"
          className={route.name === "wiki" ? "active" : ""}
          onClick={(e) => {
            e.preventDefault();
            navigate("/wiki");
          }}
        >
          Wiki
        </a>
        <a
          href="/routines"
          className={route.name === "routines" ? "active" : ""}
          onClick={(e) => {
            e.preventDefault();
            navigate("/routines");
          }}
        >
          Routines
        </a>
        <a
          href="/settings"
          className={route.name === "settings" ? "active" : ""}
          onClick={(e) => {
            e.preventDefault();
            navigate("/settings");
          }}
        >
          Settings
        </a>
        <button
          className="link"
          onClick={() => {
            void api.logout().then(onSignedOut);
          }}
        >
          Sign out
        </button>
      </div>
    </nav>
  );
}

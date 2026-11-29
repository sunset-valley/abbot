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
  const { rooms, setRooms } = useData();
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

  const visible = rooms.filter((r) => showArchived || !r.archived);
  const archivedCount = rooms.filter((r) => r.archived).length;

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

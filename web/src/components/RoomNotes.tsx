import { useCallback, useEffect, useState } from "react";
import { api, errorMessage, type Note, type Room } from "../api";
import { useData } from "../data";
import { subscribe } from "../events";
import { confirmDialog } from "./Dialog";

/** The room's brief (the owner's) and notes (the owner's and agents'). */
export function RoomNotes({ room }: { room: Room }) {
  const { setRooms } = useData();
  const [notes, setNotes] = useState<Note[]>([]);
  const [brief, setBrief] = useState<string | null>(null);
  const [draft, setDraft] = useState("");
  const [editing, setEditing] = useState<{ id: string; body: string } | null>(
    null,
  );
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      setNotes(await api.notes(room.id));
    } catch (err) {
      setError(errorMessage(err));
    }
  }, [room.id]);

  useEffect(() => {
    void load();
    return subscribe((e) => {
      if (e.type === "ready") void load();
      if (e.type === "notes.changed" && e.data.room_id === room.id) void load();
    });
  }, [room.id, load]);

  async function run(f: () => Promise<unknown>) {
    setError("");
    try {
      await f();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  const saveBrief = () =>
    run(async () => {
      const updated = await api.updateRoom(room.id, { brief: brief ?? "" });
      setRooms((rs) => rs.map((r) => (r.id === updated.id ? updated : r)));
      setBrief(null);
    });

  const add = () =>
    run(async () => {
      if (!draft.trim()) return;
      await api.addNote(room.id, draft);
      setDraft("");
      await load();
    });

  const saveEdit = () =>
    run(async () => {
      if (!editing) return;
      await api.editNote(room.id, editing.id, editing.body);
      setEditing(null);
      await load();
    });

  const remove = (n: Note) =>
    run(async () => {
      if (!(await confirmDialog("Delete this note?", { danger: true }))) return;
      await api.deleteNote(room.id, n.id);
      await load();
    });

  return (
    <section className="room-notes">
      <div className="section-head">
        <h3>Brief</h3>
        {brief === null && (
          <button className="link small" onClick={() => setBrief(room.brief)}>
            {room.brief ? "Edit" : "Write"}
          </button>
        )}
      </div>
      {brief === null ? (
        <p className={`small brief ${room.brief ? "" : "muted"}`}>
          {room.brief ||
            "The room's goal and ground rules. Every agent here is given it."}
        </p>
      ) : (
        <div className="note-form">
          <textarea
            value={brief}
            onChange={(e) => setBrief(e.target.value)}
            rows={4}
            maxLength={4000}
            aria-label="Room brief"
          />
          <div className="actions">
            <button onClick={() => void saveBrief()}>Save</button>
            <button className="link small" onClick={() => setBrief(null)}>
              Cancel
            </button>
          </div>
        </div>
      )}

      <h3>Notes</h3>
      {notes.length === 0 && (
        <p className="muted small">
          Decisions and findings worth keeping. Agents add them with their
          room_note tool.
        </p>
      )}
      <ul className="note-list">
        {notes.map((n) => (
          <li key={n.id}>
            {editing?.id === n.id ? (
              <div className="note-form">
                <textarea
                  value={editing.body}
                  onChange={(e) =>
                    setEditing({ id: n.id, body: e.target.value })
                  }
                  rows={3}
                  maxLength={2000}
                  aria-label="Note text"
                />
                <div className="actions">
                  <button onClick={() => void saveEdit()}>Save</button>
                  <button
                    className="link small"
                    onClick={() => setEditing(null)}
                  >
                    Cancel
                  </button>
                </div>
              </div>
            ) : (
              <>
                <p className="small note-body">{n.body}</p>
                <div className="context-row">
                  <span className="muted small">
                    {n.author_kind === "owner" ? "you" : n.author_name} ·{" "}
                    {new Date(n.created_at).toLocaleDateString()}
                  </span>
                  <span>
                    <button
                      className="link small"
                      onClick={() => setEditing({ id: n.id, body: n.body })}
                    >
                      Edit
                    </button>{" "}
                    <button
                      className="link small danger"
                      onClick={() => void remove(n)}
                    >
                      Delete
                    </button>
                  </span>
                </div>
              </>
            )}
          </li>
        ))}
      </ul>
      <div className="note-form">
        <textarea
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          rows={2}
          maxLength={2000}
          placeholder="Add a note"
          aria-label="New note"
        />
        <button
          className="small"
          onClick={() => void add()}
          disabled={!draft.trim()}
        >
          Add note
        </button>
      </div>
      {error && <p className="error small">{error}</p>}
    </section>
  );
}

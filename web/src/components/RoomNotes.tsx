import { useCallback, useEffect, useState } from "react";
import { api, errorMessage, type Note, type Room } from "../api";
import { useData } from "../data";
import { subscribe } from "../events";
import { confirmDialog } from "./Dialog";
import { Icon } from "./Icon";

/** The room's brief: its goal and ground rules, given to every agent. */
export function RoomBrief({ room }: { room: Room }) {
  const { setRooms } = useData();
  const [brief, setBrief] = useState<string | null>(null);
  const [error, setError] = useState("");

  async function save() {
    setError("");
    try {
      const updated = await api.updateRoom(room.id, { brief: brief ?? "" });
      setRooms((rs) => rs.map((r) => (r.id === updated.id ? updated : r)));
      setBrief(null);
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <section className="work-section">
      <div className="section-head">
        <h3>Brief</h3>
        {brief === null && room.brief && (
          <button
            className="link small work-add"
            onClick={() => setBrief(room.brief)}
          >
            <Icon name="pencil" size={13} />
            Edit
          </button>
        )}
      </div>
      {brief !== null ? (
        <div className="work-form">
          <textarea
            value={brief}
            onChange={(e) => setBrief(e.target.value)}
            rows={4}
            maxLength={4000}
            placeholder="What this room is for, and the rules agents here follow"
            aria-label="Room brief"
            autoFocus
          />
          <div className="work-form-actions">
            <button className="link small" onClick={() => setBrief(null)}>
              Cancel
            </button>
            <button className="primary small" onClick={() => void save()}>
              Save
            </button>
          </div>
        </div>
      ) : room.brief ? (
        <p className="work-brief work-text small">{room.brief}</p>
      ) : (
        <button
          className="work-empty work-empty-button small"
          onClick={() => setBrief("")}
        >
          <Icon name="plus" size={14} />
          Write the room's goal and ground rules. Every agent here is given it.
        </button>
      )}
      {error && <p className="error small">{error}</p>}
    </section>
  );
}

const noteDate = (iso: string) =>
  new Date(iso).toLocaleDateString([], { month: "short", day: "numeric" });

/** The room's notes: decisions and findings, the owner's and agents'. */
export function RoomNotes({ room }: { room: Room }) {
  const [notes, setNotes] = useState<Note[]>([]);
  const [draft, setDraft] = useState<string | null>(null);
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

  const add = () =>
    run(async () => {
      if (!draft?.trim()) return;
      await api.addNote(room.id, draft);
      setDraft(null);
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
    <section className="work-section">
      <div className="section-head">
        <h3>
          Notes
          {notes.length > 0 && (
            <span className="work-count">{notes.length}</span>
          )}
        </h3>
        {draft === null && (
          <button className="link small work-add" onClick={() => setDraft("")}>
            <Icon name="plus" size={14} />
            Add note
          </button>
        )}
      </div>
      {notes.length === 0 && draft === null && (
        <p className="muted small work-empty">
          Decisions and findings worth keeping. Agents add them with their
          room_note tool.
        </p>
      )}
      {notes.length > 0 && (
        <ul className="work-list">
          {notes.map((n) => (
            <li key={n.id} className="work-note">
              {editing?.id === n.id ? (
                <div className="work-form">
                  <textarea
                    value={editing.body}
                    onChange={(e) =>
                      setEditing({ id: n.id, body: e.target.value })
                    }
                    rows={3}
                    maxLength={2000}
                    aria-label="Note text"
                    autoFocus
                  />
                  <div className="work-form-actions">
                    <button
                      className="link small"
                      onClick={() => setEditing(null)}
                    >
                      Cancel
                    </button>
                    <button
                      className="primary small"
                      onClick={() => void saveEdit()}
                    >
                      Save
                    </button>
                  </div>
                </div>
              ) : (
                <>
                  <p className="work-text small">{n.body}</p>
                  <div className="work-note-foot">
                    <span className="work-meta">
                      {n.author_kind === "owner" ? "You" : n.author_name} ·{" "}
                      {noteDate(n.created_at)}
                    </span>
                    <span className="work-note-actions">
                      <button
                        className="icon-btn"
                        onClick={() => setEditing({ id: n.id, body: n.body })}
                        aria-label="Edit note"
                        title="Edit"
                      >
                        <Icon name="pencil" size={14} />
                      </button>
                      <button
                        className="icon-btn danger"
                        onClick={() => void remove(n)}
                        aria-label="Delete note"
                        title="Delete"
                      >
                        <Icon name="trash" size={14} />
                      </button>
                    </span>
                  </div>
                </>
              )}
            </li>
          ))}
        </ul>
      )}
      {draft !== null && (
        <div className="work-form">
          <textarea
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void add();
            }}
            rows={3}
            maxLength={2000}
            placeholder="A decision or finding worth keeping"
            aria-label="New note"
            autoFocus
          />
          <div className="work-form-actions">
            <button className="link small" onClick={() => setDraft(null)}>
              Cancel
            </button>
            <button
              className="primary small"
              onClick={() => void add()}
              disabled={!draft.trim()}
            >
              Add note
            </button>
          </div>
        </div>
      )}
      {error && <p className="error small">{error}</p>}
    </section>
  );
}

import { useCallback, useEffect, useState } from "react";
import { api, errorMessage, type RoomMemory as Status } from "../api";
import { subscribe } from "../events";
import { navigate } from "../router";
import { Icon } from "./Icon";

function ago(iso: string): string {
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  return new Date(iso).toLocaleDateString();
}

/** The librarian's work on this conversation, with "Organize now". */
export function RoomMemory({ roomId }: { roomId: string }) {
  const [status, setStatus] = useState<Status | null>(null);
  const [note, setNote] = useState("");

  const load = useCallback(async () => {
    try {
      const next = await api.roomMemory(roomId);
      setStatus((old) =>
        JSON.stringify(old) === JSON.stringify(next) ? old : next,
      );
    } catch (err) {
      setNote(errorMessage(err));
    }
  }, [roomId]);

  useEffect(() => {
    void load();
    let timer = 0;
    const later = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(() => void load(), 600);
    };
    const off = subscribe((e) => {
      if (e.type === "ready" || e.type === "wiki.changed") later();
      if (e.type === "message.updated" && e.data.room_id === roomId) later();
    });
    return () => {
      window.clearTimeout(timer);
      off();
    };
  }, [roomId, load]);

  async function organize() {
    setNote("");
    try {
      await api.ingestRoom(roomId);
      await load();
    } catch (err) {
      setNote(errorMessage(err));
    }
  }

  if (!status)
    return (
      <section className="panel-section room-memory">
        <h3>Memory</h3>
        <p className="row-sub" style={{ margin: 0 }}>
          Loading…
        </p>
      </section>
    );
  const lib = status.librarian;
  const job = status.last_job;
  const when = job ? (job.finished_at ?? job.created_at) : null;
  return (
    <section className="panel-section room-memory">
      <div className="section-head">
        <h3>Memory</h3>
        <a
          href="/wiki"
          className="small"
          onClick={(e) => {
            e.preventDefault();
            navigate("/wiki");
          }}
        >
          Open the wiki
        </a>
      </div>
      {!lib ? (
        <div className="callout">
          <Icon name="book" />
          <p>
            No librarian.{" "}
            <a
              href="/settings/memory"
              onClick={(e) => {
                e.preventDefault();
                navigate("/settings/memory");
              }}
            >
              Choose one in Settings
            </a>{" "}
            to turn conversations into the wiki.
          </p>
        </div>
      ) : (
        <>
          <div className="group">
            <div className="kv">
              <span>Last organized</span>
              <span className="v">
                {status.running ? (
                  "Organizing now…"
                ) : job && when ? (
                  <span title={new Date(when).toLocaleString()}>
                    {ago(when)}
                    {job.status === "complete" &&
                      job.changed.length > 0 &&
                      ` · ${job.changed.length} page${job.changed.length === 1 ? "" : "s"}`}
                  </span>
                ) : (
                  "Not yet"
                )}
              </span>
            </div>
            <div className="kv">
              <span>Not read yet</span>
              <span className="v">
                {status.pending} message{status.pending === 1 ? "" : "s"}
              </span>
            </div>
            <div className="kv">
              <span>Librarian</span>
              <span className="v">
                {lib.name} · {lib.profile.model}
                {lib.profile.effort ? `, ${lib.profile.effort}` : ""}
              </span>
            </div>
          </div>
          {job?.status === "failed" && (
            <p className="error small" style={{ margin: 0 }}>
              The last run failed: {job.error}
            </p>
          )}
          <div className="section-head">
            <span className="meta">
              {!lib.online
                ? "The librarian's computer is offline."
                : status.busy
                  ? "Busy with another conversation."
                  : ""}
            </span>
            <button
              onClick={() => void organize()}
              disabled={
                !lib.online ||
                status.running ||
                status.busy ||
                status.pending === 0
              }
            >
              Organize now
            </button>
          </div>
        </>
      )}
      {note && <p className="error small">{note}</p>}
    </section>
  );
}

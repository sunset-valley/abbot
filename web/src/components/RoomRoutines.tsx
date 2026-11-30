import { useCallback, useEffect, useState } from "react";
import { api, type Routine } from "../api";
import { subscribe } from "../events";
import { navigate } from "../router";
import { inZone, routineSchedule, routinesUrl } from "../pages/RoutinesPage";

/** The conversation's routines, with a link to manage them. */
export function RoomRoutines({ roomId }: { roomId: string }) {
  const [routines, setRoutines] = useState<Routine[]>([]);

  const load = useCallback(() => {
    api.routines(roomId).then(
      (l) => setRoutines(l.routines),
      () => undefined,
    );
  }, [roomId]);

  useEffect(() => {
    load();
    return subscribe((e) => {
      if (
        (e.type === "routines.changed" && e.data.room_id === roomId) ||
        e.type === "ready"
      )
        load();
    });
  }, [roomId, load]);

  const url = routinesUrl(roomId);
  return (
    <section className="room-routines">
      <h3>Routines</h3>
      {routines.length === 0 && (
        <p className="muted small">
          None. Ask an agent (&ldquo;every weekday at 8, …&rdquo;) or add one.
        </p>
      )}
      <ul>
        {routines.map((r) => (
          <li key={r.id} className={r.enabled ? "" : "muted"}>
            <strong className="small">{r.name}</strong>{" "}
            <span className="muted small">
              {routineSchedule(r)}
              {r.enabled
                ? r.next_runs[0] && ` · next ${inZone(r.next_runs[0], r.tz)}`
                : " · paused"}
            </span>
          </li>
        ))}
      </ul>
      <a
        className="link small"
        href={url}
        onClick={(e) => {
          e.preventDefault();
          navigate(url);
        }}
      >
        Manage routines
      </a>
    </section>
  );
}

import { useCallback, useEffect, useState } from "react";
import { api, errorMessage, type Routine } from "../api";
import { subscribe } from "../events";
import { navigate } from "../router";
import { inZone, routineSchedule, routinesUrl } from "../pages/RoutinesPage";
import { Icon } from "./Icon";

/** "in 5 min", "in 3 h", "tomorrow 08:00", or a date: when a run is due. */
export function untilRun(iso: string, tz: string, now = new Date()): string {
  const t = new Date(iso);
  const mins = Math.round((t.getTime() - now.getTime()) / 60000);
  if (mins < 1) return "now";
  if (mins < 60) return `in ${mins} min`;
  if (mins < 12 * 60) return `in ${Math.round(mins / 60)} h`;
  const day = (d: Date) =>
    new Intl.DateTimeFormat("en-CA", { timeZone: tz }).format(d);
  const time = t.toLocaleTimeString([], {
    timeZone: tz,
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  });
  if (day(t) === day(now)) return `today ${time}`;
  if (day(t) === day(new Date(now.getTime() + 864e5)))
    return `tomorrow ${time}`;
  return inZone(iso, tz);
}

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** The conversation's routines, with a link to manage them. */
export function RoomRoutines({ roomId }: { roomId: string }) {
  const [routines, setRoutines] = useState<Routine[]>([]);
  const [error, setError] = useState("");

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

  const toggle = async (r: Routine) => {
    setError("");
    try {
      await api.updateRoutine(r.id, { enabled: !r.enabled });
      load();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  const url = routinesUrl(roomId);
  const open = (e: React.MouseEvent) => {
    e.preventDefault();
    navigate(url);
  };
  const active = routines.filter((r) => r.enabled).length;

  return (
    <section className="work-section">
      <div className="section-head">
        <h3>
          Routines
          {routines.length > 0 && (
            <span className="work-count">
              {active < routines.length
                ? `${active} of ${routines.length} active`
                : `${active} active`}
            </span>
          )}
        </h3>
        <a className="small work-add" href={url} onClick={open}>
          {routines.length === 0 && <Icon name="plus" size={14} />}
          {routines.length === 0 ? "New routine" : "Manage"}
        </a>
      </div>
      {routines.length === 0 ? (
        <p className="muted small work-empty">
          Agents run routines on a schedule here. Ask one: &ldquo;every weekday
          at 8, check … and tell me what changed&rdquo;, or &ldquo;remind me in
          10 minutes&rdquo;.
        </p>
      ) : (
        <ul className="routine-cards">
          {routines.map((r) => {
            const next = r.enabled ? r.next_runs[0] : undefined;
            const failed = !r.enabled && r.failures >= 3;
            // A one-off turns itself off once its time has passed.
            const done =
              (r.enabled && !next) ||
              (!!r.at && !r.enabled && !failed && new Date(r.at) <= new Date());
            return (
              <li
                key={r.id}
                className={`routine-card${r.enabled ? "" : " paused"}`}
              >
                <span className="routine-icon" aria-hidden>
                  <Icon name={r.at ? "clock" : "refresh"} size={14} />
                </span>
                <div className="routine-main">
                  <a className="routine-name" href={url} onClick={open}>
                    {r.name}
                  </a>
                  <span className="muted small">
                    {capitalize(routineSchedule(r))}
                  </span>
                  <span className="routine-next small">
                    {next ? (
                      <>
                        Next <strong>{untilRun(next, r.tz)}</strong>
                      </>
                    ) : failed ? (
                      <span className="badge warn">
                        Paused after {r.failures} failed runs
                      </span>
                    ) : done ? (
                      <span className="badge">Done</span>
                    ) : (
                      <span className="badge">Paused</span>
                    )}
                  </span>
                </div>
                {!done && (
                  <button
                    className="link small routine-toggle"
                    onClick={() => void toggle(r)}
                  >
                    {r.enabled ? "Pause" : "Resume"}
                  </button>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {error && <p className="error small">{error}</p>}
    </section>
  );
}

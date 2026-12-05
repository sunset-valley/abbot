import { useState } from "react";
import { api, errorMessage, type Routine } from "../api";
import { useRoomRoutines } from "../useRoomRoutines";
import { navigate } from "../router";
import { routineSchedule, routinesUrl } from "../pages/RoutinesPage";
import { groupRoutines, routineState, untilRun } from "../routineSchedule";
import { Icon } from "./Icon";

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** The conversation's routines, with a link to manage them. */
export function RoomRoutines({ roomId }: { roomId: string }) {
  const { routines, reload: load } = useRoomRoutines(roomId);
  const [error, setError] = useState("");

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
  const { current, finished } = groupRoutines(routines);
  const active = current.filter((r) => r.enabled).length;

  const card = (r: Routine) => {
    const next = r.enabled ? r.next_runs[0] : undefined;
    const state = routineState(r);
    const failed = state === "failed";
    const done = state === "done";
    return (
      <li key={r.id} className={`routine-card${r.enabled ? "" : " paused"}`}>
        <span className="routine-icon" aria-hidden>
          <Icon name={r.at ? "clock" : "refresh"} size={14} />
        </span>
        <div className="routine-main">
          <a className="routine-name" href={url} onClick={open}>
            {r.name}
          </a>
          <span className="muted small">{capitalize(routineSchedule(r))}</span>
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
  };

  return (
    <section className="work-section">
      <div className="section-head">
        <h3>
          Routines
          {current.length > 0 && (
            <span className="work-count">
              {active < current.length
                ? `${active} of ${current.length} active`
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
        <>
          {current.length > 0 && (
            <ul className="routine-cards">{current.map(card)}</ul>
          )}
          {finished.length > 0 && (
            <details className="routines-finished" open={current.length === 0}>
              <summary>
                <Icon name="chevronRight" size={13} className="token-caret" />
                Finished · {finished.length}
              </summary>
              <ul className="routine-cards">{finished.map(card)}</ul>
            </details>
          )}
        </>
      )}
      {error && <p className="error small">{error}</p>}
    </section>
  );
}

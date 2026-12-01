import { useCallback, useEffect, useMemo, useState } from "react";
import {
  api,
  errorMessage,
  type Agent,
  type Room,
  type Routine,
  type RoutineInput,
  type RoutineList,
  type RoutineRun,
  type RoutineUsage,
} from "../api";
import { confirmDialog } from "../components/Dialog";
import { useData } from "../data";
import { subscribe } from "../events";
import { navigate } from "../router";
import {
  DAYS,
  defaultSchedule,
  describeSchedule,
  fromSchedule,
  toSchedule,
  type Preset,
  type ScheduleForm,
} from "../routineSchedule";

export const routinesUrl = (roomId?: string) =>
  roomId ? `/routines?room=${encodeURIComponent(roomId)}` : "/routines";

const timeZones = (): string[] => {
  try {
    return (
      Intl as unknown as { supportedValuesOf(k: string): string[] }
    ).supportedValuesOf("timeZone");
  } catch {
    return [];
  }
};

const browserZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone;

/** Formats a time in a zone, such as "Mon 1 Dec 08:00". */
export function inZone(iso: string, tz: string) {
  try {
    return new Date(iso).toLocaleString([], {
      timeZone: tz,
      weekday: "short",
      day: "numeric",
      month: "short",
      hour: "2-digit",
      minute: "2-digit",
    });
  } catch {
    return new Date(iso).toLocaleString();
  }
}

/** A one-off's time as "YYYY-MM-DD HH:MM" in its zone. */
function localAt(iso: string | undefined, tz: string) {
  if (!iso) return undefined;
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone: tz,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  }).formatToParts(new Date(iso));
  const get = (t: string) => parts.find((p) => p.type === t)?.value ?? "";
  return `${get("year")}-${get("month")}-${get("day")} ${get("hour")}:${get("minute")}`;
}

export function routineSchedule(r: Routine) {
  return describeSchedule(r.cron, localAt(r.at, r.tz));
}

function conversationName(room: Room | undefined) {
  if (!room) return "unknown conversation";
  return room.kind === "dm" ? `DM with ${room.name}` : room.name;
}

function tokens(u: RoutineUsage) {
  return (u.input_tokens + u.output_tokens).toLocaleString();
}

function runsSummary(u: RoutineUsage) {
  const parts = Object.entries(u.runs)
    .filter(([, n]) => n)
    .map(([s, n]) => `${n} ${s}`);
  return parts.length ? parts.join(", ") : "no runs";
}

/** Every routine, or one conversation's, with usage and the daily budget. */
export function RoutinesPage({ roomId }: { roomId: string }) {
  const { rooms, agents } = useData();
  const [list, setList] = useState<RoutineList | null>(null);
  const [editing, setEditing] = useState<Routine | "new" | null>(null);
  const [history, setHistory] = useState<string | null>(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      setList(await api.routines(roomId || undefined));
    } catch (err) {
      setError(errorMessage(err));
    }
  }, [roomId]);

  useEffect(() => {
    void load();
    return subscribe((e) => {
      if (e.type === "routines.changed" || e.type === "ready") void load();
    });
  }, [load]);

  const room = rooms.find((r) => r.id === roomId);
  const agentName = (id: string) =>
    agents.find((a) => a.id === id)?.name ?? "a deleted agent";

  async function act(f: () => Promise<unknown>) {
    setError("");
    try {
      await f();
      await load();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <div className="routines-page">
      <header className="page-head">
        <h2>Routines{room && ` · ${conversationName(room)}`}</h2>
        <button onClick={() => setEditing("new")}>New routine</button>
      </header>
      <p className="muted small">
        A routine wakes one agent in one conversation on a schedule. Each run is
        a fresh session that sees only the routine&apos;s prompt and the state
        its last run saved; a run with nothing new folds into one line.
        {roomId && (
          <>
            {" "}
            <a
              href={routinesUrl()}
              className="link"
              onClick={(e) => {
                e.preventDefault();
                navigate(routinesUrl());
              }}
            >
              Show all routines
            </a>
          </>
        )}
      </p>
      {list && (
        <p className="small">
          Today: {list.today.toLocaleString()} tokens
          {list.settings.budget > 0
            ? ` of the ${list.settings.budget.toLocaleString()} daily budget`
            : " (no daily budget)"}{" "}
          · times in {list.settings.timezone} unless a routine says otherwise ·{" "}
          <a
            href="/settings"
            className="link"
            onClick={(e) => {
              e.preventDefault();
              navigate("/settings");
            }}
          >
            change in Settings
          </a>
        </p>
      )}
      {error && <p className="error">{error}</p>}
      {editing && (
        <RoutineForm
          routine={editing === "new" ? null : editing}
          roomId={roomId}
          defaultTz={list?.settings.timezone ?? "UTC"}
          onDone={() => {
            setEditing(null);
            void load();
          }}
        />
      )}
      {list && list.routines.length === 0 && !editing && (
        <p className="muted">
          No routines yet. Create one here, or ask an agent: &ldquo;every
          weekday at 8, check … and tell me what changed&rdquo;.
        </p>
      )}
      <ul className="routine-list">
        {list?.routines.map((r) => (
          <li
            key={r.id}
            className={`card routine ${r.enabled ? "" : "paused"}`}
          >
            <div className="routine-head">
              <strong>{r.name}</strong>
              <span className="muted small">
                {agentName(r.agent_id)} in{" "}
                {conversationName(rooms.find((x) => x.id === r.room_id))} ·{" "}
                {routineSchedule(r)} ({r.tz}){r.browser && " · browser"}
                {r.connections && " · connections"}
                {r.remember && " · remembered"}
                {r.created_by !== "owner" &&
                  ` · created by ${agentName(r.created_by)}`}
              </span>
            </div>
            <p className="small">
              {r.enabled
                ? r.next_runs.length > 0
                  ? `Next: ${r.next_runs.map((t) => inZone(t, r.tz)).join(" · ")}`
                  : "No more runs."
                : r.failures >= 3
                  ? `Paused after ${r.failures} failed runs.`
                  : "Paused."}
            </p>
            <p className="muted small">
              7 days: {runsSummary(r.week)}, {tokens(r.week)} tokens · 30 days:{" "}
              {runsSummary(r.month)}, {tokens(r.month)} tokens
            </p>
            <div className="actions">
              <button
                className="link small"
                onClick={() => void act(() => api.runRoutine(r.id))}
              >
                Run now
              </button>
              <button
                className="link small"
                onClick={() =>
                  void act(() =>
                    api.updateRoutine(r.id, { enabled: !r.enabled }),
                  )
                }
              >
                {r.enabled ? "Pause" : "Resume"}
              </button>
              <button className="link small" onClick={() => setEditing(r)}>
                Edit
              </button>
              <button
                className="link small"
                onClick={() => setHistory(history === r.id ? null : r.id)}
              >
                {history === r.id ? "Hide runs" : "Runs"}
              </button>
              <button
                className="link small danger"
                onClick={() =>
                  void (async () => {
                    if (
                      await confirmDialog(
                        `Delete the routine ${r.name} and its run history?`,
                      )
                    )
                      await act(() => api.deleteRoutine(r.id));
                  })()
                }
              >
                Delete
              </button>
            </div>
            {history === r.id && <RunHistory routine={r} />}
          </li>
        ))}
      </ul>
    </div>
  );
}

function RunHistory({ routine }: { routine: Routine }) {
  const [runs, setRuns] = useState<RoutineRun[] | null>(null);
  useEffect(() => {
    const load = () =>
      api.routineRuns(routine.id).then(setRuns, () => setRuns([]));
    void load();
    return subscribe((e) => {
      if (e.type === "routines.changed") void load();
    });
  }, [routine.id]);
  if (!runs) return <p className="muted small">Loading…</p>;
  if (runs.length === 0) return <p className="muted small">No runs yet.</p>;
  return (
    <table className="runs small">
      <thead>
        <tr>
          <th>Scheduled</th>
          <th>Status</th>
          <th>Tokens in / out</th>
        </tr>
      </thead>
      <tbody>
        {runs.map((run) => (
          <tr key={run.id} className={`run-${run.status}`}>
            <td>{inZone(run.scheduled_at, routine.tz)}</td>
            <td title={run.error}>
              {run.status}
              {run.error && <span className="muted"> · {run.error}</span>}
            </td>
            <td>
              {run.input_tokens.toLocaleString()} /{" "}
              {run.output_tokens.toLocaleString()}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

const PRESETS: [Preset, string][] = [
  ["daily", "Every day at"],
  ["weekdays", "Weekdays at"],
  ["weekly", "Every week on"],
  ["hours", "Every N hours"],
  ["once", "Once at"],
  ["custom", "Cron expression"],
];

function RoutineForm({
  routine,
  roomId,
  defaultTz,
  onDone,
}: {
  routine: Routine | null;
  roomId: string;
  defaultTz: string;
  onDone: () => void;
}) {
  const { rooms, agents, refresh } = useData();
  // Rooms by ID; every agent's DM as "dm:<agent>", opened on save if it
  // does not exist yet.
  const open = rooms.filter((r) => !r.archived && r.kind === "room");
  const chatAgents = agents.filter((a) => !a.system);
  const initial = rooms.find((r) => r.id === (routine?.room_id ?? roomId));
  const [conv, setConv] = useState(
    initial?.kind === "dm" && initial.agent_id
      ? `dm:${initial.agent_id}`
      : (initial?.id ?? ""),
  );
  const [members, setMembers] = useState<Agent[]>([]);
  const [agentId, setAgentId] = useState(routine?.agent_id ?? "");
  const [name, setName] = useState(routine?.name ?? "");
  const [prompt, setPrompt] = useState(routine?.prompt ?? "");
  const [tz, setTz] = useState(routine?.tz ?? defaultTz);
  const [sched, setSched] = useState<ScheduleForm>(
    routine
      ? fromSchedule(routine.cron, localAt(routine.at, routine.tz))
      : defaultSchedule,
  );
  const [browser, setBrowser] = useState(routine?.browser ?? false);
  const [connections, setConnections] = useState(routine?.connections ?? false);
  const [remember, setRemember] = useState(routine?.remember ?? false);
  const [missedOnce, setMissedOnce] = useState(routine?.missed === "once");
  const [state, setState] = useState(routine?.state ?? "");
  const [preview, setPreview] = useState<string[]>([]);
  const [previewError, setPreviewError] = useState("");
  const [error, setError] = useState("");
  const zones = useMemo(timeZones, []);

  useEffect(() => {
    if (!conv) {
      setMembers([]);
      return;
    }
    if (conv.startsWith("dm:")) {
      const a = agents.find((x) => x.id === conv.slice(3));
      setMembers(a ? [a] : []);
      setAgentId(a?.id ?? "");
      return;
    }
    api.roomAgents(conv).then(
      (as) => {
        setMembers(as);
        setAgentId((cur) =>
          as.some((a) => a.id === cur) ? cur : (as[0]?.id ?? ""),
        );
      },
      () => setMembers([]),
    );
  }, [conv, agents]);

  const { cron, at } = toSchedule(sched);
  useEffect(() => {
    const t = window.setTimeout(() => {
      api.previewRoutine({ cron, at, tz }).then(
        (r) => {
          setPreview(r.next_runs);
          setPreviewError("");
        },
        (err: unknown) => {
          setPreview([]);
          setPreviewError(errorMessage(err));
        },
      );
    }, 300);
    return () => window.clearTimeout(t);
  }, [cron, at, tz]);

  async function save() {
    setError("");
    const input: RoutineInput = {
      name,
      prompt,
      cron,
      at,
      tz,
      browser,
      connections,
      remember,
      missed: missedOnce ? "once" : "skip",
    };
    try {
      if (routine) {
        await api.updateRoutine(routine.id, { ...input, state });
      } else {
        const roomIdToUse = conv.startsWith("dm:")
          ? (await api.agentDM(conv.slice(3))).id
          : conv;
        await api.createRoutine({
          ...input,
          room_id: roomIdToUse,
          agent_id: agentId,
        });
        if (conv.startsWith("dm:")) await refresh(); // the DM may be new
      }
      onDone();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  const set = (p: Partial<ScheduleForm>) => setSched((s) => ({ ...s, ...p }));
  return (
    <form
      className="group routine-form"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <h3>{routine ? `Edit ${routine.name}` : "New routine"}</h3>
      {!routine && (
        <div className="row">
          <label>
            Conversation
            <select value={conv} onChange={(e) => setConv(e.target.value)}>
              <option value="">Choose…</option>
              {chatAgents.length > 0 && (
                <optgroup label="Direct messages">
                  {chatAgents.map((a) => (
                    <option key={a.id} value={`dm:${a.id}`}>
                      DM with {a.name}
                    </option>
                  ))}
                </optgroup>
              )}
              {open.length > 0 && (
                <optgroup label="Rooms">
                  {open.map((r) => (
                    <option key={r.id} value={r.id}>
                      {r.name}
                    </option>
                  ))}
                </optgroup>
              )}
            </select>
          </label>
          <label>
            Agent
            <select
              value={agentId}
              onChange={(e) => setAgentId(e.target.value)}
              disabled={members.length === 0}
            >
              {members.length === 0 && <option value="">No agents</option>}
              {members.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name}
                </option>
              ))}
            </select>
          </label>
        </div>
      )}
      <label>
        Name
        <input
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="Morning brief"
          maxLength={80}
        />
      </label>
      <label>
        Prompt
        <textarea
          value={prompt}
          onChange={(e) => setPrompt(e.target.value)}
          rows={4}
          maxLength={4000}
          placeholder="Check example.com/changelog and tell me what changed since last time."
        />
      </label>
      <div className="row">
        <label>
          Schedule
          <select
            value={sched.preset}
            onChange={(e) => set({ preset: e.target.value as Preset })}
          >
            {PRESETS.map(([p, label]) => (
              <option key={p} value={p}>
                {label}
              </option>
            ))}
          </select>
        </label>
        {sched.preset === "weekly" && (
          <label>
            Day
            <select
              value={sched.day}
              onChange={(e) => set({ day: Number(e.target.value) })}
            >
              {DAYS.map((d, i) => (
                <option key={d} value={i}>
                  {d}
                </option>
              ))}
            </select>
          </label>
        )}
        {["daily", "weekdays", "weekly"].includes(sched.preset) && (
          <label>
            Time
            <input
              type="time"
              value={sched.time}
              onChange={(e) => set({ time: e.target.value })}
            />
          </label>
        )}
        {sched.preset === "hours" && (
          <label>
            Hours
            <input
              type="number"
              min={1}
              max={23}
              value={sched.hours}
              onChange={(e) => set({ hours: Number(e.target.value) })}
            />
          </label>
        )}
        {sched.preset === "once" && (
          <label>
            When
            <input
              type="datetime-local"
              value={sched.at}
              onChange={(e) => set({ at: e.target.value })}
            />
          </label>
        )}
        {sched.preset === "custom" && (
          <label>
            Cron
            <input
              value={sched.cron}
              onChange={(e) => set({ cron: e.target.value })}
              placeholder="minute hour day month weekday"
            />
          </label>
        )}
        <label>
          Time zone
          <input
            value={tz}
            onChange={(e) => setTz(e.target.value)}
            list="routine-zones"
          />
          <datalist id="routine-zones">
            {zones.map((z) => (
              <option key={z} value={z} />
            ))}
          </datalist>
        </label>
      </div>
      <p className={`small ${previewError ? "error" : "muted"}`}>
        {previewError ||
          (preview.length > 0
            ? `Next runs: ${preview.map((t) => inZone(t, tz)).join(" · ")}`
            : "")}
      </p>
      <label className="check">
        <input
          type="checkbox"
          checked={browser}
          onChange={(e) => setBrowser(e.target.checked)}
        />
        Browser: give runs the browser tools (costs tokens on every model call;
        only when the job needs a web page)
      </label>
      <label className="check">
        <input
          type="checkbox"
          checked={connections}
          onChange={(e) => setConnections(e.target.checked)}
        />
        Connections: give runs the Gmail and Calendar tools the agent is allowed
        (costs tokens on every model call; only when the job uses mail or the
        calendar, such as a daily recap or tomorrow&apos;s agenda)
      </label>
      <label className="check">
        <input
          type="checkbox"
          checked={remember}
          onChange={(e) => setRemember(e.target.checked)}
        />
        Remember: let the librarian file the reports in the wiki
      </label>
      <label className="check">
        <input
          type="checkbox"
          checked={missedOnce}
          onChange={(e) => setMissedOnce(e.target.checked)}
        />
        If the computer was offline, run once when it is back (within 12 hours)
      </label>
      {routine && (
        <label>
          State (what the last run saved for the next one)
          <textarea
            value={state}
            onChange={(e) => setState(e.target.value)}
            rows={3}
            maxLength={2000}
          />
        </label>
      )}
      {error && <p className="error">{error}</p>}
      <div className="actions">
        <button type="submit" disabled={!routine && (!conv || !agentId)}>
          {routine ? "Save" : "Create"}
        </button>
        <button type="button" className="link" onClick={onDone}>
          Cancel
        </button>
      </div>
    </form>
  );
}

export { browserZone };

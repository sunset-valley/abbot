import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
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
import { Icon } from "../components/Icon";
import { useData } from "../data";
import { subscribe } from "../events";
import { navigate } from "../router";
import {
  DAYS,
  defaultSchedule,
  describeSchedule,
  fromSchedule,
  inZone,
  routineState,
  toSchedule,
  untilRun,
  type Preset,
  type ScheduleForm,
} from "../routineSchedule";

export { inZone };

export const routinesUrl = (roomId?: string) =>
  roomId ? `/routines?room=${encodeURIComponent(roomId)}` : "/routines";

/** The settings form below the list, which the summary links to. */
export const ROUTINE_SETTINGS_ID = "routine-settings";

const timeZones = (): string[] => {
  try {
    return (
      Intl as unknown as { supportedValuesOf(k: string): string[] }
    ).supportedValuesOf("timeZone");
  } catch {
    return [];
  }
};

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

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** "in 23 min" or "now" while the run is close, otherwise its day. */
function soonLabel(iso: string, tz: string, day: string) {
  const rel = untilRun(iso, tz);
  return rel === "now" || rel.startsWith("in ") ? rel : day;
}

/** "Today" / "Tomorrow" / "Wed 2 Dec", and "21:30", in the routine's zone. */
function dayAndTime(iso: string, tz: string, now = new Date()) {
  const t = new Date(iso);
  const key = (d: Date) =>
    new Intl.DateTimeFormat("en-CA", { timeZone: tz }).format(d);
  const time = t.toLocaleTimeString([], {
    timeZone: tz,
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  });
  const k = key(t);
  const day =
    k === key(now)
      ? "Today"
      : k === key(new Date(now.getTime() + 864e5))
        ? "Tomorrow"
        : k === key(new Date(now.getTime() - 864e5))
          ? "Yesterday"
          : t.toLocaleDateString([], {
              timeZone: tz,
              weekday: "short",
              day: "numeric",
              month: "short",
            });
  return { day, time };
}

const compact = new Intl.NumberFormat("en", {
  notation: "compact",
  maximumFractionDigits: 1,
});

function tokenCount(u: RoutineUsage) {
  return u.input_tokens + u.output_tokens;
}

function runCount(u: RoutineUsage) {
  return Object.values(u.runs).reduce((a, n) => a + (n ?? 0), 0);
}

/** "Secretary" for the agent's own DM, otherwise "Secretary in Room". */
function whereLine(
  r: Routine,
  room: Room | undefined,
  agentName: (id: string) => string,
) {
  const agent = agentName(r.agent_id);
  if (!room) return `${agent} · unknown conversation`;
  if (room.kind === "dm")
    return room.agent_id === r.agent_id ? agent : `${agent} in DM`;
  return `${agent} in ${room.name}`;
}

function goSettings(e: React.MouseEvent) {
  e.preventDefault();
  document
    .getElementById(ROUTINE_SETTINGS_ID)
    ?.scrollIntoView({ behavior: "smooth", block: "start" });
}

/** Every routine, or one conversation's, with usage and the daily budget. */
export function RoutinesPage({ roomId }: { roomId: string }) {
  const { rooms, agents } = useData();
  const [list, setList] = useState<RoutineList | null>(null);
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState<string | null>(null);
  const [open, setOpen] = useState<string | null>(null);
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

  const routines = list?.routines ?? [];
  const running = routines
    .filter((r) => routineState(r) === "scheduled")
    .sort((a, b) => Date.parse(a.next_runs[0]) - Date.parse(b.next_runs[0]));
  const idle = routines.filter((r) => routineState(r) !== "scheduled");
  const defaultTz = list?.settings.timezone ?? "UTC";

  const row = (r: Routine) => (
    <RoutineRow
      key={r.id}
      routine={r}
      where={whereLine(
        r,
        rooms.find((x) => x.id === r.room_id),
        agentName,
      )}
      creator={r.created_by !== "owner" ? agentName(r.created_by) : ""}
      defaultTz={defaultTz}
      open={open === r.id}
      editing={editing === r.id}
      onToggle={() => {
        if (editing === r.id) return; // keep unsaved edits; Cancel closes
        setOpen(open === r.id ? null : r.id);
        setEditing(null);
      }}
      onEdit={() => {
        setOpen(r.id);
        setEditing(r.id);
        setCreating(false);
      }}
      onDoneEditing={() => {
        setEditing(null);
        void load();
      }}
      onAct={act}
    />
  );

  return (
    <div className="routines-page">
      <div className="page-head">
        <div>
          <h1>
            Routines
            {room &&
              ` · ${room.kind === "dm" ? `DM with ${room.name}` : room.name}`}
          </h1>
          <p>
            A routine wakes one agent in one conversation on a schedule. Each
            run starts fresh with only the prompt and what its last run saved.
            {roomId && (
              <>
                {" "}
                <a
                  href={routinesUrl()}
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
        </div>
        {!creating && (
          <button
            onClick={() => {
              setCreating(true);
              setEditing(null);
            }}
          >
            <Icon name="plus" size={14} />
            New routine
          </button>
        )}
      </div>

      {list && <Summary list={list} running={running} />}
      {error && <p className="error">{error}</p>}

      {creating && (
        <RoutineForm
          key="new"
          routine={null}
          roomId={roomId}
          defaultTz={defaultTz}
          onDone={() => {
            setCreating(false);
            void load();
          }}
        />
      )}

      {list && routines.length === 0 && !creating && (
        <div className="routine-empty">
          <span className="routine-glyph" aria-hidden>
            <Icon name="clock" size={18} />
          </span>
          <p>
            <strong>No routines yet</strong>
            <span>
              Create one here, or ask an agent: &ldquo;every weekday at 8, check
              … and tell me what changed&rdquo;.
            </span>
          </p>
        </div>
      )}

      {running.length > 0 && (
        <section className="routine-group">
          <h3>
            Scheduled <span className="routine-count">{running.length}</span>
          </h3>
          <ul className="routine-rows">{running.map(row)}</ul>
        </section>
      )}
      {idle.length > 0 && (
        <section className="routine-group">
          <h3>
            Paused and finished{" "}
            <span className="routine-count">{idle.length}</span>
          </h3>
          <ul className="routine-rows">{idle.map(row)}</ul>
        </section>
      )}
    </div>
  );
}

/** Today's tokens against the budget, how many routines run, and what is next. */
function Summary({ list, running }: { list: RoutineList; running: Routine[] }) {
  const { today, settings } = list;
  const budget = settings.budget;
  const share = budget > 0 ? Math.min(1, today / budget) : 0;
  const level = share >= 1 ? "over" : share >= 0.8 ? "high" : "";
  const next = running[0];
  return (
    <div className="routine-summary">
      <div className="routine-stats">
        <div className="routine-stat">
          <span className="stat-label">Tokens today</span>
          <span className="stat-value">
            {compact.format(today)}
            <small>
              {budget > 0 ? ` of ${compact.format(budget)}` : " · no budget"}
            </small>
          </span>
          {budget > 0 && (
            <span
              className={`routine-meter ${level}`}
              role="meter"
              aria-label="Daily token budget used"
              aria-valuemin={0}
              aria-valuemax={budget}
              aria-valuenow={today}
            >
              <span style={{ width: `${share * 100}%` }} />
            </span>
          )}
        </div>
        <div className="routine-stat">
          <span className="stat-label">Scheduled</span>
          <span className="stat-value">
            {running.length}
            <small> of {list.routines.length}</small>
          </span>
        </div>
        <div className="routine-stat">
          <span className="stat-label">Next run</span>
          {next ? (
            <>
              <span className="stat-value">
                {untilRun(next.next_runs[0], next.tz)}
              </span>
              <span className="stat-sub" title={next.name}>
                {next.name}
              </span>
            </>
          ) : (
            <span className="stat-value">
              <small>None</small>
            </span>
          )}
        </div>
      </div>
      <p className="routine-summary-foot">
        <Icon name="globe" size={13} />
        Times in {settings.timezone} unless a routine says otherwise
        <a href={`#${ROUTINE_SETTINGS_ID}`} onClick={goSettings}>
          Change
        </a>
      </p>
    </div>
  );
}

function RoutineRow({
  routine: r,
  where,
  creator,
  defaultTz,
  open,
  editing,
  onToggle,
  onEdit,
  onDoneEditing,
  onAct,
}: {
  routine: Routine;
  where: string;
  creator: string;
  defaultTz: string;
  open: boolean;
  editing: boolean;
  onToggle: () => void;
  onEdit: () => void;
  onDoneEditing: () => void;
  onAct: (f: () => Promise<unknown>) => Promise<void>;
}) {
  const state = routineState(r);
  const next = state === "scheduled" ? r.next_runs[0] : undefined;
  const tags = [
    r.browser && { icon: "globe" as const, label: "Browser" },
    r.connections && { icon: "mail" as const, label: "Mail & calendar" },
    r.remember && { icon: "book" as const, label: "Wiki" },
  ].filter((t): t is { icon: "globe" | "mail" | "book"; label: string } =>
    Boolean(t),
  );
  const detailId = `routine-${r.id}`;

  return (
    <li className={`routine-row state-${state}${open ? " open" : ""}`}>
      <button
        className="routine-row-head"
        onClick={onToggle}
        aria-expanded={open}
        aria-controls={detailId}
      >
        <span className="routine-glyph" aria-hidden>
          <Icon name={r.at ? "clock" : "refresh"} size={15} />
        </span>
        <span className="routine-row-text">
          <span className="routine-row-title">{r.name}</span>
          <span className="routine-row-meta">
            {capitalize(routineSchedule(r))}
            {r.tz !== defaultTz && ` (${r.tz})`}
            <span className="sep" aria-hidden>
              ·
            </span>
            {where}
          </span>
          {(tags.length > 0 || creator) && (
            <span className="routine-tags">
              {tags.map((t) => (
                <span key={t.label} className="routine-tag">
                  <Icon name={t.icon} size={12} />
                  {t.label}
                </span>
              ))}
              {creator && (
                <span className="routine-tag">Made by {creator}</span>
              )}
            </span>
          )}
        </span>
        <span className="routine-row-when">
          {next ? (
            <>
              <span className="when-label">Next</span>
              <span className="when-value">{untilRun(next, r.tz)}</span>
            </>
          ) : state === "failed" ? (
            <span className="badge warn">Failed {r.failures}×</span>
          ) : state === "done" ? (
            <span className="badge">
              <Icon name="check" size={12} />
              Done
            </span>
          ) : (
            <span className="badge">Paused</span>
          )}
        </span>
        <Icon name="chevronDown" size={16} className="routine-chevron" />
      </button>

      {open && (
        <div className="routine-detail" id={detailId}>
          {editing ? (
            <RoutineForm
              key={r.id}
              routine={r}
              roomId={r.room_id}
              defaultTz={defaultTz}
              onDone={onDoneEditing}
              inline
            />
          ) : (
            <>
              {state === "failed" && (
                <p className="routine-alert">
                  <Icon name="pause" size={14} />
                  Paused after {r.failures} failed runs in a row. Check the
                  latest error below, then resume.
                </p>
              )}
              <div className="rd-body">
                <div className="rd-main">
                  <section className="rd-section">
                    <span className="detail-label">Prompt</span>
                    <ClampedText text={r.prompt} />
                  </section>
                  {r.state.trim() && (
                    <section className="rd-section">
                      <span className="detail-label">
                        Saved for the next run
                      </span>
                      <ClampedText text={r.state} lines={4} mono />
                    </section>
                  )}
                  <RunHistory routine={r} next={next} />
                </div>
                <aside className="rd-side">
                  <section className="rd-section">
                    <span className="detail-label">Upcoming</span>
                    {r.enabled && r.next_runs.length > 0 ? (
                      <ol className="rd-upcoming">
                        {r.next_runs.map((t, i) => {
                          const { day, time } = dayAndTime(t, r.tz);
                          const prev =
                            i > 0 && dayAndTime(r.next_runs[i - 1], r.tz).day;
                          return (
                            <li key={t} className={i === 0 ? "first" : ""}>
                              <span className="rd-tick" aria-hidden />
                              <span className="rd-time">{time}</span>
                              <span className="rd-day">
                                {i === 0
                                  ? soonLabel(t, r.tz, day)
                                  : day !== prev
                                    ? day
                                    : ""}
                              </span>
                            </li>
                          );
                        })}
                      </ol>
                    ) : (
                      <p className="rd-empty">
                        {state === "done" ? "No more runs." : "Paused."}
                      </p>
                    )}
                  </section>
                  <section className="rd-section">
                    <span className="detail-label">Usage</span>
                    {runCount(r.month) === 0 ? (
                      <p className="rd-empty">No runs in the last 30 days.</p>
                    ) : (
                      <table className="rd-usage">
                        <thead>
                          <tr>
                            <th />
                            <th>Runs</th>
                            <th>Tokens</th>
                          </tr>
                        </thead>
                        <tbody>
                          {(
                            [
                              ["7 days", r.week],
                              ["30 days", r.month],
                            ] as const
                          ).map(([label, u]) => (
                            <tr key={label}>
                              <th>{label}</th>
                              <td>
                                {runCount(u)}
                                {(u.runs.failed ?? 0) > 0 && (
                                  <span className="danger">
                                    {" "}
                                    · {u.runs.failed} failed
                                  </span>
                                )}
                              </td>
                              <td>{compact.format(tokenCount(u))}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    )}
                  </section>
                </aside>
              </div>
              <div className="routine-actions">
                <button
                  className={r.enabled ? "primary" : undefined}
                  onClick={() => void onAct(() => api.runRoutine(r.id))}
                >
                  <Icon name="play" size={14} />
                  Run now
                </button>
                {state !== "done" || r.enabled ? (
                  <button
                    className={r.enabled ? undefined : "primary"}
                    onClick={() =>
                      void onAct(() =>
                        api.updateRoutine(r.id, { enabled: !r.enabled }),
                      )
                    }
                  >
                    <Icon name={r.enabled ? "pause" : "play"} size={14} />
                    {r.enabled ? "Pause" : "Resume"}
                  </button>
                ) : null}
                <button onClick={onEdit}>
                  <Icon name="pencil" size={14} />
                  Edit
                </button>
                <span className="spacer" />
                <button
                  className="ghost danger"
                  onClick={() =>
                    void (async () => {
                      if (
                        await confirmDialog(
                          `Delete the routine ${r.name} and its run history?`,
                          { danger: true },
                        )
                      )
                        await onAct(() => api.deleteRoutine(r.id));
                    })()
                  }
                >
                  <Icon name="trash" size={14} />
                  Delete
                </button>
              </div>
            </>
          )}
        </div>
      )}
    </li>
  );
}

function RunHistory({
  routine,
  next,
}: {
  routine: Routine;
  next: string | undefined;
}) {
  const [runs, setRuns] = useState<RoutineRun[] | null>(null);
  useEffect(() => {
    const load = () =>
      api.routineRuns(routine.id).then(setRuns, () => setRuns([]));
    void load();
    return subscribe((e) => {
      if (e.type === "routines.changed") void load();
    });
  }, [routine.id]);
  return (
    <section className="rd-section">
      <span className="detail-label">Recent runs</span>
      {!runs ? (
        <p className="rd-empty">Loading…</p>
      ) : runs.length === 0 ? (
        <p className="rd-empty">
          No runs yet
          {next ? ` · the first one is ${untilRun(next, routine.tz)}` : "."}
        </p>
      ) : (
        <ul className="routine-runs">
          {runs.slice(0, 10).map((run) => {
            const { day, time } = dayAndTime(run.scheduled_at, routine.tz);
            return (
              <li key={run.id} className={`run-${run.status}`}>
                <span className="run-dot" aria-hidden />
                <span className="run-time">
                  {day} {time}
                </span>
                <span className="run-status">{capitalize(run.status)}</span>
                <span className="run-tokens">
                  {compact.format(run.input_tokens + run.output_tokens)}
                </span>
                {run.error && <span className="run-error">{run.error}</span>}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

/** Long text cut to a few lines, with a toggle when it overflows. */
function ClampedText({
  text,
  lines = 6,
  mono = false,
}: {
  text: string;
  lines?: number;
  mono?: boolean;
}) {
  const ref = useRef<HTMLParagraphElement>(null);
  const [full, setFull] = useState(false);
  const [overflows, setOverflows] = useState(false);
  useLayoutEffect(() => {
    const el = ref.current;
    if (el && !full) setOverflows(el.scrollHeight > el.clientHeight + 1);
  }, [text, full]);
  return (
    <div
      className={`rd-text${full ? " full" : ""}${overflows ? " clamped" : ""}`}
    >
      <p
        ref={ref}
        className={mono ? "mono" : undefined}
        style={{ WebkitLineClamp: full ? "unset" : lines }}
      >
        {text}
      </p>
      {(overflows || full) && (
        <button className="link small" onClick={() => setFull(!full)}>
          {full ? "Show less" : "Show all"}
          <Icon name="chevronDown" size={13} className="rd-more" />
        </button>
      )}
    </div>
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
  inline = false,
}: {
  routine: Routine | null;
  roomId: string;
  defaultTz: string;
  onDone: () => void;
  /** Inside an expanded row rather than a card of its own. */
  inline?: boolean;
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
      className={`routine-form${inline ? " inline" : ""}`}
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      {!inline && (
        <div className="routine-form-head">
          <h2>New routine</h2>
          <button
            type="button"
            className="icon-btn"
            aria-label="Cancel"
            onClick={onDone}
          >
            <Icon name="x" />
          </button>
        </div>
      )}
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
      {(previewError || preview.length > 0) && (
        <p className={`routine-preview${previewError ? " error" : ""}`}>
          <Icon name="clock" size={13} />
          {previewError ||
            `Next: ${preview.map((t) => inZone(t, tz)).join(" · ")}`}
        </p>
      )}
      <div className="routine-options">
        <span className="detail-label">Options</span>
        <div className="group">
          <Option
            title="Browser"
            sub="Browser tools for every run. Costs tokens on each model call, so only when the job needs a web page."
            checked={browser}
            onChange={setBrowser}
          />
          <Option
            title="Mail and calendar"
            sub="The Gmail and Calendar tools the agent is allowed, such as for a daily recap or tomorrow's agenda. Costs tokens on each model call."
            checked={connections}
            onChange={setConnections}
          />
          <Option
            title="Remember"
            sub="Let the librarian file the reports in the wiki."
            checked={remember}
            onChange={setRemember}
          />
          <Option
            title="Catch up after downtime"
            sub="If the computer was offline, run once when it is back (within 12 hours)."
            checked={missedOnce}
            onChange={setMissedOnce}
          />
        </div>
      </div>
      {routine && (
        <label>
          Saved state
          <span className="field-hint">
            What the last run left for the next one
          </span>
          <textarea
            value={state}
            onChange={(e) => setState(e.target.value)}
            rows={3}
            maxLength={2000}
          />
        </label>
      )}
      {error && <p className="error">{error}</p>}
      <div className="routine-form-foot">
        <button type="button" className="ghost" onClick={onDone}>
          Cancel
        </button>
        <button
          type="submit"
          className="primary"
          disabled={!routine && (!conv || !agentId)}
        >
          {routine ? "Save changes" : "Create routine"}
        </button>
      </div>
    </form>
  );
}

function Option({
  title,
  sub,
  checked,
  onChange,
}: {
  title: string;
  sub: string;
  checked: boolean;
  onChange: (v: boolean) => void;
}) {
  return (
    <label className="group-row">
      <span className="row-text">
        <span className="row-title">{title}</span>
        <span className="row-sub">{sub}</span>
      </span>
      <input
        type="checkbox"
        checked={checked}
        onChange={(e) => onChange(e.target.checked)}
      />
    </label>
  );
}

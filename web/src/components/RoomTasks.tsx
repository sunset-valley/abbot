import { useCallback, useEffect, useState } from "react";
import {
  api,
  errorMessage,
  type Agent,
  type Task,
  type TaskPatch,
  type TaskStatus,
} from "../api";
import { subscribe } from "../events";
import { promptDialog } from "./Dialog";
import { Icon } from "./Icon";

const STATUSES: TaskStatus[] = [
  "todo",
  "doing",
  "done",
  "blocked",
  "cancelled",
];

const STATUS_LABEL: Record<TaskStatus, string> = {
  todo: "To do",
  doing: "Doing",
  done: "Done",
  blocked: "Blocked",
  cancelled: "Cancelled",
};

/** Parses "1, 3" into task numbers. */
export function parseDeps(text: string): number[] {
  return [
    ...new Set(
      text
        .split(/[\s,#]+/)
        .filter(Boolean)
        .map(Number)
        .filter((n) => Number.isInteger(n) && n > 0),
    ),
  ];
}

/** The room's task board: work handed from one agent to the next. */
export function RoomTasks({
  roomId,
  members,
}: {
  roomId: string;
  members: Agent[];
}) {
  const [tasks, setTasks] = useState<Task[]>([]);
  const [open, setOpen] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [title, setTitle] = useState("");
  const [detail, setDetail] = useState("");
  const [assignee, setAssignee] = useState("");
  const [deps, setDeps] = useState("");
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      setTasks(await api.tasks(roomId));
    } catch (err) {
      setError(errorMessage(err));
    }
  }, [roomId]);

  useEffect(() => {
    void load();
    return subscribe((e) => {
      if (e.type === "ready") void load();
      if (e.type === "tasks.changed" && e.data.room_id === roomId) void load();
    });
  }, [roomId, load]);

  async function run(f: () => Promise<unknown>) {
    setError("");
    try {
      await f();
      await load();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  const create = () =>
    run(async () => {
      await api.createTask(roomId, {
        title,
        detail,
        assignee_id: assignee || undefined,
        deps: parseDeps(deps),
      });
      setTitle("");
      setDetail("");
      setAssignee("");
      setDeps("");
      setCreating(false);
    });

  const update = (t: Task, patch: TaskPatch) =>
    run(() => api.updateTask(roomId, t.num, patch));

  async function setStatus(t: Task, status: TaskStatus) {
    if (status === "done" && !t.result.trim()) {
      const result = (await promptDialog(`Result of #${t.num}`))?.trim();
      if (!result) return;
      await update(t, { status, result });
      return;
    }
    await update(t, { status });
  }

  const name = (id?: string) => members.find((m) => m.id === id)?.name;
  const openCount = tasks.filter(
    (t) => t.status !== "done" && t.status !== "cancelled",
  ).length;

  return (
    <section className="work-section">
      <div className="section-head">
        <h3>
          Tasks
          {tasks.length > 0 && (
            <span className="work-count">
              {openCount} of {tasks.length} open
            </span>
          )}
        </h3>
        {!creating && (
          <button
            className="link small work-add"
            onClick={() => setCreating(true)}
          >
            <Icon name="plus" size={14} />
            New task
          </button>
        )}
      </div>
      {tasks.length === 0 && !creating && (
        <p className="muted small work-empty">
          Tasks hand work from one agent to the next: a task starts on its own
          once the tasks it depends on are done. Agents create them too.
        </p>
      )}
      {tasks.length > 0 && (
        <ul className="work-list">
          {tasks.map((t) => {
            const expanded = open === t.id;
            return (
              <li key={t.id} className={`work-task status-${t.status}`}>
                <div className="work-task-row">
                  <StatusMark status={t.status} />
                  <button
                    className="work-task-main"
                    onClick={() => setOpen(expanded ? null : t.id)}
                    aria-expanded={expanded}
                  >
                    <span className="work-task-title">
                      <span className="work-num">#{t.num}</span> {t.title}
                    </span>
                    <span className="work-meta">
                      {name(t.assignee_id)
                        ? `@${name(t.assignee_id)}`
                        : "Unassigned"}
                      {t.deps.length > 0 &&
                        ` · after ${t.deps.map((n) => `#${n}`).join(", ")}`}
                    </span>
                  </button>
                  <select
                    className="status-chip"
                    value={t.status}
                    onChange={(e) =>
                      void setStatus(t, e.target.value as TaskStatus)
                    }
                    aria-label={`Status of #${t.num}`}
                  >
                    {STATUSES.map((s) => (
                      <option key={s} value={s}>
                        {STATUS_LABEL[s]}
                      </option>
                    ))}
                  </select>
                </div>
                {t.status === "blocked" && (t.error || name(t.assignee_id)) && (
                  <div className="work-task-error">
                    {t.error && <p className="error small">{t.error}</p>}
                    {/* Back to To do: the board hands it to its agent again. */}
                    {name(t.assignee_id) && (
                      <button
                        className="retry-btn"
                        onClick={() => void update(t, { status: "todo" })}
                        aria-label={`Try #${t.num} again`}
                        title={`Hand #${t.num} back to @${name(t.assignee_id)}`}
                      >
                        <Icon name="refresh" size={12} />
                        Try again
                      </button>
                    )}
                  </div>
                )}
                {expanded && (
                  <div className="work-task-detail small">
                    {t.detail && <p className="work-text">{t.detail}</p>}
                    {t.result && (
                      <div className="work-result">
                        <span className="work-meta">Result</span>
                        <p className="work-text">{t.result}</p>
                      </div>
                    )}
                    <div className="work-task-fields">
                      <label>
                        <span className="work-meta">Assignee</span>
                        <select
                          value={t.assignee_id ?? ""}
                          onChange={(e) =>
                            void update(t, { assignee_id: e.target.value })
                          }
                        >
                          <option value="">Unassigned</option>
                          {members.map((m) => (
                            <option key={m.id} value={m.id}>
                              {m.name}
                            </option>
                          ))}
                        </select>
                      </label>
                      <button
                        className="small"
                        onClick={() =>
                          void promptDialog(
                            `Task #${t.num} waits for (numbers)`,
                            t.deps.join(", "),
                          ).then((v) => {
                            if (v !== null)
                              void update(t, { deps: parseDeps(v) });
                          })
                        }
                      >
                        Dependencies
                      </button>
                    </div>
                    <span className="work-meta">
                      Created by{" "}
                      {t.created_by === "owner" ? "you" : t.created_by}
                    </span>
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {creating && (
        <div className="work-form">
          <input
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            placeholder="Title"
            aria-label="Task title"
            maxLength={200}
            autoFocus
          />
          <textarea
            value={detail}
            onChange={(e) => setDetail(e.target.value)}
            rows={2}
            placeholder="What to do, and what done means"
            aria-label="Task detail"
          />
          <div className="work-form-row">
            <select
              value={assignee}
              onChange={(e) => setAssignee(e.target.value)}
              aria-label="Assignee"
            >
              <option value="">Unassigned</option>
              {members.map((m) => (
                <option key={m.id} value={m.id}>
                  {m.name}
                </option>
              ))}
            </select>
            <input
              value={deps}
              onChange={(e) => setDeps(e.target.value)}
              placeholder="After #, e.g. 1, 2"
              aria-label="Dependencies"
            />
          </div>
          <div className="work-form-actions">
            <button className="link small" onClick={() => setCreating(false)}>
              Cancel
            </button>
            <button
              className="primary small"
              onClick={() => void create()}
              disabled={!title.trim()}
            >
              Add task
            </button>
          </div>
        </div>
      )}
      {error && <p className="error small">{error}</p>}
    </section>
  );
}

/** A task's status as a small mark: ring, half ring, check, alert or cross. */
function StatusMark({ status }: { status: TaskStatus }) {
  return (
    <span className={`status-mark ${status}`} aria-hidden>
      {status === "done" && <Icon name="check" size={11} />}
      {status === "cancelled" && <Icon name="x" size={11} />}
      {status === "blocked" && "!"}
    </span>
  );
}

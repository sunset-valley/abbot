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

const STATUSES: TaskStatus[] = [
  "todo",
  "doing",
  "done",
  "blocked",
  "cancelled",
];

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
    <section className="room-tasks">
      <div className="section-head">
        <h3>
          Tasks
          {tasks.length > 0 && (
            <span className="muted small">
              {" "}
              · {openCount} open of {tasks.length}
            </span>
          )}
        </h3>
        {!creating && (
          <button className="link small" onClick={() => setCreating(true)}>
            New task
          </button>
        )}
      </div>
      {tasks.length === 0 && !creating && (
        <p className="muted small">
          Tasks hand work from one agent to the next: a task starts on its own
          once the tasks it depends on are done. Agents create them too.
        </p>
      )}
      <ul className="task-list">
        {tasks.map((t) => (
          <li key={t.id} className={`task task-${t.status}`}>
            <div className="context-row">
              <button
                className="link task-title"
                onClick={() => setOpen(open === t.id ? null : t.id)}
                aria-expanded={open === t.id}
              >
                #{t.num} {t.title}
              </button>
              <select
                value={t.status}
                onChange={(e) =>
                  void setStatus(t, e.target.value as TaskStatus)
                }
                aria-label={`Status of #${t.num}`}
              >
                {STATUSES.map((s) => (
                  <option key={s} value={s}>
                    {s}
                  </option>
                ))}
              </select>
            </div>
            <span className="muted small">
              {name(t.assignee_id) ? `@${name(t.assignee_id)}` : "unassigned"}
              {t.deps.length > 0 &&
                ` · after ${t.deps.map((n) => `#${n}`).join(", ")}`}
            </span>
            {t.status === "blocked" && t.error && (
              <p className="error small">{t.error}</p>
            )}
            {open === t.id && (
              <div className="task-detail small">
                {t.detail && <p className="note-body">{t.detail}</p>}
                {t.result && (
                  <p className="note-body">
                    <strong>Result:</strong> {t.result}
                  </p>
                )}
                <label>
                  Assignee{" "}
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
                  className="link small"
                  onClick={() =>
                    void promptDialog(
                      `Tasks #${t.num} waits for (numbers)`,
                      t.deps.join(", "),
                    ).then((v) => {
                      if (v !== null) void update(t, { deps: parseDeps(v) });
                    })
                  }
                >
                  Dependencies
                </button>{" "}
                <span className="muted">
                  by {t.created_by === "owner" ? "you" : t.created_by}
                </span>
              </div>
            )}
          </li>
        ))}
      </ul>
      {creating && (
        <div className="note-form">
          <input
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            placeholder="Title"
            aria-label="Task title"
            maxLength={200}
          />
          <textarea
            value={detail}
            onChange={(e) => setDetail(e.target.value)}
            rows={2}
            placeholder="What to do, and what done means"
            aria-label="Task detail"
          />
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
            placeholder="Waits for tasks, e.g. 1, 2"
            aria-label="Dependencies"
          />
          <div className="actions">
            <button onClick={() => void create()} disabled={!title.trim()}>
              Add task
            </button>
            <button className="link small" onClick={() => setCreating(false)}>
              Cancel
            </button>
          </div>
        </div>
      )}
      {error && <p className="error small">{error}</p>}
    </section>
  );
}

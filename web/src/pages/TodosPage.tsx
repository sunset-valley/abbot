import { useState } from "react";
import { errorMessage, type Todo } from "../api";
import { AgentAvatar } from "../components/Avatar";
import { Icon } from "../components/Icon";
import { TodoCheck, closedLine } from "../components/TodoCard";
import { useData } from "../data";
import { navigate } from "../router";
import { shortTime } from "../time";
import { setTodoStatus, useTodos } from "../todos";

/**
 * The owner's to-dos from every agent: open ones first, oldest at the top,
 * then those closed in the last 30 days.
 */
export function TodosPage() {
  const { todos, loaded } = useTodos();
  const [error, setError] = useState("");
  const open = todos
    .filter((t) => t.status === "open")
    .sort((a, b) => a.created_at.localeCompare(b.created_at));
  const closed = todos
    .filter((t) => t.status !== "open")
    .sort((a, b) =>
      (b.closed_at ?? b.updated_at).localeCompare(a.closed_at ?? a.updated_at),
    );

  return (
    <div className="todos-main scroll">
      <div className="todos-page">
        <div className="page-head">
          <div>
            <h1>To-dos</h1>
            <p>
              What your agents noticed only you can do: a reply, a bill, a
              check. Tick one when it's done; an agent that sees it resolved
              closes it too.
            </p>
          </div>
        </div>
        {error && <p className="error">{error}</p>}
        {!loaded ? (
          <p className="muted">Loading…</p>
        ) : open.length === 0 ? (
          <div className="todos-empty">
            <Icon name="checkCircle" size={22} />
            <span>Nothing to do right now.</span>
          </div>
        ) : (
          <ul className="todo-list">
            {open.map((t) => (
              <TodoRow key={t.id} todo={t} onError={setError} />
            ))}
          </ul>
        )}
        {closed.length > 0 && (
          <details className="todos-closed">
            <summary>
              <Icon name="chevronRight" size={13} className="token-caret" />
              Closed in the last 30 days · {closed.length}
            </summary>
            <ul className="todo-list">
              {closed.map((t) => (
                <TodoRow key={t.id} todo={t} onError={setError} />
              ))}
            </ul>
          </details>
        )}
      </div>
    </div>
  );
}

function TodoRow({
  todo: t,
  onError,
}: {
  todo: Todo;
  onError: (msg: string) => void;
}) {
  const { agents, rooms } = useData();
  const agent = agents.find((a) => a.id === t.agent_id);
  const room = rooms.find((r) => r.id === t.room_id);
  const isOpen = t.status === "open";
  return (
    <li className={`todo-row${isOpen ? "" : " closed"}`}>
      <TodoCheck todo={t} onError={onError} />
      <div className="todo-body">
        <span className="todo-title">{t.title}</span>
        {t.detail && <span className="todo-detail">{t.detail}</span>}
        <span className="todo-meta">
          {agent && <AgentAvatar agent={agent} size={16} />}
          {agent?.name ?? "An agent"} · {shortTime(t.created_at)}
          {room && (
            <>
              {" · "}
              <a
                href={`/rooms/${encodeURIComponent(room.id)}`}
                onClick={(e) => {
                  e.preventDefault();
                  navigate(`/rooms/${encodeURIComponent(room.id)}`);
                }}
              >
                Open conversation
              </a>
            </>
          )}
        </span>
        {!isOpen && <span className="todo-meta">{closedLine(t)}</span>}
      </div>
      {isOpen && (
        <button
          className="icon-btn todo-dismiss"
          title="Dismiss: not needed"
          aria-label={`Dismiss “${t.title}”`}
          onClick={() =>
            void setTodoStatus(t.id, "dismissed").catch((err: unknown) =>
              onError(errorMessage(err)),
            )
          }
        >
          <Icon name="x" size={16} />
        </button>
      )}
    </li>
  );
}

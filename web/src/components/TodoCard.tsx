import { useState } from "react";
import { errorMessage, type Todo, type TodoCard as Card } from "../api";
import { setTodoStatus, useTodos } from "../todos";
import { Icon } from "./Icon";

/** The round checkbox of a to-do: ticks it, or reopens a closed one. */
export function TodoCheck({
  todo,
  onError,
}: {
  todo: Pick<Todo, "id" | "status" | "title">;
  onError?: (msg: string) => void;
}) {
  const closed = todo.status !== "open";
  return (
    <button
      className={`todo-check${closed ? " checked" : ""}`}
      role="checkbox"
      aria-checked={closed}
      aria-label={closed ? `Reopen “${todo.title}”` : `Done: “${todo.title}”`}
      title={closed ? "Reopen" : "Mark done"}
      onClick={() =>
        void setTodoStatus(todo.id, closed ? "open" : "done").catch(
          (err: unknown) => onError?.(errorMessage(err)),
        )
      }
    >
      <Icon name={closed ? "checkCircle" : "circle"} size={18} />
    </button>
  );
}

/** Who closed a to-do and why, as one line. */
export function closedLine(t: Todo): string {
  if (t.status === "dismissed") return "Dismissed";
  if (!t.closed_by || t.closed_by === "owner") return "Done";
  return t.note
    ? `Done by ${t.closed_by}: ${t.note}`
    : `Done by ${t.closed_by}`;
}

/**
 * A to-do an agent added, on its reply: a checkbox the owner can tick here
 * or on the To-dos page. Its live status comes from the shared list; one
 * that has dropped off the list (closed long ago) shows as closed.
 */
export function TodoCard({ card }: { card: Card }) {
  const { todos, loaded } = useTodos();
  const [error, setError] = useState("");
  const live = todos.find((t) => t.id === card.todo_id);
  const status: Todo["status"] = live?.status ?? (loaded ? "done" : "open");
  const todo = { id: card.todo_id, title: card.title, status };
  return (
    <div className={`todo-card${status !== "open" ? " closed" : ""}`}>
      <TodoCheck todo={todo} onError={setError} />
      <div className="todo-body">
        <span className="todo-kicker">To-do</span>
        <span className="todo-title">{card.title}</span>
        {card.summary && <span className="todo-detail">{card.summary}</span>}
        {live && live.status !== "open" && (
          <span className="todo-meta">{closedLine(live)}</span>
        )}
        {error && <span className="error small">{error}</span>}
      </div>
    </div>
  );
}

import { useEffect, useSyncExternalStore } from "react";
import { api, type Todo } from "./api";
import { subscribe as subscribeEvents } from "./events";

// The owner's to-dos, shared by the rail's badge, the To-dos page and the
// to-do cards in conversations: fetched once, then kept fresh from server
// events (and refetched on each reconnect).

let todos: Todo[] = [];
let loaded = false;
let started = false;
const listeners = new Set<() => void>();

function emit() {
  for (const l of listeners) l();
}

async function load() {
  try {
    todos = await api.todos();
    loaded = true;
    emit();
  } catch {
    // Kept as it was; the next reconnect tries again.
  }
}

/** Puts a changed to-do in the list, newest first. */
export function upsertTodo(list: Todo[], t: Todo): Todo[] {
  const rest = list.filter((x) => x.id !== t.id);
  return [t, ...rest].sort((a, b) => b.created_at.localeCompare(a.created_at));
}

function start() {
  if (started) return;
  started = true;
  void load();
  subscribeEvents((e) => {
    if (e.type === "ready") void load();
    if (e.type === "todos.changed") {
      todos = upsertTodo(todos, e.data);
      emit();
    }
  });
}

function subscribe(cb: () => void) {
  listeners.add(cb);
  return () => listeners.delete(cb);
}

const snapshot = () => todos;
const loadedSnapshot = () => loaded;

/** The to-do list, and whether it has loaded. */
export function useTodos(): { todos: Todo[]; loaded: boolean } {
  useEffect(start, []);
  const list = useSyncExternalStore(subscribe, snapshot);
  const ready = useSyncExternalStore(subscribe, loadedSnapshot);
  return { todos: list, loaded: ready };
}

/** Ticks, dismisses or reopens a to-do, showing the change at once. */
export async function setTodoStatus(id: string, status: Todo["status"]) {
  const before = todos;
  const cur = todos.find((t) => t.id === id);
  if (cur) {
    todos = upsertTodo(todos, {
      ...cur,
      status,
      closed_by: status === "open" ? "" : "owner",
      note: status === "open" ? "" : cur.note,
    });
    emit();
  }
  try {
    const t = await api.setTodo(id, status);
    todos = upsertTodo(todos, t);
    emit();
  } catch (err) {
    todos = before;
    emit();
    throw err;
  }
}

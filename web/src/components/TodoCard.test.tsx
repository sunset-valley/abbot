import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { Todo } from "../api";
import { parseRoute, sectionOf } from "../router";
import { upsertTodo } from "../todos";
import { TodoCard, closedLine } from "./TodoCard";

const todo = (p: Partial<Todo>): Todo => ({
  id: "todo_1",
  title: "Pay the GCP bill",
  detail: "",
  status: "open",
  note: "",
  closed_by: "",
  created_at: "2026-12-04T08:00:00Z",
  updated_at: "2026-12-04T08:00:00Z",
  ...p,
});

let list: Todo[] = [];
const setStatus = vi.fn((id: string, status: Todo["status"]) => {
  list = list.map((t) => (t.id === id ? { ...t, status } : t));
  return Promise.resolve();
});
vi.mock("../todos", async (orig) => ({
  ...(await orig<typeof import("../todos")>()),
  useTodos: () => ({ todos: list, loaded: true }),
  setTodoStatus: (id: string, s: Todo["status"]) => setStatus(id, s),
}));

afterEach(() => {
  cleanup();
  setStatus.mockClear();
});

const card = {
  id: "card_1",
  kind: "todo" as const,
  todo_id: "todo_1",
  title: "Pay the GCP bill",
  summary: "wollendance-web is about to be suspended",
};

test("a to-do card shows its title and detail and ticks the to-do", () => {
  list = [todo({})];
  render(<TodoCard card={card} />);
  expect(screen.getByText("Pay the GCP bill")).toBeTruthy();
  expect(screen.getByText(card.summary)).toBeTruthy();
  const box = screen.getByRole("checkbox");
  expect(box.getAttribute("aria-checked")).toBe("false");
  fireEvent.click(box);
  expect(setStatus).toHaveBeenCalledWith("todo_1", "done");
});

test("a closed to-do's card says who closed it and reopens on click", () => {
  list = [
    todo({ status: "done", closed_by: "Secretary", note: "Receipt arrived" }),
  ];
  render(<TodoCard card={card} />);
  expect(screen.getByText("Done by Secretary: Receipt arrived")).toBeTruthy();
  const box = screen.getByRole("checkbox");
  expect(box.getAttribute("aria-checked")).toBe("true");
  fireEvent.click(box);
  expect(setStatus).toHaveBeenCalledWith("todo_1", "open");
});

test("a to-do gone from the list shows as closed", () => {
  list = [];
  render(<TodoCard card={card} />);
  expect(screen.getByRole("checkbox").getAttribute("aria-checked")).toBe(
    "true",
  );
});

test("closedLine names the owner's and an agent's close", () => {
  expect(closedLine(todo({ status: "dismissed" }))).toBe("Dismissed");
  expect(closedLine(todo({ status: "done", closed_by: "owner" }))).toBe("Done");
  expect(closedLine(todo({ status: "done", closed_by: "Ada" }))).toBe(
    "Done by Ada",
  );
});

test("upsertTodo replaces a to-do in place and keeps newest first", () => {
  const a = todo({ id: "a", created_at: "2026-12-01T00:00:00Z" });
  const b = todo({ id: "b", created_at: "2026-12-02T00:00:00Z" });
  const out = upsertTodo([b, a], { ...a, status: "done" });
  expect(out.map((t) => t.id)).toEqual(["b", "a"]);
  expect(out[1].status).toBe("done");
});

test("/todos is the To-dos section", () => {
  const r = parseRoute("/todos");
  expect(r).toEqual({ name: "todos" });
  expect(sectionOf(r)).toBe("todos");
});

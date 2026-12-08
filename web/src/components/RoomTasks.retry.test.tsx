import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { api, type Agent, type Task } from "../api";
import { RoomTasks } from "./RoomTasks";

vi.mock("../events", () => ({ subscribe: () => () => {} }));

afterEach(() => vi.restoreAllMocks());

const ada = { id: "ada", name: "Ada" } as Agent;
const task = (over: Partial<Task>): Task =>
  ({
    id: `t${over.num}`,
    title: "Draft the plan",
    detail: "",
    status: "blocked",
    deps: [],
    result: "",
    error: "",
    created_by: "owner",
    ...over,
  }) as Task;

test("a blocked task goes back to its agent with Try again", async () => {
  vi.spyOn(api, "tasks").mockResolvedValue([
    task({ num: 1, assignee_id: "ada", error: "boom" }),
    task({ num: 2 }), // nobody to hand it to
    task({ num: 3, assignee_id: "ada", status: "doing" }),
  ]);
  const update = vi.spyOn(api, "updateTask").mockResolvedValue({} as never);
  render(<RoomTasks roomId="r1" members={[ada]} />);

  fireEvent.click(await screen.findByRole("button", { name: "Try #1 again" }));

  await waitFor(() =>
    expect(update).toHaveBeenCalledWith("r1", 1, { status: "todo" }),
  );
  expect(screen.queryByRole("button", { name: "Try #2 again" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Try #3 again" })).toBeNull();
});

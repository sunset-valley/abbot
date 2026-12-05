import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";
import type { Message, Routine } from "../api";
import { MessageView } from "./MessageView";

afterEach(cleanup);

const reminder = {
  id: "rtn_1",
  name: "Call the clinic",
  cron: "",
  at: "2026-12-04T15:00:00Z",
  tz: "America/Edmonton",
} as Routine;

const reply = (p: Partial<Message> = {}): Message => ({
  seq: 2,
  id: "m2",
  room_id: "room_1",
  author_kind: "agent",
  agent_id: "agt_1",
  author_name: "Secretary",
  body: "⏰ Call Beacon Dermatology today.",
  status: "complete",
  files: [],
  memory: false,
  routine_id: "rtn_1",
  turn_id: "t1",
  created_at: "2026-12-04T15:01:31Z",
  updated_at: "2026-12-04T15:01:56Z",
  ...p,
});

const view = (m: Message, r?: Routine, cont = false) =>
  render(
    <MessageView
      message={m}
      reminder={r}
      cont={cont}
      onOpenFile={() => undefined}
      onOpenMail={() => undefined}
    />,
  );

test("a reminder shows the routine on a card above the reply, with its header and footer", () => {
  const { container } = view(reply(), reminder, true);
  const card = container.querySelector(".reminder-card")!;
  expect(card).toBeTruthy();
  expect(screen.getByText("Call the clinic").getAttribute("href")).toBe(
    "/routines?room=room_1",
  );
  expect(card.textContent).toContain("Call Beacon Dermatology today.");
  expect(screen.getByText("Secretary")).toBeTruthy();
  // A routine's reply is out of memory by default: no flag for it.
  expect(screen.queryByText("Not remembered")).toBeNull();
});

test("a streaming or failed reminder keeps its card and status", () => {
  const { container, rerender } = view(
    reply({ status: "streaming", body: "" }),
    reminder,
  );
  expect(container.querySelector(".reminder-card")).toBeTruthy();
  expect(screen.getByText("Thinking…")).toBeTruthy();
  rerender(
    <MessageView
      message={reply({ status: "failed", error: "boom" })}
      reminder={reminder}
      onOpenFile={() => undefined}
      onOpenMail={() => undefined}
    />,
  );
  expect(container.querySelector(".reminder-card")).toBeTruthy();
  expect(screen.getByText("boom")).toBeTruthy();
});

test("without a reminder the reply is a plain message", () => {
  const { container } = view(reply());
  expect(container.querySelector(".reminder-card")).toBeNull();
  expect(screen.getByText("⏰ Call Beacon Dermatology today.")).toBeTruthy();
});

import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";
import type { RoutineCard as Card } from "../api";
import { RoutineCard } from "./RoutineCard";

afterEach(cleanup);

const once: Card = {
  id: "card_1",
  kind: "routine",
  routine_id: "rtn_1",
  agent_id: "agt_1",
  title: "Haircut reminder",
  summary: "Remind the owner to leave for the haircut.",
  at: "2026-12-04T23:00:00Z",
  tz: "America/Edmonton",
};

test("a one-off shows when it runs and its prompt", () => {
  render(
    <RoutineCard
      card={once}
      roomId="room_1"
      now={new Date("2026-12-03T21:12:00Z")}
    />,
  );
  expect(screen.getByText("Haircut reminder").getAttribute("href")).toBe(
    "/routines?room=room_1",
  );
  expect(screen.getByText(/^Once · tomorrow /)).toBeTruthy();
  expect(
    screen.getByText("Remind the owner to leave for the haircut."),
  ).toBeTruthy();
});

test("a past one-off shows its date; a cron routine says its schedule", () => {
  const { rerender } = render(
    <RoutineCard
      card={once}
      roomId="room_1"
      now={new Date("2026-12-05T00:00:00Z")}
    />,
  );
  expect(screen.queryByText(/tomorrow/)).toBeNull();
  expect(screen.getByText(/^Once · /)).toBeTruthy();
  rerender(
    <RoutineCard
      card={{ ...once, at: undefined, cron: "0 8 * * 1-5" }}
      roomId="room_1"
    />,
  );
  expect(screen.getByText(/^Weekdays at 08:00/)).toBeTruthy();
});

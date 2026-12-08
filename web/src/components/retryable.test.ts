import { expect, test } from "vitest";
import type { Message } from "../api";
import { retryableIds } from "./MessageView";

const msg = (id: string, over: Partial<Message>): Message =>
  ({
    id,
    author_kind: "agent",
    agent_id: "ada",
    status: "complete",
    ...over,
  }) as Message;

test("only an agent's newest reply can be tried again, when it failed", () => {
  const ids = retryableIds([
    msg("a1", { status: "failed" }), // answered since
    msg("a2", {}),
    msg("o1", { author_kind: "owner", agent_id: undefined }),
    msg("b1", { agent_id: "bo", status: "failed" }),
    msg("a3", { status: "failed" }),
    msg("a4", { status: "failed", quiet: true }), // hidden by a retry
  ]);
  expect([...ids].sort()).toEqual(["a3", "b1"]);
});

test("a routine's failed run is left to the routine", () => {
  expect(
    retryableIds([msg("r1", { status: "failed", routine_id: "rt" })]).size,
  ).toBe(0);
});

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { Composer } from "./composer";
import type { RoomMember } from "./queries";

const scout: RoomMember = {
  room_id: "r1",
  actor: { id: "a1", tenant_id: "t1", kind: "agent", display_name: "Scout" },
  role: "member",
  added_by: { id: "h1", tenant_id: "t1", kind: "human", display_name: "Ada" },
  joined_at: "2026-11-28T10:00:00Z",
  updated_at: "2026-11-28T10:00:00Z",
};

afterEach(() => vi.unstubAllGlobals());

it("sends a picked mention as a reference segment with an idempotency key", async () => {
  const sent: Request[] = [];
  vi.stubGlobal("fetch", async (request: Request) => {
    sent.push(request.clone());
    return new Response(
      JSON.stringify({
        id: "m1",
        tenant_id: "t1",
        room_id: "r1",
        author: scout.added_by,
        message_kind: "conversation",
        raw_message: "",
        segments: [],
        attachments: [],
        created_at: "2026-11-28T10:00:00Z",
      }),
      { status: 201, headers: { "Content-Type": "application/json" } },
    );
  });
  const onSent = vi.fn();
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Composer
        roomId="r1"
        roomName="Lab"
        members={[scout]}
        selfIds={new Set(["h1"])}
        onSent={onSent}
      />
    </QueryClientProvider>,
  );

  const box = screen.getByRole("textbox", { name: "Message Lab" });
  fireEvent.change(box, { target: { value: "Hi @Sc", selectionStart: 6 } });
  expect(await screen.findByRole("option", { name: /Scout/ })).toBeVisible();
  fireEvent.keyDown(box, { key: "Enter" });
  await waitFor(() => expect(box).toHaveValue("Hi @Scout "));
  fireEvent.change(box, {
    target: { value: "Hi @Scout please look", selectionStart: 21 },
  });
  fireEvent.keyDown(box, { key: "Enter" });

  await waitFor(() => expect(onSent).toHaveBeenCalled());
  const request = sent[0]!;
  expect(new URL(request.url).pathname).toBe("/v0/rooms/r1/messages");
  expect(request.headers.get("Idempotency-Key")).toMatch(/^[0-9a-f-]{36}$/u);
  expect(await request.json()).toEqual({
    raw_message: "Hi @Scout please look",
    segments: [
      { type: "text", content: "Hi " },
      {
        type: "reference",
        content: "@Scout",
        target: "a1",
        target_type: "agent",
      },
      { type: "text", content: " please look" },
    ],
  });
  expect(box).toHaveValue("");
});

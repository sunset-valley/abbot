import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import { TimelineView } from "./timeline-view";
import type { Message } from "./timeline";

function message(id: string, minute: number): Message {
  return {
    id,
    tenant_id: "t1",
    room_id: "r1",
    author: { id: "a1", tenant_id: "t1", kind: "agent", display_name: "Scout" },
    message_kind: "conversation",
    raw_message: `text ${id}`,
    segments: [{ type: "text", content: `text ${id}` }],
    attachments: [],
    created_at: `2026-11-28T10:${String(minute).padStart(2, "0")}:00Z`,
  };
}

function json(body: unknown) {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });
}

beforeEach(() => {
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
  vi.stubGlobal("CSS", { escape: (value: string) => value });
});
afterEach(() => vi.unstubAllGlobals());

it("puts the last-read divider before the first message after the cursor", async () => {
  const requests: string[] = [];
  vi.stubGlobal("fetch", async (request: Request) => {
    const url = new URL(request.url);
    requests.push(`${request.method} ${url.pathname}${url.search}`);
    if (url.pathname.endsWith("/messages"))
      return json({
        items: [message("m1", 1), message("m2", 2), message("m3", 3)],
        page: { has_more: false },
        snapshot_room_seq: 12,
      });
    if (url.pathname.endsWith("/events"))
      return json({
        items: [
          {
            event_id: "e11",
            tenant_id: "t1",
            room_id: "r1",
            room_seq: 11,
            occurred_at: "2026-11-28T10:02:00Z",
            event_type: "message.created",
            payload: { message: message("m2", 2) },
          },
          {
            event_id: "e12",
            tenant_id: "t1",
            room_id: "r1",
            room_seq: 12,
            occurred_at: "2026-11-28T10:03:00Z",
            event_type: "message.created",
            payload: { message: message("m3", 3) },
          },
        ],
        latest_room_seq: 12,
        has_more: false,
      });
    return json({});
  });

  render(
    <QueryClientProvider client={new QueryClient()}>
      <TimelineView
        roomId="r1"
        tenantId="t1"
        readThrough={10}
        latestSeq={12}
        selfIds={new Set()}
        scrollToBottomSignal={0}
      />
    </QueryClientProvider>,
  );

  const divider = await screen.findByRole("separator");
  expect(divider).toHaveTextContent("Last read here");
  const next = divider.nextElementSibling as HTMLElement;
  expect(next.dataset.messageId).toBe("m2");
  expect(next.dataset.seq).toBe("11");
  await waitFor(() =>
    expect(requests).toContain("GET /v0/rooms/r1/events?after=10&limit=200"),
  );
});

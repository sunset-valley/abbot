import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { InboxMessage, MailInbox } from "../api";
import { senderName } from "../components/MailPreview";
import { ago, MailPage } from "./MailPage";

class FakeEventSource {
  addEventListener() {}
  close() {}
}

beforeEach(() => vi.stubGlobal("EventSource", FakeEventSource));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const msg = (
  id: string,
  conn: string,
  account: string,
  over: Partial<InboxMessage> = {},
): InboxMessage => ({
  connection_id: conn,
  account,
  id,
  thread_id: `t-${id}`,
  from: `Ann <ann@example.com>`,
  to: account,
  subject: `Subject ${id}`,
  snippet: `Snippet ${id}`,
  received_at: new Date().toISOString(),
  unread: false,
  starred: false,
  has_attachments: false,
  ...over,
});

function inbox(over: Partial<MailInbox> = {}): MailInbox {
  return {
    polled_at: new Date(Date.now() - 120_000).toISOString(),
    next_refresh_at: new Date(Date.now() - 60_000).toISOString(),
    next_poll_at: new Date(Date.now() + 180_000).toISOString(),
    accounts: [
      {
        id: "c1",
        account: "me@example.com",
        status: "ok",
        unread: 1,
        polled_at: "",
      },
      {
        id: "c2",
        account: "work@example.com",
        status: "ok",
        unread: 0,
        polled_at: "",
      },
    ],
    messages: [
      msg("m1", "c1", "me@example.com", { unread: true }),
      msg("m2", "c2", "work@example.com", { subject: "Quarterly" }),
    ],
    more: false,
    ...over,
  };
}

function mockFetch(refreshStatus = 200) {
  const calls: string[] = [];
  const fn = vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? "GET";
    calls.push(`${method} ${url}`);
    if (url === "/api/mail/refresh") {
      if (refreshStatus === 429)
        return new Response(
          JSON.stringify({
            error: {
              code: "TOO_SOON",
              message:
                "Mail was checked less than a minute ago; try again in 40 s.",
            },
          }),
          { status: 429 },
        );
      return new Response(JSON.stringify(inbox()), { status: 200 });
    }
    if (url.startsWith("/api/mail"))
      return new Response(JSON.stringify(inbox()), { status: 200 });
    return new Response("{}", { status: 200 });
  });
  vi.stubGlobal("fetch", fn);
  return calls;
}

test("shows every inbox together, then one account", async () => {
  const calls = mockFetch();
  const { rerender } = render(<MailPage account="" open="" />);
  await screen.findByText("Subject m1");
  expect(screen.getByText("Quarterly")).toBeTruthy();
  expect(screen.getByText(/Checked 2 min ago/)).toBeTruthy();
  // Each account's short name tags its mail in the combined view.
  expect(screen.getAllByText("work").length).toBeGreaterThan(0);
  rerender(<MailPage account="c2" open="" />);
  await waitFor(() =>
    expect(calls.some((c) => c.includes("connection=c2"))).toBe(true),
  );
});

test("a refresh the server refuses says when to try again", async () => {
  mockFetch(429);
  render(<MailPage account="" open="" />);
  const button = await screen.findByRole("button", { name: /Check now/ });
  fireEvent.click(button);
  await screen.findByText(/try again in 40 s/);
});

test("the refresh button waits out the minute", async () => {
  const fn = vi.fn(
    async () =>
      new Response(
        JSON.stringify(
          inbox({
            next_refresh_at: new Date(Date.now() + 30_000).toISOString(),
          }),
        ),
        { status: 200 },
      ),
  );
  vi.stubGlobal("fetch", fn);
  render(<MailPage account="" open="" />);
  const button = await screen.findByRole("button", {
    name: /Check now \(\d+s\)/,
  });
  expect((button as HTMLButtonElement).disabled).toBe(true);
});

test("helpers", () => {
  expect(senderName("Ann Lee <ann@example.com>")).toBe("Ann Lee");
  expect(senderName('"Bo" <bo@example.com>')).toBe("Bo");
  expect(senderName("<cy@example.com>")).toBe("cy@example.com");
  expect(senderName("dee@example.com")).toBe("dee@example.com");
  const now = Date.parse("2026-12-02T10:00:00Z");
  expect(ago("2026-12-02T09:59:50Z", now)).toBe("just now");
  expect(ago("2026-12-02T09:55:00Z", now)).toBe("5 min ago");
  expect(ago("2026-12-02T07:00:00Z", now)).toBe("3 h ago");
});

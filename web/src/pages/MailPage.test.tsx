import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { InboxMessage, MailInbox, MailSearch } from "../api";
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

// The sync row is in the mailbox column (a hidden copy waits under the list
// for layouts without that column).
const side = () =>
  within(screen.getByRole("navigation", { name: "Mailboxes" }));

test("shows every inbox together, then one account", async () => {
  const calls = mockFetch();
  const { rerender } = render(<MailPage account="" open="" />);
  await screen.findByText("Subject m1");
  expect(screen.getByText("Quarterly")).toBeTruthy();
  expect(side().getByText(/Synced 2m ago/)).toBeTruthy();
  // Each account's short name tags its mail in the combined view.
  expect(screen.getAllByText("work").length).toBeGreaterThan(0);
  rerender(<MailPage account="c2" open="" />);
  await waitFor(() =>
    expect(calls.some((c) => c.includes("connection=c2"))).toBe(true),
  );
});

test("the search box asks Gmail, filtering the loaded mail meanwhile", async () => {
  const calls: string[] = [];
  const fn = vi.fn(async (url: string) => {
    calls.push(url);
    if (url.includes("cursor=next")) {
      const res: MailSearch = {
        messages: [
          msg("a2", "c1", "me@example.com", {
            subject: "Older quarterly",
            in_inbox: false,
          }),
        ],
        more: false,
        failed: [],
      };
      return new Response(JSON.stringify(res), { status: 200 });
    }
    if (url.startsWith("/api/mail/search")) {
      const res: MailSearch = {
        messages: [
          msg("a1", "c2", "work@example.com", {
            subject: "Old quarterly report",
            in_inbox: false,
          }),
          msg("s1", "c1", "me@example.com", {
            subject: "Quarterly reply",
            in_inbox: false,
            sent: true,
          }),
        ],
        cursor: "next",
        more: true,
        failed: [],
      };
      return new Response(JSON.stringify(res), { status: 200 });
    }
    if (url.startsWith("/api/mail"))
      return new Response(JSON.stringify(inbox()), { status: 200 });
    return new Response("{}", { status: 200 });
  });
  vi.stubGlobal("fetch", fn);
  render(<MailPage account="" open="" />);
  await screen.findByText("Subject m1");
  const box = screen.getByRole("searchbox", { name: "Search all mail" });
  // Every word must match, in any field, ignoring case, until Gmail answers.
  fireEvent.change(box, { target: { value: "quarterly WORK" } });
  expect(screen.queryByText("Subject m1")).toBeNull();
  expect(screen.getByText("Quarterly")).toBeTruthy();
  // Then Gmail's results, with where each one is.
  await screen.findByText("Old quarterly report");
  expect(screen.queryByText("Quarterly")).toBeNull();
  expect(screen.getByText("Archived")).toBeTruthy();
  expect(screen.getByText("Sent")).toBeTruthy();
  const searches = calls.filter((c) => c.startsWith("/api/mail/search"));
  expect(searches).toEqual(["/api/mail/search?q=quarterly+WORK"]);
  // The next page follows the cursor.
  fireEvent.click(screen.getByRole("button", { name: "More results" }));
  await screen.findByText("Older quarterly");
  expect(screen.queryByRole("button", { name: "More results" })).toBeNull();
  // Esc goes back to the inbox.
  fireEvent.keyDown(box, { key: "Escape" });
  expect(screen.getByText("Subject m1")).toBeTruthy();
  expect(screen.queryByText("Old quarterly report")).toBeNull();
  expect(screen.queryByText("Older quarterly")).toBeNull();
});

test("a refresh the server refuses says when to try again", async () => {
  mockFetch(429);
  render(<MailPage account="" open="" />);
  const button = await side().findByRole("button", { name: /Check now/ });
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
  const button = await side().findByRole("button", {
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
  expect(ago("2026-12-02T09:55:00Z", now)).toBe("5m ago");
  expect(ago("2026-12-02T07:00:00Z", now)).toBe("3h ago");
});

test("select all, then mark read and flag across accounts", async () => {
  const bodies: { url: string; body: unknown }[] = [];
  const fn = vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === "POST")
      bodies.push({ url, body: JSON.parse(String(init.body)) });
    if (url.startsWith("/api/mail"))
      return new Response(JSON.stringify(inbox()), { status: 200 });
    return new Response("{}", { status: 200 });
  });
  vi.stubGlobal("fetch", fn);
  render(<MailPage account="" open="" />);
  await screen.findByText("Subject m1");
  // Nothing to act on until something is checked.
  expect(screen.queryByTitle("Mark read")).toBeNull();
  fireEvent.click(screen.getByLabelText("Select all"));
  expect(screen.getByText("2 selected")).toBeTruthy();
  fireEvent.click(screen.getByTitle("Mark read"));
  await waitFor(() => expect(bodies.length).toBe(2));
  expect(bodies).toEqual(
    expect.arrayContaining([
      {
        url: "/api/connections/c1/gmail/modify",
        body: { message_ids: ["m1"], add: [], remove: ["UNREAD"] },
      },
      {
        url: "/api/connections/c2/gmail/modify",
        body: { message_ids: ["m2"], add: [], remove: ["UNREAD"] },
      },
    ]),
  );
  // A done change clears the selection.
  await screen.findByText("Select all");

  fireEvent.click(screen.getByLabelText("Select Quarterly"));
  expect(
    (screen.getByLabelText("Select all") as HTMLInputElement).indeterminate,
  ).toBe(true);
  fireEvent.click(screen.getByTitle("Flag (star in Gmail)"));
  await waitFor(() => expect(bodies.length).toBe(3));
  expect(bodies[2]).toEqual({
    url: "/api/connections/c2/gmail/modify",
    body: { message_ids: ["m2"], add: ["STARRED"], remove: [] },
  });

  fireEvent.click(screen.getByLabelText("Select Quarterly"));
  fireEvent.click(screen.getByTitle("Clear selection"));
  expect(screen.getByText("Select all")).toBeTruthy();
});

test("the title's menu switches mailboxes", async () => {
  mockFetch();
  render(<MailPage account="" open="" />);
  await screen.findByText("Subject m1");
  const title = screen.getByRole("button", { name: "Mailbox" });
  expect(title.textContent).toContain("All inboxes");
  expect(screen.queryByRole("menu")).toBeNull();
  fireEvent.click(title);
  const menu = within(screen.getByRole("menu"));
  expect(
    menu
      .getByRole("menuitemradio", { name: /All inboxes/ })
      .getAttribute("aria-checked"),
  ).toBe("true");
  fireEvent.click(menu.getByRole("menuitemradio", { name: /work@example/ }));
  expect(window.location.pathname + window.location.search).toBe(
    "/mail?account=c2",
  );
  expect(screen.queryByRole("menu")).toBeNull();
});

test("slash focuses the search box, and the clear button empties it", async () => {
  mockFetch();
  render(<MailPage account="" open="" />);
  await screen.findByText("Subject m1");
  const box = screen.getByRole("searchbox", { name: "Search all mail" });
  fireEvent.keyDown(document.body, { key: "/" });
  expect(document.activeElement).toBe(box);
  fireEvent.change(box, { target: { value: "quarterly" } });
  fireEvent.click(screen.getByRole("button", { name: "Clear search" }));
  expect((box as HTMLInputElement).value).toBe("");
});

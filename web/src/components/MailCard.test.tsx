import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Card } from "../api";
import { MailCard } from "./MailCard";
import { gmailLink, MailPreview, mailFrameDoc } from "./MailPreview";

class FakeEventSource {
  addEventListener() {}
  close() {}
}

beforeEach(() => vi.stubGlobal("EventSource", FakeEventSource));
const onOpen = vi.fn();

afterEach(() => {
  cleanup();
  onOpen.mockReset();
  vi.unstubAllGlobals();
});

const card: Card = {
  id: "card_1",
  kind: "gmail",
  connection_id: "conn_1",
  account: "me@example.com",
  title: "Unread",
  items: [
    {
      id: "m1",
      thread_id: "t1",
      from: "Ann <ann@example.com>",
      subject: "<b>Lunch</b>",
      received_at: new Date().toISOString(),
      important: true,
      summary: "Asks to **move** lunch ![x](https://t.example/p.gif)",
    },
    {
      id: "m2",
      thread_id: "t2",
      from: "News",
      subject: "Weekly",
      received_at: new Date().toISOString(),
      important: false,
      summary: "",
    },
  ],
};

function mockFetch(handler: (url: string, init?: RequestInit) => unknown) {
  const fn = vi.fn(async (url: string, init?: RequestInit) => {
    return new Response(JSON.stringify(handler(url, init)), { status: 200 });
  });
  vi.stubGlobal("fetch", fn);
  return fn;
}

const state = (m1Unread: boolean, m2Unread: boolean) => ({
  status: "ok",
  messages: {
    m1: { cached: true, unread: m1Unread, starred: false },
    m2: { cached: true, unread: m2Unread, starred: false },
  },
});

test("the frame document blocks scripts' sources and remote images", () => {
  const doc = mailFrameDoc("<p>hi</p>", false);
  expect(doc).toContain("default-src 'none'");
  expect(doc).toContain('img-src data:"');
  expect(doc).not.toContain("https:");
  expect(mailFrameDoc("<p>hi</p>", true)).toContain(
    "img-src data: https: http:",
  );
  expect(gmailLink("me@example.com", "m1")).toBe(
    "https://mail.google.com/mail/?authuser=me%40example.com#all/m1",
  );
});

test("select all, mark read, and plain-text headers", async () => {
  let unread = true;
  const fetch = mockFetch((url, init) => {
    if (init?.method === "POST") {
      unread = false;
      return state(false, false);
    }
    expect(url).toContain("/api/connections/conn_1/gmail/state?ids=m1,m2");
    return state(unread, unread);
  });
  const { container } = render(<MailCard card={card} onOpen={onOpen} />);
  expect(await screen.findByText(/2 unread/)).toBeInTheDocument();
  // Headers are text, not markup; summaries are Markdown without images.
  expect(screen.getByText("<b>Lunch</b>")).toBeInTheDocument();
  expect(screen.getByText("move").tagName).toBe("STRONG");
  expect(container.querySelector(".mail-summary img")).toBeNull();
  expect(screen.getByText("Important")).toBeInTheDocument();

  const markRead = screen.getByRole("button", { name: /Mark read/ });
  expect(markRead).toBeDisabled();
  fireEvent.click(screen.getByLabelText("Select all"));
  expect(screen.getByText("2 selected")).toBeInTheDocument();
  fireEvent.click(markRead);
  expect(await screen.findByText(/all read/)).toBeInTheDocument();
  const post = fetch.mock.calls.find(([, init]) => init?.method === "POST");
  expect(JSON.parse(post![1]!.body as string)).toEqual({
    message_ids: ["m1", "m2"],
    add: [],
    remove: ["UNREAD"],
  });
  // The selection clears after the change.
  expect(screen.getByText("Select all")).toBeInTheDocument();
});

test("one row can be selected, and select none clears", async () => {
  mockFetch(() => state(true, true));
  render(<MailCard card={card} onOpen={onOpen} />);
  await screen.findByText(/2 unread/);
  fireEvent.click(screen.getByLabelText("Select Weekly"));
  const all = screen.getByLabelText<HTMLInputElement>("Select all");
  await waitFor(() => expect(all.indeterminate).toBe(true));
  fireEvent.click(screen.getByLabelText("Select <b>Lunch</b>"));
  fireEvent.click(screen.getByLabelText("Select none"));
  expect(screen.getByText("Select all")).toBeInTheDocument();
});

test("clicking a message opens it in the preview pane, not the chat", async () => {
  mockFetch(() => state(true, true));
  const { container } = render(
    <MailCard card={card} onOpen={onOpen} openId="m2" />,
  );
  await screen.findByText(/2 unread/);
  fireEvent.click(screen.getByText("Weekly"));
  expect(onOpen).toHaveBeenCalledWith("m2");
  expect(container.querySelector("iframe")).toBeNull();
  expect(screen.getByText("Weekly").closest("button")).toHaveAttribute(
    "aria-current",
    "true",
  );
});

test("the preview shows an HTML email in a sandboxed frame", async () => {
  const fetch = mockFetch((url) =>
    url.endsWith("/modify")
      ? {
          status: "ok",
          messages: { m2: { cached: true, unread: false, starred: false } },
        }
      : url.endsWith("/body")
        ? {
            from: "News <news@example.com>",
            to: "me@example.com",
            cc: "",
            subject: "Weekly",
            received_at: new Date().toISOString(),
            text: "",
            html: '<p>Hello</p><img src="https://t.example/p.gif">',
            remote_images: true,
            attachments: [
              { filename: "a.pdf", mime_type: "application/pdf", size: 2048 },
            ],
          }
        : {
            status: "ok",
            messages: { m2: { cached: true, unread: true, starred: false } },
          },
  );
  const onClose = vi.fn();
  const { container } = render(
    <MailPreview card={card} id="m2" onClose={onClose} />,
  );
  const frame = await waitFor(() => {
    const f = container.querySelector("iframe.mail-frame");
    expect(f).not.toBeNull();
    return f as HTMLIFrameElement;
  });
  expect(
    screen.getByRole("complementary", { name: "Weekly" }),
  ).toBeInTheDocument();
  expect(screen.getByText("News <news@example.com>")).toBeInTheDocument();
  expect(frame.getAttribute("sandbox") ?? "").not.toContain("allow-scripts");
  expect(frame.getAttribute("srcdoc")).toContain('img-src data:"');
  expect(screen.getByText(/a\.pdf · 2 KB/)).toBeInTheDocument();
  // Opening it marked it read.
  expect(await screen.findByLabelText("Mark unread")).toBeInTheDocument();
  const modify = fetch.mock.calls.find(([u]) => u.endsWith("/modify"));
  expect(JSON.parse(String(modify?.[1]?.body))).toMatchObject({
    message_ids: ["m2"],
    remove: ["UNREAD"],
  });
  fireEvent.click(screen.getByRole("button", { name: /Show images/ }));
  expect(container.querySelector("iframe")!.getAttribute("srcdoc")).toContain(
    "img-src data: https: http:",
  );
  fireEvent.keyDown(window, { key: "Escape" });
  expect(onClose).toHaveBeenCalled();
});

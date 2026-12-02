import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Agent, MailDiscussions, Message, Room } from "../api";
import { DataProvider } from "../data";
import { MailDiscussion } from "./MailDiscussion";

class FakeEventSource {
  addEventListener() {}
  close() {}
}

beforeEach(() => vi.stubGlobal("EventSource", FakeEventSource));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  localStorage.clear();
});

const agent = (id: string, name: string): Agent => ({
  id,
  computer_id: "cmp1",
  name,
  avatar: "",
  color: "",
  system_prompt: "",
  provider: "opencode",
  model: "",
  created_at: new Date().toISOString(),
});

const room: Room = {
  id: "room_mail",
  name: "Mia",
  kind: "dm",
  agent_id: "a1",
  archived: false,
  memory: true,
  brief: "",
  created_at: new Date().toISOString(),
  mail: { connection_id: "c1", thread_id: "t1", message_id: "m1" },
};

function mockFetch(d: MailDiscussions) {
  const calls: string[] = [];
  const json = (v: unknown, status = 200) =>
    new Response(JSON.stringify(v), { status });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      calls.push(`${method} ${url} ${init?.body ?? ""}`);
      if (url === "/api/agents")
        return json([agent("a1", "Mia"), agent("a2", "Leo")]);
      if (url === "/api/rooms" || url === "/api/computers") return json([]);
      if (url.startsWith("/api/mail/discussions?")) return json(d);
      if (url === "/api/mail/discussions" && method === "POST")
        return json(room);
      if (url === `/api/rooms/${room.id}/messages` && method === "POST") {
        const m: Partial<Message> = {
          id: "msg1",
          room_id: room.id,
          seq: 1,
          author_kind: "owner",
          author_name: "owner",
          body: "Summarize this email and tell me what it asks of me.",
          status: "complete",
          files: [],
          created_at: new Date().toISOString(),
        };
        return json(m, 201);
      }
      if (url.startsWith(`/api/rooms/${room.id}/messages`)) return json([]);
      return json({});
    }),
  );
  return calls;
}

function show() {
  render(
    <DataProvider>
      <MailDiscussion
        conn="c1"
        messageId="m1"
        account="me@example.com"
        onClose={() => {}}
        onOpenMail={() => {}}
      />
    </DataProvider>,
  );
}

test("the first message starts the discussion with the mail agent", async () => {
  const calls = mockFetch({
    thread_id: "t1",
    mail_agent_id: "a1",
    agents: [{ agent_id: "a1", access: "write" }],
    rooms: [],
  });
  show();
  await screen.findByText(/It can draft or send replies/);
  expect(screen.getByText("Mia")).toBeTruthy();
  // Only the mail agent discusses mail: there is no agent to choose.
  expect(screen.queryByLabelText("Agent")).toBeNull();
  fireEvent.click(screen.getByText(/Summarize this email/));
  await waitFor(() =>
    expect(
      calls.some((c) => c.startsWith(`POST /api/rooms/${room.id}/messages`)),
    ).toBe(true),
  );
  const start = calls.find((c) => c.startsWith("POST /api/mail/discussions"));
  expect(start).toContain('"agent_id":"a1"');
  expect(start).toContain('"message_id":"m1"');
});

test("an agent that can only read says it cannot send", async () => {
  mockFetch({
    thread_id: "t1",
    mail_agent_id: "a2",
    agents: [{ agent_id: "a2", access: "read" }],
    rooms: [],
  });
  show();
  await screen.findByText(/Leo can read me@example.com but not send/);
});

test("a mail agent without the account says how to grant it", async () => {
  mockFetch({ thread_id: "t1", mail_agent_id: "a2", agents: [], rooms: [] });
  show();
  await screen.findByText(/Leo can.t read me@example.com/);
});

test("with no mail agent it says where to choose one", async () => {
  mockFetch({ thread_id: "t1", mail_agent_id: "", agents: [], rooms: [] });
  show();
  await screen.findByText("No mail agent yet");
});

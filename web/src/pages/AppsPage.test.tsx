import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Agent, RssFeed } from "../api";
import { DataProvider } from "../data";
import { AppsPage } from "./AppsPage";

class FakeEventSource {
  addEventListener() {}
  close() {}
}

beforeEach(() => vi.stubGlobal("EventSource", FakeEventSource));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const agent = (id: string, name: string): Agent => ({
  id,
  computer_id: "cmp_1",
  name,
  avatar: "",
  color: "",
  system_prompt: "",
  provider: "opencode",
  model: "",
  created_at: "2026-11-01T00:00:00Z",
});

const feed: RssFeed = {
  id: "feed_1",
  slug: "daily-digest",
  title: "Daily digest",
  description: "",
  entries: 3,
  last_published_at: null,
  url: "https://bot.example/rss/daily-digest.xml?token=secret-token",
  created_at: "2026-11-01T00:00:00Z",
};

function mockFetch() {
  let mailAgent = "";
  const fn = vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? "GET";
    let body: unknown = [];
    if (url === "/api/agents")
      body = [
        agent("agt_a", "Ada"),
        agent("agt_b", "Bo"),
        { ...agent("agt_lib", "Lib"), system: mailAgent !== "agt_lib" },
        { ...agent("agt_g", "Gus"), provider: "agy" },
      ];
    else if (url === "/api/apps")
      body = {
        apps: [
          {
            id: "rss",
            name: "RSS",
            description: "Agents publish feeds.",
            // agt_sys is not listed (a system agent); the page must keep it.
            agents: ["agt_a", "agt_sys"],
          },
        ],
      };
    else if (url === "/api/apps/rss")
      body = { token: "secret-token", feeds: [feed] };
    else if (url === "/api/apps/rss/agents" && method === "PUT") body = {};
    else if (url === "/api/connections")
      body = {
        google_configured: true,
        calendar_configured: true,
        connections: [
          {
            id: "conn_1",
            kind: "gmail",
            account: "me@example.com",
            scope: "",
            status: "ok",
            created_at: "",
            updated_at: "",
            agents: [{ agent_id: "agt_a", access: "write" }],
          },
        ],
      };
    else if (url === "/api/apps/mail") {
      if (method === "PUT")
        mailAgent = JSON.parse(init!.body as string).agent_id;
      body = { agent_id: mailAgent };
    } else if (url.startsWith("/api/mail?"))
      body = {
        accounts: [
          {
            id: "conn_1",
            account: "me@example.com",
            status: "ok",
            unread: 4,
            polled_at: new Date().toISOString(),
          },
        ],
        messages: [],
        more: false,
      };
    return new Response(JSON.stringify(body), { status: 200 });
  });
  vi.stubGlobal("fetch", fn);
  return fn;
}

test("lists feeds with the token hidden until shown", async () => {
  mockFetch();
  render(
    <DataProvider>
      <AppsPage />
    </DataProvider>,
  );
  expect(await screen.findByText("Daily digest")).toBeInTheDocument();
  expect(screen.getByText(/3 entries/)).toBeInTheDocument();
  expect(screen.queryByText("secret-token")).toBeNull();
  expect(screen.queryByText(/token=secret-token/)).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Show" }));
  expect(screen.getByText("secret-token")).toBeInTheDocument();
});

test("granting an agent keeps the other grants", async () => {
  const fetch = mockFetch();
  render(
    <DataProvider>
      <AppsPage />
    </DataProvider>,
  );
  const bo = await screen.findByLabelText("Let Bo use RSS");
  expect(screen.getByLabelText("Let Ada use RSS")).toBeChecked();
  expect(bo).not.toBeChecked();
  fireEvent.click(bo);
  await waitFor(() =>
    expect(fetch).toHaveBeenCalledWith(
      "/api/apps/rss/agents",
      expect.objectContaining({ method: "PUT" }),
    ),
  );
  const put = fetch.mock.calls.find(([u]) => u === "/api/apps/rss/agents");
  expect(JSON.parse(put![1]!.body as string)).toEqual({
    agent_ids: ["agt_a", "agt_sys", "agt_b"],
  });
});

test("the email app picks the mail agent and sets its account access", async () => {
  const fetch = mockFetch();
  render(
    <DataProvider>
      <AppsPage app="mail" />
    </DataProvider>,
  );
  expect(await screen.findByText("me@example.com")).toBeInTheDocument();
  expect(await screen.findByText(/4 unread/)).toBeInTheDocument();
  expect(screen.getAllByText("No mail agent").length).toBeGreaterThan(0);

  const pick = await screen.findByLabelText("Mail agent");
  await waitFor(() => expect(pick).not.toBeDisabled());
  // The librarian (a system agent) and agy agents can't be chosen.
  const names = [...(pick as HTMLSelectElement).options].map((o) => o.value);
  expect(names).toEqual(["", "agt_a", "agt_b"]);
  fireEvent.change(pick, { target: { value: "agt_b" } });
  await waitFor(() =>
    expect(fetch).toHaveBeenCalledWith(
      "/api/apps/mail",
      expect.objectContaining({ method: "PUT" }),
    ),
  );

  fireEvent.change(
    await screen.findByLabelText("Bo's access to me@example.com"),
    {
      target: { value: "read" },
    },
  );
  await waitFor(() =>
    expect(fetch).toHaveBeenCalledWith(
      "/api/connections/conn_1/agents",
      expect.objectContaining({ method: "PUT" }),
    ),
  );
  const put = fetch.mock.calls.find(
    ([u]) => u === "/api/connections/conn_1/agents",
  );
  expect(JSON.parse(put![1]!.body as string)).toEqual({
    agents: [
      { agent_id: "agt_a", access: "write" },
      { agent_id: "agt_b", access: "read" },
    ],
  });
});

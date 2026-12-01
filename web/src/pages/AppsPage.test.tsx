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
  const fn = vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? "GET";
    let body: unknown = [];
    if (url === "/api/agents")
      body = [agent("agt_a", "Ada"), agent("agt_b", "Bo")];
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

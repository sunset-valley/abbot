import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { sessionKey } from "@/features/auth/session";
import { ComputerPage } from "./computer-page";
import { ComputersPage } from "./computers-page";
import { settingsKeys, type LocalComputer, type TenantAgent } from "./queries";

function computer(id: string, name: string): LocalComputer {
  return {
    computer_id: id,
    display_name: name,
    status: "online",
    runtimes: [],
    workspace_grants: [],
  } as unknown as LocalComputer;
}

function agent(
  id: string,
  name: string,
  computerId?: string,
  agentType = "custom",
): TenantAgent {
  return {
    actor: { id, tenant_id: "t1", kind: "agent", display_name: name },
    agent_type: agentType,
    visibility_scope: "sponsor",
    created_by: {
      id: "h1",
      tenant_id: "t1",
      kind: "human",
      display_name: "Ada",
    },
    runtime: {
      model: "m",
      ...(computerId && {
        placement: { type: "local", computer_id: computerId },
      }),
    },
  } as unknown as TenantAgent;
}

function renderAt(path: string) {
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Number.POSITIVE_INFINITY } },
  });
  client.setQueryData(settingsKeys.computers("t1"), [
    computer("c1", "Studio Mac"),
    computer("c2", "Build Box"),
  ]);
  client.setQueryData(settingsKeys.agents("t1"), [
    agent("a1", "Scout", "c1"),
    agent("a2", "Ranger", "c2"),
    agent("a3", "Stray", "c9"),
    agent("a4", "Linger", "c1", "anotherme"),
  ]);
  client.setQueryData(settingsKeys.availability("t1"), new Map());
  // Ada created the agents, so she may edit them.
  client.setQueryData(sessionKey, {
    identity: { actors: [{ id: "h1", tenant_id: "t1", kind: "human" }] },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route
            path="/t/:tenantId/settings/computers"
            element={<ComputersPage />}
          />
          <Route
            path="/t/:tenantId/settings/computers/:computerId"
            element={<ComputerPage />}
          />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

// Seeded data only; any request stays pending.
beforeEach(() => vi.stubGlobal("fetch", () => new Promise(() => undefined)));
afterEach(() => vi.unstubAllGlobals());

it("lists computers as links and keeps agents off the list", () => {
  renderAt("/t/t1/settings/computers");
  expect(screen.getByRole("link", { name: /Studio Mac/u })).toHaveAttribute(
    "href",
    "/t/t1/settings/computers/c1",
  );
  expect(screen.queryByText("Scout")).not.toBeInTheDocument();
  // An agent whose computer is gone still has somewhere to be found.
  expect(screen.getByText("Stray")).toBeInTheDocument();
});

it("shows only the agents on the chosen computer", () => {
  renderAt("/t/t1/settings/computers/c1");
  expect(screen.getByText("Scout")).toBeInTheDocument();
  expect(screen.queryByText("Ranger")).not.toBeInTheDocument();
  expect(screen.getByRole("link", { name: /New agent/u })).toHaveAttribute(
    "href",
    "/t/t1/settings/computers/c1/agents/new",
  );
  expect(screen.getAllByRole("link", { name: "Edit" })[0]).toHaveAttribute(
    "href",
    "/t/t1/settings/computers/c1/agents/a1",
  );
  // The delegate can be deleted like any agent its owner sponsors.
  expect(screen.getAllByRole("button", { name: "Delete" })).toHaveLength(2);
});

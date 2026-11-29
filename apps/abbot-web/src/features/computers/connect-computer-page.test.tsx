import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { sessionKey } from "@/features/auth/session";
import { ConnectComputerPage } from "./connect-computer-page";

const challenge = "b".repeat(43);
const query = new URLSearchParams({
  redirect_uri: "http://127.0.0.1:53111/callback",
  state: "s1",
  code_challenge: challenge,
  display_name: "Studio Mac",
}).toString();

function renderPage(search: string) {
  const client = new QueryClient();
  client.setQueryData(sessionKey, {
    id: "session_1",
    account_id: "account_1",
    created_at: "2026-11-28T10:00:00Z",
    expires_at: "2026-12-28T10:00:00Z",
    identity: {
      account: {
        id: "account_1",
        email: "ada@example.com",
        created_at: "2026-11-28T10:00:00Z",
      },
      actors: [
        {
          id: "h1",
          tenant_id: "t1",
          kind: "human",
          display_name: "Ada",
          created_at: "2026-11-28T10:00:00Z",
        },
      ],
    },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[`/connect-computer?${search}`]}>
        <ConnectComputerPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const assign = vi.fn();
beforeEach(() => {
  assign.mockReset();
  vi.stubGlobal("location", { ...window.location, assign });
});
afterEach(() => vi.unstubAllGlobals());

it("authorizes only after the click, then returns to the loopback callback", async () => {
  const requests: { url: string; body: unknown }[] = [];
  vi.stubGlobal("fetch", async (request: Request) => {
    requests.push({ url: request.url, body: await request.json() });
    return new Response(
      JSON.stringify({
        enrollment_id: "enrollment_1",
        computer_id: "computer_1",
        authorization_code: "code_1",
        expires_at: "2026-11-28T10:05:00Z",
      }),
      { status: 201, headers: { "Content-Type": "application/json" } },
    );
  });
  renderPage(query);

  expect(screen.getByText(/Studio Mac asks to connect/u)).toBeVisible();
  expect(requests).toHaveLength(0);

  fireEvent.click(screen.getByRole("button", { name: "Connect" }));
  await waitFor(() => expect(assign).toHaveBeenCalledOnce());

  expect(new URL(requests[0]!.url).pathname).toBe(
    "/v0/tenants/t1/local-computer-enrollments",
  );
  expect(requests[0]!.body).toEqual({
    display_name: "Studio Mac",
    redirect_uri: "http://127.0.0.1:53111/callback",
    code_challenge: challenge,
  });
  expect(assign).toHaveBeenCalledWith(
    "http://127.0.0.1:53111/callback?code=code_1&enrollment_id=enrollment_1&state=s1",
  );
});

it("refuses a request whose callback is not the local loopback", () => {
  renderPage(query.replace("127.0.0.1", "evil.example"));
  expect(screen.getByText(/link is invalid/u)).toBeVisible();
  expect(screen.queryByRole("button", { name: "Connect" })).toBeNull();
});

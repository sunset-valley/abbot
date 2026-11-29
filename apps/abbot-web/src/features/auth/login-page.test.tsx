import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { describe, expect, it, vi } from "vitest";
import { LoginPage } from "./login-page";

function renderLogin() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/login"]}>
        <Routes>
          <Route path="/login" element={<LoginPage />} />
          <Route path="/" element={<div>home</div>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });

describe("LoginPage", () => {
  it("shows a friendly error for wrong credentials", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: Request) =>
        input.url.endsWith("/v0/session")
          ? json(401, {
              error: {
                code: "UNAUTHENTICATED",
                message: "no",
                request_id: "r",
              },
            })
          : json(401, {
              error: {
                code: "INVALID_CREDENTIALS",
                message: "bad",
                request_id: "r",
              },
            }),
      ),
    );
    renderLogin();
    fireEvent.change(await screen.findByLabelText("Email"), {
      target: { value: "a@b.c" },
    });
    fireEvent.change(screen.getByLabelText("Password"), {
      target: { value: "x" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Incorrect email or password",
    );
  });

  it("redirects home after a successful login", async () => {
    const session = {
      id: "s",
      account_id: "a",
      created_at: "2026-01-01T00:00:00Z",
      expires_at: "2026-02-01T00:00:00Z",
      identity: {
        account: {
          id: "a",
          email: "a@b.c",
          created_at: "2026-01-01T00:00:00Z",
        },
        actors: [],
      },
    };
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: Request) =>
        input.url.endsWith("/v0/session")
          ? json(401, {
              error: {
                code: "UNAUTHENTICATED",
                message: "no",
                request_id: "r",
              },
            })
          : json(200, session),
      ),
    );
    renderLogin();
    fireEvent.change(await screen.findByLabelText("Email"), {
      target: { value: "a@b.c" },
    });
    fireEvent.change(screen.getByLabelText("Password"), {
      target: { value: "x" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await waitFor(() => expect(screen.getByText("home")).toBeInTheDocument());
  });
});

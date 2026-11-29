import { render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { App } from "./App";

afterEach(() => vi.unstubAllGlobals());

function stubFetch(status: number, body: object) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response(JSON.stringify(body), { status })),
  );
}

test("shows a healthy server", async () => {
  stubFetch(200, { status: "ok", version: "dev" });
  render(<App />);
  expect(await screen.findByText("Server healthy · dev")).toBeInTheDocument();
});

test("shows an unhealthy server", async () => {
  stubFetch(503, { status: "database_unavailable", version: "dev" });
  render(<App />);
  expect(
    await screen.findByText(/Server unavailable: database_unavailable/),
  ).toBeInTheDocument();
});

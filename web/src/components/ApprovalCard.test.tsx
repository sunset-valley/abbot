import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { api, type ApprovalCard as Card } from "../api";
import { ApprovalCard } from "./ApprovalCard";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const card: Card = {
  id: "card_1",
  kind: "approval",
  title: "ezBookkeeping",
  connection_id: "conn_1",
  account: "https://bk.example.com/mcp",
  tool: "add_transaction",
  args: {
    type: "expense",
    amount: "129.59",
    account_name: "Infini (USD)",
    tags: ["fuel", "car"],
  },
  summary: "Expense 129.59 USD · Shell",
  status: "pending",
};

test("previews the write and approves it", async () => {
  const decide = vi.spyOn(api, "decideCard").mockResolvedValue({} as never);
  render(<ApprovalCard card={card} messageId="msg_1" />);
  expect(screen.getByText("Expense 129.59 USD · Shell")).toBeTruthy();
  expect(screen.getByText("ezBookkeeping · Add transaction")).toBeTruthy();
  expect(screen.getByText("Account name")).toBeTruthy();
  expect(screen.getByText("Infini (USD)")).toBeTruthy();
  expect(screen.getByText("fuel, car")).toBeTruthy();
  fireEvent.click(screen.getByText("Approve"));
  await vi.waitFor(() =>
    expect(decide).toHaveBeenCalledWith("msg_1", "card_1", true, ""),
  );
});

test("edits the arguments before approving", async () => {
  const decide = vi.spyOn(api, "decideCard").mockResolvedValue({} as never);
  render(
    <ApprovalCard
      card={{ ...card, args: { ...card.args, comment: "Shell", fee: 2 } }}
      messageId="msg_1"
    />,
  );
  fireEvent.click(screen.getByText("Edit"));
  fireEvent.change(screen.getByLabelText("Type"), {
    target: { value: "income" },
  });
  fireEvent.change(screen.getByLabelText("Comment"), {
    target: { value: "Shell, refund" },
  });
  // Tags is a list, shown as it is.
  expect(screen.queryByLabelText("Tags")).toBeNull();
  fireEvent.change(screen.getByLabelText("Fee"), { target: { value: "x" } });
  fireEvent.click(screen.getByText("Approve with edits"));
  expect(screen.getByText("Fee must be a number.")).toBeTruthy();
  expect(decide).not.toHaveBeenCalled();
  fireEvent.change(screen.getByLabelText("Fee"), { target: { value: "2.5" } });
  fireEvent.click(screen.getByText("Approve with edits"));
  await vi.waitFor(() =>
    expect(decide).toHaveBeenCalledWith("msg_1", "card_1", true, "", {
      type: "income",
      comment: "Shell, refund",
      fee: 2.5,
    }),
  );
});

test("approving after an edit that changed nothing sends no edits", async () => {
  const decide = vi.spyOn(api, "decideCard").mockResolvedValue({} as never);
  render(<ApprovalCard card={card} messageId="msg_1" />);
  fireEvent.click(screen.getByText("Edit"));
  fireEvent.click(screen.getByText("Approve with edits"));
  await vi.waitFor(() =>
    expect(decide).toHaveBeenCalledWith("msg_1", "card_1", true, ""),
  );
});

test("rejects with a reason", async () => {
  const decide = vi.spyOn(api, "decideCard").mockResolvedValue({} as never);
  render(<ApprovalCard card={card} messageId="msg_1" />);
  fireEvent.click(screen.getByText("Reject…"));
  fireEvent.change(screen.getByPlaceholderText(/Why/), {
    target: { value: "It was a refund" },
  });
  fireEvent.click(screen.getByText("Reject"));
  await vi.waitFor(() =>
    expect(decide).toHaveBeenCalledWith(
      "msg_1",
      "card_1",
      false,
      "It was a refund",
    ),
  );
});

test("a decided card shows the outcome without buttons", () => {
  render(
    <ApprovalCard
      card={{ ...card, status: "done", result: '{"success":true}' }}
      messageId="msg_1"
    />,
  );
  expect(screen.getByText("Recorded")).toBeTruthy();
  expect(screen.getByText('{"success":true}')).toBeTruthy();
  expect(screen.queryByText("Approve")).toBeNull();
});

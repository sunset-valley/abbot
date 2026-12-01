import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { api, type ChoiceCard as Card } from "../api";
import { ChoiceCard } from "./ChoiceCard";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const card: Card = {
  id: "card_1",
  kind: "choice",
  title: "Trip",
  questions: [
    {
      question: "Where?",
      options: [{ label: "Tokyo", description: "Food" }, { label: "Kyoto" }],
    },
    { question: "How long?", options: [{ label: "A week" }, { label: "Two" }] },
  ],
};

test("steps through the questions and sends every answer", async () => {
  const answer = vi.spyOn(api, "answerCard").mockResolvedValue({} as never);
  render(<ChoiceCard card={card} messageId="msg_1" />);
  expect(screen.getByText("Where?")).toBeTruthy();
  expect(screen.getByText("1/2")).toBeTruthy();

  // Picking an option moves on.
  fireEvent.click(screen.getByLabelText(/Kyoto/));
  expect(screen.getByText("How long?")).toBeTruthy();

  // Going back keeps the answer.
  fireEvent.click(screen.getByRole("button", { name: "Previous question" }));
  expect((screen.getByLabelText(/Kyoto/) as HTMLInputElement).checked).toBe(
    true,
  );
  fireEvent.click(screen.getByText("Next"));

  // The last option takes the owner's own words.
  const send = screen.getByText("Send").closest("button")!;
  fireEvent.click(screen.getByLabelText(/Something else/));
  expect(send.disabled).toBe(true);
  fireEvent.change(screen.getByPlaceholderText("Your answer"), {
    target: { value: " Ten days " },
  });
  expect(send.disabled).toBe(false);
  fireEvent.click(send);
  await vi.waitFor(() => expect(answer).toHaveBeenCalled());
  expect(answer).toHaveBeenCalledWith("msg_1", "card_1", [
    { option: 1 },
    { option: 2, other: true, text: "Ten days" },
  ]);
});

test("moves between questions freely before sending", () => {
  const answer = vi.spyOn(api, "answerCard").mockResolvedValue({} as never);
  render(<ChoiceCard card={card} messageId="msg_1" />);
  // The arrows and Next work without an answer, and the dots jump to any
  // question.
  expect(
    screen.getByRole<HTMLButtonElement>("button", { name: "Previous question" })
      .disabled,
  ).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "Next question" }));
  expect(
    screen.getByRole<HTMLButtonElement>("button", { name: "Next question" })
      .disabled,
  ).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "Question 1" }));
  fireEvent.click(screen.getByText("Next"));
  expect(screen.getByText("How long?")).toBeTruthy();
  fireEvent.click(screen.getByLabelText(/Two/));
  fireEvent.click(screen.getByRole("button", { name: "Question 1" }));
  expect(screen.getByText("Where?")).toBeTruthy();
  expect(
    screen.getByRole("button", { name: "Question 2, answered" }),
  ).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: /Question 2/ }));
  expect((screen.getByLabelText(/Two/) as HTMLInputElement).checked).toBe(true);
  // Sending with a question unanswered goes back to it instead.
  fireEvent.click(screen.getByText("Send"));
  expect(answer).not.toHaveBeenCalled();
  expect(screen.getByText("Where?")).toBeTruthy();
});

test("number keys pick options", () => {
  render(<ChoiceCard card={card} messageId="msg_1" />);
  fireEvent.keyDown(screen.getByLabelText(/Tokyo/), { key: "1" });
  expect(screen.getByText("How long?")).toBeTruthy();
  fireEvent.keyDown(screen.getByLabelText(/A week/), { key: "3" });
  expect(screen.getByPlaceholderText("Your answer")).toBeTruthy();
});

test("an answered card shows the answers", () => {
  render(
    <ChoiceCard
      card={{
        ...card,
        answered_at: new Date().toISOString(),
        answers: [
          { option: 1, text: "Kyoto" },
          { option: 2, other: true, text: "Ten days" },
        ],
      }}
      messageId="msg_1"
    />,
  );
  expect(screen.getByText("Answered")).toBeTruthy();
  expect(screen.getByText("Kyoto")).toBeTruthy();
  expect(screen.getByText("Ten days")).toBeTruthy();
  expect(screen.queryByRole("radio")).toBeNull();
});

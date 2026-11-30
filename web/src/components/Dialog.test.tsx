import { act, fireEvent, render, screen } from "@testing-library/react";
import { expect, test } from "vitest";
import { confirmDialog, DialogHost, promptDialog } from "./Dialog";

test("confirm resolves true on OK and false on Cancel", async () => {
  render(<DialogHost />);
  let yes: Promise<boolean> = Promise.resolve(false);
  act(() => {
    yes = confirmDialog("Delete it?", { danger: true });
  });
  fireEvent.click(await screen.findByRole("button", { name: "Delete" }));
  expect(await yes).toBe(true);

  let no: Promise<boolean> = Promise.resolve(true);
  act(() => {
    no = confirmDialog("Again?");
  });
  fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
  expect(await no).toBe(false);
});

test("prompt returns the edited text", async () => {
  render(<DialogHost />);
  let name: Promise<string | null> = Promise.resolve(null);
  act(() => {
    name = promptDialog("Room name", "old");
  });
  const input = await screen.findByRole("textbox");
  fireEvent.change(input, { target: { value: "new" } });
  fireEvent.click(screen.getByRole("button", { name: "OK" }));
  expect(await name).toBe("new");
});

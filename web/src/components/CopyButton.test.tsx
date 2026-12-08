import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { CopyButton } from "./MessageView";

afterEach(() => vi.unstubAllGlobals());

test("says Copied once the text is on the clipboard", async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  render(<CopyButton text={() => "make dev"} label="Copy code" />);

  fireEvent.click(screen.getByRole("button", { name: "Copy code" }));

  expect(writeText).toHaveBeenCalledWith("make dev");
  expect(await screen.findByRole("button", { name: "Copied" })).toBeTruthy();
});

test("stays as it was when the clipboard refuses", async () => {
  const writeText = vi.fn().mockRejectedValue(new Error("denied"));
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  render(<CopyButton text={() => "x"} label="Copy message" />);

  fireEvent.click(screen.getByRole("button", { name: "Copy message" }));
  await Promise.resolve();

  expect(screen.getByRole("button", { name: "Copy message" })).toBeTruthy();
});

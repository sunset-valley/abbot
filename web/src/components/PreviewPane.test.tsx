import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test } from "vitest";
import { PreviewPane } from "./PreviewPane";

const KEY = "bot.preview.ratio";

beforeEach(() => localStorage.clear());
afterEach(cleanup);

function pane() {
  render(
    <div style={{ width: 1000 }}>
      <PreviewPane title="t" label="t" onClose={() => {}}>
        body
      </PreviewPane>
    </div>,
  );
  return screen.getByRole("complementary");
}

const ratio = (el: HTMLElement) => el.style.getPropertyValue("--pane-width");

test("opens at the width the owner last left it", () => {
  localStorage.setItem(KEY, "0.6");
  expect(ratio(pane())).toBe("60.00%");
});

test("leaves a missing or broken value to the CSS default", () => {
  localStorage.setItem(KEY, "nope");
  expect(ratio(pane())).toBe("");
});

test("resizing remembers the new share, double-click forgets it", () => {
  localStorage.setItem(KEY, "0.48");
  const el = pane();
  fireEvent.keyDown(screen.getByRole("separator"), { key: "ArrowLeft" });
  expect(localStorage.getItem(KEY)).toBe("0.5000");
  expect(ratio(el)).toBe("50.00%");
  fireEvent.doubleClick(screen.getByRole("separator"));
  expect(localStorage.getItem(KEY)).toBeNull();
  expect(ratio(el)).toBe("");
});

import { expect, it } from "vitest";
import { usesBrowserOAuth } from "./runtime-login-mode.js";
it("uses browser callbacks on a native Mac only", () => {
  expect(usesBrowserOAuth("darwin")).toBe(true);
  expect(usesBrowserOAuth("linux")).toBe(false);
});

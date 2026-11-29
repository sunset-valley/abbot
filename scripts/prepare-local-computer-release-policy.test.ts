import { expect, it } from "vitest";
import { hasReleaseExecutableMode } from "./prepare-local-computer-release.mjs";

it("requires execute bits on staging files", () => {
  expect(hasReleaseExecutableMode(0o100644)).toBe(false);
  expect(hasReleaseExecutableMode(0o100755)).toBe(true);
});

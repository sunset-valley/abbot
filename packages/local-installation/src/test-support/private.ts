import { stat } from "node:fs/promises";
import { expect } from "vitest";

export async function expectPrivate(
  file: string,
  kind: "file" | "directory" = "file",
): Promise<void> {
  expect((await stat(file)).mode & 0o777).toBe(
    kind === "directory" ? 0o700 : 0o600,
  );
}

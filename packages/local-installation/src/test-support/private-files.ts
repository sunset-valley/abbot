import { chmod, stat } from "node:fs/promises";
import { expect } from "vitest";

export async function expectPrivateFixtureFile(file: string): Promise<void> {
  expect((await stat(file)).mode & 0o777).toBe(0o600);
}

export async function shareFixtureFile(file: string): Promise<void> {
  await chmod(file, 0o644);
}

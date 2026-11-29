import { mkdtemp, rm, writeFile } from "node:fs/promises";
import path from "node:path";
import { tmpdir } from "node:os";
import { it, expect } from "vitest";
import { readSetupChoice, writeSetupChoice } from "./setup-selection.js";
import type { Instance } from "./instance.js";
import type { SetupChoice } from "./setup-plan.js";
it("round trips only the exact selected mode in private instance state", async () => {
  const root = await mkdtemp(path.join(tmpdir(), "setup-choice-"));
  try {
    const instance = { root } as Instance;
    expect(await readSetupChoice(instance)).toBeUndefined();
    for (const choice of ["codex", "claude", "pi"] as const) {
      await writeSetupChoice(instance, choice);
      expect(await readSetupChoice(instance)).toBe(choice);
    }
    await writeFile(
      path.join(root, "setup-choice.json"),
      JSON.stringify({ runtime: "codex" }),
      { mode: 0o600 },
    );
    await expect(readSetupChoice(instance)).rejects.toThrow();
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

it("reads a choice saved by a release with local models as Pi", async () => {
  const root = await mkdtemp(path.join(tmpdir(), "setup-choice-"));
  try {
    await writeFile(
      path.join(root, "setup-choice.json"),
      JSON.stringify({ choice: "local-models" }),
      { mode: 0o600 },
    );
    expect(await readSetupChoice({ root })).toBe("pi");
    const retired: string = "local-models";
    await expect(
      writeSetupChoice({ root } as Instance, retired as SetupChoice),
    ).rejects.toThrow("Invalid setup choice");
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

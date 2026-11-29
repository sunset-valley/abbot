import { realpathSync } from "node:fs";
import { tmpdir } from "node:os";
import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    include: ["src/**/*.test.ts"],
    testTimeout: 5_000,
    maxWorkers: 2,
    // macOS can return a symlinked temporary directory.
    env: { TMPDIR: realpathSync(tmpdir()) },
  },
});

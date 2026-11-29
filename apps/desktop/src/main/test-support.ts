import { mkdtempSync, symlinkSync } from "node:fs";
import { chmod, readdir, rm } from "node:fs/promises";
import os from "node:os";
import path from "node:path";

import { afterEach, vi } from "vitest";

import { ConfigStore, type DesktopConfig } from "./config.js";
import type { Logger } from "./log.js";
import { EventBus, ModuleHost, type Module } from "./modules.js";

export const silentLog: Logger = {
  info: () => {},
  warn: () => {},
  error: () => {},
};

const tempDirectories: string[] = [];

async function reopenForRemoval(directory: string): Promise<void> {
  await chmod(directory, 0o700).catch(() => undefined);
  const entries = await readdir(directory, { withFileTypes: true }).catch(
    () => [],
  );
  await Promise.all(
    entries.map(async (entry) => {
      if (entry.isSymbolicLink()) return;
      const child = path.join(directory, entry.name);
      if (entry.isDirectory()) await reopenForRemoval(child);
    }),
  );
}

afterEach(async () => {
  await Promise.all(
    tempDirectories.splice(0).map(async (directory) => {
      try {
        await rm(directory, { recursive: true, force: true, maxRetries: 5 });
      } catch (error) {
        const code = (error as NodeJS.ErrnoException).code;
        if (code !== "EACCES" && code !== "EPERM") throw error;
        // Verified localmodels kits are sealed read-only; reopen before cleanup.
        await reopenForRemoval(directory);
        await rm(directory, { recursive: true, force: true, maxRetries: 5 });
      }
    }),
  );
});

export function tempDirectory(): string {
  const directory = mkdtempSync(path.join(os.tmpdir(), "desktop-test-"));
  tempDirectories.push(directory);
  return directory;
}

/**
 * Places the running Node.js at a simulated runtime's binary path. The runtime
 * keeps its target layout, but the installer stub runs on the host.
 */
export function fixtureNode(binary: string): void {
  symlinkSync(process.execPath, binary);
}

/**
 * Waits for state the installer stub's real subprocess reports. Subprocesses
 * can take longer under load.
 */
export function waitForInstaller<T>(check: () => T): Promise<T> {
  return vi.waitFor(check, { timeout: 5_000 });
}

export const testHost = (
  modules: readonly Module[],
  defaults: Partial<DesktopConfig> = {},
  bus = new EventBus(),
): ModuleHost =>
  new ModuleHost(modules, {
    config: new ConfigStore(
      path.join(tempDirectory(), "config.json"),
      defaults,
    ),
    log: silentLog,
    bus,
  });

export const stubModule = (name: string, dependsOn: string[] = []): Module => ({
  name,
  dependsOn,
  start: async () => {},
  stop: async () => {},
});

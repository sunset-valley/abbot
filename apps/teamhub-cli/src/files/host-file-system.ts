import { constants } from "node:fs";
import { copyFile, link, open, rename } from "node:fs/promises";

export async function syncHostDirectory(directory: string): Promise<void> {
  const handle = await open(directory, constants.O_RDONLY);
  try {
    await handle.sync();
  } finally {
    await handle.close();
  }
}

/** Atomically replaces target with source after the caller's last check. */
export async function replaceHostFile(
  source: string,
  target: string,
  beforeReplace?: () => Promise<void>,
): Promise<void> {
  await beforeReplace?.();
  await rename(source, target);
}

/**
 * Installs source at target and refuses an existing target with EEXIST.
 * exFAT/FAT32 volumes and some network shares lack hard links, so any other
 * link failure falls back to an exclusive copy. That copy is not atomic: a
 * crash mid-copy can leave a partial target, but an existing target is still
 * never replaced.
 */
export async function createHostFileExclusive(
  source: string,
  target: string,
): Promise<void> {
  try {
    await link(source, target);
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === "EEXIST") throw error;
    await copyFile(source, target, constants.COPYFILE_EXCL);
  }
}

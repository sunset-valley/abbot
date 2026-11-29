import { rename, rm } from "node:fs/promises";

export interface RenameOptions {
  readonly signal?: AbortSignal;
  readonly rename?: (from: string, to: string) => Promise<void>;
}

// Renames `from` to `to` unless the caller was cancelled first, so a
// cancelled installation never publishes the file it was preparing.
export async function renameUnlessCancelled(
  from: string,
  to: string,
  options: RenameOptions = {},
): Promise<void> {
  options.signal?.throwIfAborted();
  await (options.rename ?? rename)(from, to);
}

// Deletes a file or folder if present. Node retries EBUSY and EPERM itself
// with a growing delay, about 11 s in all.
export function removeRetrying(target: string): Promise<void> {
  return rm(target, {
    recursive: true,
    force: true,
    maxRetries: 10,
    retryDelay: 200,
  });
}

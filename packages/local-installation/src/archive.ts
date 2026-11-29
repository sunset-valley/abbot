import { createReadStream } from "node:fs";
import path from "node:path";
import { pipeline } from "node:stream/promises";
import { createZstdDecompress } from "node:zlib";
import { x as extractTar } from "tar";

export interface ExtractArchiveFallbackOptions {
  strip?: number;
  signal?: AbortSignal;
}

/**
 * Pure-Node fallback extractor used when system tar is absent, such as on
 * minimal Linux images. Supports verified .tar, .tar.gz/.tgz, and .tar.zst.
 */
export async function extractArchiveFallback(
  file: string,
  directory: string,
  options: ExtractArchiveFallbackOptions = {},
): Promise<void> {
  const { strip = 0, signal } = options;
  signal?.throwIfAborted();
  const lower = path.basename(file).toLowerCase();
  if (lower.endsWith(".tar.zst") || lower.endsWith(".tzst")) {
    await pipeline(
      createReadStream(file, { signal }),
      createZstdDecompress(),
      extractTar({ cwd: directory, strip, strict: true }),
      { signal },
    );
    return;
  }
  if (
    lower.endsWith(".tar.gz") ||
    lower.endsWith(".tgz") ||
    lower.endsWith(".tar")
  ) {
    await pipeline(
      createReadStream(file, { signal }),
      extractTar({ cwd: directory, strip, strict: true }),
      { signal },
    );
    return;
  }
  throw new Error(`Unsupported archive format: ${path.basename(file)}`);
}

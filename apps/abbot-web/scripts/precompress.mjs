// Writes .br and .gz twins of text assets in dist/ so the static host can
// serve them pre-compressed. `--skip-precompress` (used by the loopback
// desktop runtime) makes this a no-op.
import { readdir, readFile, stat, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { brotliCompressSync, constants, gzipSync } from "node:zlib";

const dist = fileURLToPath(new URL("../dist", import.meta.url));
const compressible = /\.(?:html|js|mjs|css|svg|json|md|txt|map|wasm)$/u;

async function* walk(dir) {
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) yield* walk(path);
    else yield path;
  }
}

if (!process.argv.includes("--skip-precompress")) {
  let count = 0;
  for await (const file of walk(dist)) {
    if (!compressible.test(file)) continue;
    if ((await stat(file)).size < 1024) continue;
    const body = await readFile(file);
    await writeFile(
      `${file}.br`,
      brotliCompressSync(body, {
        params: { [constants.BROTLI_PARAM_QUALITY]: 11 },
      }),
    );
    await writeFile(`${file}.gz`, gzipSync(body, { level: 9 }));
    count += 1;
  }
  process.stdout.write(`precompressed ${count} files\n`);
}

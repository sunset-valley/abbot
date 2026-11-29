import { createHash } from "node:crypto";
import {
  link,
  mkdir,
  mkdtemp,
  realpath,
  rm,
  symlink,
  writeFile,
} from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import {
  createHostTeamHubWorkingCopyStateFiles,
  createHostTeamHubWorkspaceFiles,
} from "./teamhub-workspace-files.js";

const RECORD = `${"b".repeat(64)}.json`;

const roots: string[] = [];
const sha = (value: string) => createHash("sha256").update(value).digest("hex");
afterEach(async () => {
  await Promise.all(
    roots.splice(0).map((root) => rm(root, { recursive: true, force: true })),
  );
});
async function fixture() {
  const root = await realpath(
    await mkdtemp(path.join(os.tmpdir(), "teamhub-native-files-")),
  );
  roots.push(root);
  const workspace = path.join(root, "Café space");
  await mkdir(workspace);
  const input = {
    workspacePath: workspace,
    runtimeWorkspacePath: workspace,
    readOnlyPaths: ["documents"],
    signal: new AbortController().signal,
  };
  return {
    root,
    workspace,
    input,
    files: createHostTeamHubWorkspaceFiles(input),
  };
}

describe("native TeamHub workspace paths", () => {
  it("installs, replaces and persists working-copy records on the native filesystem", async () => {
    const f = await fixture();
    const relative = f.files.normalize(
      path.join(f.workspace, "Résumé result.txt"),
    );
    await f.files.install(relative, Buffer.from("first"), null);
    await f.files.install(relative, Buffer.from("second"), sha("first"));
    expect(await f.files.read(relative)).toMatchObject({
      content: Buffer.from("second"),
    });
    await expect(
      f.files.install(relative, Buffer.from("third"), sha("first")),
    ).rejects.toMatchObject({ code: "file_changed" });
    const state = createHostTeamHubWorkingCopyStateFiles({
      ...f.input,
      namespace: "fixture",
    });
    await state.write(RECORD, Buffer.from('{"operation_id":"fixture"}'));
    expect(Buffer.from((await state.read(RECORD, 4096))!).toString()).toBe(
      '{"operation_id":"fixture"}',
    );
    expect(await state.read(`${"c".repeat(64)}.json`, 4096)).toBeNull();
  });

  it("rejects recovery hard links and workspace directory links", async () => {
    const f = await fixture();
    const outside = path.join(f.root, "outside.txt");
    await writeFile(outside, "outside");
    const state = createHostTeamHubWorkingCopyStateFiles({
      ...f.input,
      namespace: "fixture",
    });
    await state.ensure();
    await link(outside, path.join(state.key, RECORD));
    await expect(state.read(RECORD, 4096)).rejects.toMatchObject({
      code: "state_unavailable",
    });
    await symlink(f.root, path.join(f.workspace, "escape"));
    await expect(f.files.read("escape/outside.txt")).rejects.toMatchObject({
      code: "invalid_path",
    });
    await expect(
      f.files.install("escape/new.txt", Buffer.from("bad"), null),
    ).rejects.toMatchObject({ code: "invalid_path" });
  });

  it("rejects a linked metadata directory", async () => {
    const f = await fixture();
    await symlink(f.root, path.join(f.workspace, ".teamhub"));
    const state = createHostTeamHubWorkingCopyStateFiles({ ...f.input });
    await expect(state.ensure()).rejects.toMatchObject({
      code: "state_unavailable",
    });
  });
});

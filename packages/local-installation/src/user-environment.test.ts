import {
  chmod,
  mkdir,
  mkdtemp,
  readFile,
  stat,
  writeFile,
} from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { parseEnv } from "node:util";
import { describe, expect, it } from "vitest";
import type { Instance } from "./instance.js";
import {
  adoptUserEnvironment,
  readUserEnvironment,
  userEnvironmentFile,
  updateUserKeys,
  userEnvironmentPending,
} from "./user-environment.js";

const root = () => mkdtemp(path.join(tmpdir(), "linger-user-env-"));

describe("readUserEnvironment", () => {
  it("creates a private commented template once and never rewrites it", async () => {
    const directory = await root();
    expect(await readUserEnvironment(directory)).toEqual({});
    const file = userEnvironmentFile(directory);
    const template = await readFile(file, "utf8");
    expect(parseEnv(template)).toEqual({
      COMPOSIO_API_KEY: "",
      TZ: "",
    });
    expect((await stat(file)).mode & 0o777).toBe(0o600);
    await writeFile(file, "COMPOSIO_API_KEY=' composio '\n");
    expect(await readUserEnvironment(directory)).toEqual({
      COMPOSIO_API_KEY: "composio",
    });
    expect(await readFile(file, "utf8")).toBe(
      "COMPOSIO_API_KEY=' composio '\n",
    );
  });

  it.each([
    "SONIOX_API_KEY=\nXAI_API_KEY=\n",
    "SONIOX_API_KEY=soniox\nXAI_API_KEY=xai\n",
  ])("ignores retired voice keys %j without a warning", async (voice) => {
    const directory = await root();
    await writeFile(userEnvironmentFile(directory), `${voice}TZ=UTC\n`, {
      mode: 0o600,
    });
    const warnings: string[] = [];
    expect(
      await readUserEnvironment(directory, (message) => warnings.push(message)),
    ).toEqual({ TZ: "UTC" });
    expect(warnings).toEqual([]);
  });

  it("ignores installer-managed and unknown names with a warning naming only the variable", async () => {
    const directory = await root();
    await writeFile(
      userEnvironmentFile(directory),
      "LINGER_SECRET_SEED=override\nLINGER_HTTP_PORT=1\nTZ=UTC\n",
      { mode: 0o600 },
    );
    const warnings: string[] = [];
    expect(
      await readUserEnvironment(directory, (message) => warnings.push(message)),
    ).toEqual({ TZ: "UTC" });
    expect(warnings).toHaveLength(2);
    expect(warnings.join("\n")).toContain("LINGER_SECRET_SEED");
    expect(warnings.join("\n")).not.toContain("override");
  });

  it("refuses a file others can read and says how to fix it", async () => {
    const directory = await root();
    const file = userEnvironmentFile(directory);
    await writeFile(file, "TZ=UTC\n");
    await chmod(file, 0o644);
    await expect(readUserEnvironment(directory)).rejects.toThrow(/chmod 600/);
  });
});

describe("userEnvironmentPending", () => {
  it("compares user.env with the configuration the services started with", async () => {
    const directory = await root();
    const instance = { root: directory, mode: "source-native" } as Instance;
    expect(await userEnvironmentPending(instance)).toBe(true);
    await writeFile(
      path.join(directory, "native.env"),
      "LOCAL_ENV_FILE='x'\nCOMPOSIO_API_KEY='composio'\n",
      { mode: 0o600 },
    );
    await writeFile(
      userEnvironmentFile(directory),
      "COMPOSIO_API_KEY=composio\n",
      { mode: 0o600 },
    );
    expect(await userEnvironmentPending(instance)).toBe(false);
    // A retired voice key left in user.env does not ask for a restart.
    await writeFile(
      userEnvironmentFile(directory),
      "COMPOSIO_API_KEY=composio\nSONIOX_API_KEY=old\n",
    );
    expect(await userEnvironmentPending(instance)).toBe(false);
    await writeFile(userEnvironmentFile(directory), "COMPOSIO_API_KEY=\n");
    expect(await userEnvironmentPending(instance)).toBe(true);
    await writeFile(
      userEnvironmentFile(directory),
      "COMPOSIO_API_KEY=composio\nTZ=UTC\n",
    );
    expect(await userEnvironmentPending(instance)).toBe(true);
  });

  it("reads native.env for a native instance", async () => {
    const directory = await root();
    const instance = { root: directory, mode: "source-native" } as Instance;
    await writeFile(path.join(directory, "native.env"), "TZ='UTC'\n", {
      mode: 0o600,
    });
    await writeFile(userEnvironmentFile(directory), "TZ=UTC\n", {
      mode: 0o600,
    });
    expect(await userEnvironmentPending(instance)).toBe(false);
  });
});

describe("adoptUserEnvironment", () => {
  it("moves allowed keys into user.env, keeps keys it already sets and deletes the old file", async () => {
    const home = await root();
    const instanceRoot = path.join(home, "instances", "desktop");
    const legacy = path.join(home, "source.env");
    await writeFile(
      legacy,
      "COMPOSIO_API_KEY=composio\nTZ=Europe/Paris\nTEAMHUB_SECRET_ENCRYPTION_KEY=other\nSONIOX_API_KEY=old-soniox\n",
    );
    const ignored: string[][] = [];
    expect(
      await adoptUserEnvironment(instanceRoot, legacy, (names) =>
        ignored.push(names),
      ),
    ).toEqual(["COMPOSIO_API_KEY", "TZ"]);
    // Only the names of what it leaves behind, never the values.
    expect(ignored).toEqual([
      ["SONIOX_API_KEY", "TEAMHUB_SECRET_ENCRYPTION_KEY"],
    ]);
    await expect(stat(legacy)).rejects.toMatchObject({ code: "ENOENT" });
    expect(await readUserEnvironment(instanceRoot)).toEqual({
      COMPOSIO_API_KEY: "composio",
      TZ: "Europe/Paris",
    });
    const contents = await readFile(userEnvironmentFile(instanceRoot), "utf8");
    expect(contents).not.toContain("TEAMHUB_SECRET_ENCRYPTION_KEY");
    expect(contents).toContain("# Your own keys");
    expect(contents).toContain(
      "# Connected apps such as Gmail, GitHub and Slack (Composio).\nCOMPOSIO_API_KEY='composio'\n",
    );
    expect(contents).toContain(
      "# Time zone of the services, for example America/New_York.\nTZ='Europe/Paris'\n",
    );
    expect(contents).not.toContain("SONIOX_API_KEY");
    expect(contents.match(/^COMPOSIO_API_KEY=/gm)).toHaveLength(1);
    expect(contents.match(/^TZ=/gm)).toHaveLength(1);

    await writeFile(legacy, "TZ=older\n");
    expect(await adoptUserEnvironment(instanceRoot, legacy)).toEqual([]);
    expect(await readUserEnvironment(instanceRoot)).toMatchObject({
      TZ: "Europe/Paris",
    });
  });

  it("does nothing without the old file", async () => {
    const home = await root();
    const instanceRoot = path.join(home, "instances", "desktop");
    expect(
      await adoptUserEnvironment(instanceRoot, path.join(home, "missing.env")),
    ).toEqual([]);
    await expect(stat(instanceRoot)).rejects.toMatchObject({ code: "ENOENT" });
  });

  it.each([
    "COMPOSIO_API_KEY=\nCOMPOSIO_API_KEY=\n",
    'COMPOSIO_API_KEY=\nexport COMPOSIO_API_KEY=""\n',
    'COMPOSIO_API_KEY=\n COMPOSIO_API_KEY = ""\n',
  ])(
    "keeps adopted keys effective after empty assignments %j",
    async (empty) => {
      const directory = await root();
      const legacy = path.join(directory, "source.env");
      const file = userEnvironmentFile(directory);
      await writeFile(file, `${empty}TZ=UTC\n# Kept configuration\n`, {
        mode: 0o600,
      });
      await writeFile(legacy, "COMPOSIO_API_KEY=migrated-composio\n", {
        mode: 0o600,
      });
      expect(await adoptUserEnvironment(directory, legacy)).toEqual([
        "COMPOSIO_API_KEY",
      ]);
      expect(await readUserEnvironment(directory)).toEqual({
        COMPOSIO_API_KEY: "migrated-composio",
        TZ: "UTC",
      });
      expect(await readFile(file, "utf8")).toBe(
        "COMPOSIO_API_KEY='migrated-composio'\nTZ=UTC\n# Kept configuration\n",
      );
      await expect(stat(legacy)).rejects.toMatchObject({ code: "ENOENT" });
    },
  );
});

describe("updateUserKeys", () => {
  it.each([
    "COMPOSIO_API_KEY=old\nCOMPOSIO_API_KEY=later\n",
    "COMPOSIO_API_KEY=old\nexport COMPOSIO_API_KEY=later\n",
    "COMPOSIO_API_KEY=old\n COMPOSIO_API_KEY = 'later'\n",
  ])(
    "replaces and clears every effective assignment in %j",
    async (assignments) => {
      const directory = path.join(await root(), "instance");
      await mkdir(directory);
      const file = userEnvironmentFile(directory);
      await writeFile(file, `# Keep this comment\n${assignments}TZ=UTC\n`, {
        mode: 0o600,
      });
      await updateUserKeys(directory, { COMPOSIO_API_KEY: "replacement" });
      expect(await readUserEnvironment(directory)).toEqual({
        COMPOSIO_API_KEY: "replacement",
        TZ: "UTC",
      });
      expect(await readFile(file, "utf8")).not.toContain("later");
      expect(
        (await readFile(file, "utf8")).match(/^COMPOSIO_API_KEY=/gm),
      ).toHaveLength(1);
      expect(await updateUserKeys(directory, { COMPOSIO_API_KEY: "" })).toEqual(
        [],
      );
      expect(await readUserEnvironment(directory)).toEqual({ TZ: "UTC" });
      expect(await readFile(file, "utf8")).toContain("# Keep this comment");
      expect(
        (await readFile(file, "utf8")).match(/^COMPOSIO_API_KEY=/gm),
      ).toHaveLength(1);
    },
  );

  it("keeps comments and CRLF line endings while removing duplicate assignments", async () => {
    const directory = path.join(await root(), "instance");
    await mkdir(directory);
    const file = userEnvironmentFile(directory);
    await writeFile(
      file,
      '# API key\r\nCOMPOSIO_API_KEY=old\r\n# Keep this comment\r\nexport COMPOSIO_API_KEY="later"\r\nTZ=UTC\r\n',
      { mode: 0o600 },
    );
    await updateUserKeys(directory, { COMPOSIO_API_KEY: "replacement" });
    expect(await readFile(file, "utf8")).toBe(
      "# API key\r\nCOMPOSIO_API_KEY=replacement\r\n# Keep this comment\r\nTZ=UTC\r\n",
    );
    expect(await readUserEnvironment(directory)).toEqual({
      COMPOSIO_API_KEY: "replacement",
      TZ: "UTC",
    });
  });

  it("appends an absent key after existing settings without a final newline", async () => {
    const directory = path.join(await root(), "instance");
    await mkdir(directory);
    const file = userEnvironmentFile(directory);
    await writeFile(file, "# Keep this comment\nTZ=UTC", { mode: 0o600 });
    await updateUserKeys(directory, { COMPOSIO_API_KEY: "replacement" });
    expect(await readFile(file, "utf8")).toBe(
      "# Keep this comment\nTZ=UTC\nCOMPOSIO_API_KEY=replacement\n",
    );
    expect(await readUserEnvironment(directory)).toEqual({
      COMPOSIO_API_KEY: "replacement",
      TZ: "UTC",
    });
  });

  it("saves keys owner-only before the instance exists and keeps the rest of the file", async () => {
    const directory = path.join(await root(), "instances", "desktop");
    expect(
      await updateUserKeys(directory, { COMPOSIO_API_KEY: "composio-1" }),
    ).toEqual(["COMPOSIO_API_KEY"]);
    const file = userEnvironmentFile(directory);
    expect((await stat(file)).mode & 0o777).toBe(0o600);
    expect((await stat(directory)).mode & 0o777).toBe(0o700);
    // The template's comments and other names stay.
    expect(await readFile(file, "utf8")).toContain("# Time zone");
    await writeFile(
      file,
      (await readFile(file, "utf8")).replace("TZ=", "TZ=Asia/Tokyo"),
    );
    expect(
      await updateUserKeys(directory, { COMPOSIO_API_KEY: "composio-2" }),
    ).toEqual(["COMPOSIO_API_KEY"]);
    expect(await updateUserKeys(directory, { COMPOSIO_API_KEY: "" })).toEqual(
      [],
    );
    expect(await readUserEnvironment(directory)).toEqual({
      TZ: "Asia/Tokyo",
    });
  });

  it("rejects unknown names and values that would break env files, never echoing them", async () => {
    const directory = await root();
    for (const changes of [
      { LINGER_SECRET_SEED: "x" },
      { TZ: "UTC" },
      // Retired voice keys are no longer set from the setup page.
      { SONIOX_API_KEY: "soniox" },
      { XAI_API_KEY: "xai" },
      { COMPOSIO_API_KEY: "two words" },
      { COMPOSIO_API_KEY: "a\nTZ=b" },
      { COMPOSIO_API_KEY: "x".repeat(513) },
      { COMPOSIO_API_KEY: 1 },
    ])
      await expect(
        updateUserKeys(directory, changes as never),
      ).rejects.toThrow();
    await expect(
      updateUserKeys(directory, { COMPOSIO_API_KEY: "secret value" }),
    ).rejects.toThrow(/^COMPOSIO_API_KEY is not a valid key$/);
  });
});

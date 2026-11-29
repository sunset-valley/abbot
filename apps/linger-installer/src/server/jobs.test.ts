import { expect, test, afterEach, vi } from "vitest";
import { mkdtemp, rm, readFile, stat, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { JobManager } from "./jobs.js";
import { privateWrite } from "./storage.js";
// Windows reports 0666 for every writable file; its private access is the
// DACL that the Windows private-path tests check.
const posixModes = process.platform !== "win32";
const cleanup: Array<() => Promise<unknown>> = [];
afterEach(async () => {
  for (const fn of cleanup.splice(0).reverse()) await fn();
});
async function setup(run: ConstructorParameters<typeof JobManager>[1]) {
  const dir = await mkdtemp(path.join(tmpdir(), "installer-jobs-"));
  cleanup.push(() => rm(dir, { force: true, recursive: true }));
  const jobs = new JobManager(dir, run);
  await jobs.load();
  return { jobs, dir };
}
const input = {
  instance: "default",
  password: "private-password-not-logged",
  model: {
    baseUrl: "https://example.test/v1",
    model: "test",
    apiKey: "secret-api-key",
  },
};
test("the live completed job hands off runtime paths without retaining them in job history", async () => {
  const runtime = {
    setupChoice: "pi" as const,
    environment: { LINGER_PI_PATH: "/managed/pi" },
  };
  const { jobs, dir } = await setup(
    async (_input, _signal, _emit, publishRuntime) => {
      publishRuntime?.(runtime);
      return { code: 0, state: "ready", message: "Ready" };
    },
  );
  const job = await jobs.start(input);
  await jobs.wait(job.id);
  expect(jobs.get(job.id)?.runtime).toEqual(runtime);
  expect(jobs.list()[0]?.runtime).toBeUndefined();
  expect(
    await readFile(path.join(dir, job.id + ".json"), "utf8"),
  ).not.toContain("/managed/pi");
});

test("dependency preparation can run while product installation awaits runtime and deduplicates independently", async () => {
  const { jobs } = await setup(async (value) =>
    value.preparation
      ? { code: 0, state: "ready", message: "Codex installed" }
      : { code: 4, state: "action_required", message: "Configure a runtime" },
  );
  const install = await jobs.start(input);
  await jobs.wait(install.id);
  const prepared = await jobs.start({
    instance: "default",
    preparation: "codex",
  });
  expect(prepared.id).not.toBe(install.id);
  expect(prepared.preparation).toBe("codex");
  await jobs.wait(prepared.id);
  expect(jobs.get(prepared.id)?.state).toBe("succeeded");
  expect(jobs.get(install.id)?.state).toBe("waiting_user");
});
test("late log events after a terminal state do not overwrite job message or stage", async () => {
  let emitLate!: Parameters<ConstructorParameters<typeof JobManager>[1]>[2];

  const { jobs } = await setup(async (value, _signal, emit) => {
    emitLate = emit;
    emit({ kind: "stage", stage: "runtime", message: "Installing runtime" });
    if (value.instance === "ok") {
      return { code: 0, state: "ready", message: "Install succeeded" };
    }
    return { code: 5, state: "failed", message: "Terminal failure reason" };
  });

  const failed = await jobs.start({ ...input, instance: "fail" });
  await jobs.wait(failed.id);
  emitLate({
    kind: "log",
    stage: "services",
    message: "late parallel log line",
  });
  expect(jobs.get(failed.id)?.state).toBe("failed");
  expect(jobs.get(failed.id)?.stage).toBe("runtime");
  expect(jobs.get(failed.id)?.message).toBe("Terminal failure reason");

  const succeeded = await jobs.start({ ...input, instance: "ok" });
  await jobs.wait(succeeded.id);
  emitLate({
    kind: "log",
    stage: "images",
    message: "another late parallel log line",
  });
  expect(jobs.get(succeeded.id)?.state).toBe("succeeded");
  expect(jobs.get(succeeded.id)?.stage).toBe("runtime");
  expect(jobs.get(succeeded.id)?.message).toBe("Install succeeded");
});

test("runtime model keys are removed from persisted events and job snapshots", async () => {
  const { jobs, dir } = await setup(async (_value, _signal, emit) => {
    emit({ kind: "log", message: "provider said runtime-private-key" });
    return { code: 5, state: "failed", message: "runtime-private-key" };
  });
  const job = await jobs.start({
    instance: "default",
    runtimeModel: {
      baseUrl: "https://example.test/v1",
      model: "x",
      apiKey: "runtime-private-key",
    },
  });
  await jobs.wait(job.id);
  expect(
    await readFile(path.join(dir, job.id + ".json"), "utf8"),
  ).not.toContain("runtime-private-key");
});
test("duplicate starts return current job and task survives subscriber disconnect", async () => {
  let release!: () => void;
  let count = 0;
  const { jobs } = await setup(async (_input, _signal, emit) => {
    count++;
    emit({
      kind: "stage",
      stage: "images",
      state: "running",
      message: "working",
    });
    await new Promise<void>((resolve) => {
      release = resolve;
    });
    return { state: "ready", code: 0, message: "Complete" };
  });
  const first = await jobs.start(input);
  cleanup.push(async () => {
    release?.();
    await jobs.wait(first.id);
  });
  const second = await jobs.start(input);
  expect(second.id).toBe(first.id);
  await new Promise((resolve) => setTimeout(resolve, 20));
  expect(count).toBe(1);
  release();
  await jobs.wait(first.id);
  expect(jobs.get(first.id)?.state).toBe("succeeded");
});
test("public snapshots/events remove secrets and restart marks pending job interrupted", async () => {
  const { jobs, dir } = await setup(async (_input, _signal, emit) => {
    emit({ kind: "log", message: `${input.password} ${input.model.apiKey}` });
    await new Promise(() => {});
  });
  const job = await jobs.start(input);
  await new Promise((resolve) => setTimeout(resolve, 30));
  const raw =
    JSON.stringify(jobs.get(job.id)) + JSON.stringify(jobs.replay(job.id, 0));
  expect(raw).not.toContain(input.password);
  expect(raw).not.toContain(input.model.apiKey);
  const saved = await readFile(path.join(dir, `${job.id}.json`), "utf8");
  expect(saved).not.toContain(input.password);
  if (posixModes)
    expect((await stat(path.join(dir, `${job.id}.json`))).mode & 0o777).toBe(
      0o600,
    );
  const restarted = new JobManager(dir, async () => {});
  await restarted.load();
  expect(restarted.get(job.id)?.state).toBe("interrupted");
});
test("bounded replay returns snapshot when cursor predates retained events", async () => {
  const { jobs } = await setup(async (_input, _signal, emit) => {
    for (let i = 0; i < 550; i++) emit({ kind: "log", message: `event ${i}` });
    return { state: "ready", code: 0, message: "Done" };
  });
  const job = await jobs.start(input);
  await jobs.wait(job.id);
  const events = jobs.replay(job.id, 1);
  expect(events[0]?.kind).toBe("snapshot");
  expect(events[0]?.job?.state).toBe("succeeded");
  expect(jobs.replay(job.id, job.lastSequence).length).toBeLessThanOrEqual(501);
});

test("cancel waits through account mutation and stops at the next safe stage", async () => {
  let next!: () => void;
  let signal!: AbortSignal;
  const { jobs } = await setup(async (_input, current, emit) => {
    signal = current;
    emit({
      kind: "stage",
      stage: "account",
      state: "running",
      message: "Creating account",
    });
    await new Promise<void>((resolve) => {
      next = resolve;
    });
    emit({
      kind: "stage",
      stage: "runtime",
      state: "running",
      message: "Checking tools",
    });
    current.throwIfAborted();
  });
  const job = await jobs.start({ instance: "default" });
  await new Promise((resolve) => setTimeout(resolve, 10));
  const canceled = await jobs.cancel(job.id);
  expect(canceled?.state).toBe("waiting_user");
  expect(signal.aborted).toBe(false);
  next();
  await jobs.wait(job.id);
  expect(jobs.get(job.id)?.state).toBe("canceled");
});
test("waiting-user jobs retry by rechecking and can be canceled after their operation settles", async () => {
  let runs = 0;
  const { jobs } = await setup(async () => {
    runs++;
    return {
      state: "action_required",
      code: 4,
      message: "Sign in to the model tool",
    };
  });
  const first = await jobs.start({ instance: "default" });
  await jobs.wait(first.id);
  expect(jobs.get(first.id)?.state).toBe("waiting_user");
  const retried = await jobs.retry(first.id);
  await jobs.wait(retried!.id);
  expect(runs).toBe(2);
  expect((await jobs.cancel(retried!.id))?.state).toBe("canceled");
});

test("a new start replaces a job waiting for the person and checks again", async () => {
  let runs = 0;
  const { jobs, dir } = await setup(async () => {
    runs++;
    return runs === 1
      ? {
          state: "action_required",
          code: 4,
          message: "Choose a Harness",
          details: { code: "SETUP_SELECTION_REQUIRED" },
        }
      : { state: "ready", code: 0, message: "Complete" };
  });
  const first = await jobs.start({ instance: "default" });
  await jobs.wait(first.id);
  expect(jobs.get(first.id)?.state).toBe("waiting_user");
  // Also after a restart, which keeps a wait for the person as it was.
  const restarted = new JobManager(dir, async () => {
    runs++;
    return { state: "ready", code: 0, message: "Complete" };
  });
  await restarted.load();
  expect(restarted.get(first.id)?.state).toBe("waiting_user");
  const second = await restarted.start({ instance: "default" });
  expect(second.id).not.toBe(first.id);
  await restarted.wait(second.id);
  expect(restarted.get(first.id)?.state).toBe("canceled");
  expect(restarted.get(second.id)?.state).toBe("succeeded");
  expect(runs).toBe(2);
});

test("concurrent starts replace a waiting job with one new job", async () => {
  let runs = 0;
  const { jobs } = await setup(async () => {
    runs++;
    return runs === 1
      ? {
          state: "action_required",
          code: 4,
          message: "Choose a Harness",
          details: { code: "SETUP_SELECTION_REQUIRED" },
        }
      : { state: "ready", code: 0, message: "Complete" };
  });
  const first = await jobs.start({ instance: "default" });
  await jobs.wait(first.id);
  const [a, b] = await Promise.all([
    jobs.start({ instance: "default" }),
    jobs.start({ instance: "default" }),
  ]);
  expect(a.id).not.toBe(first.id);
  expect(b.id).toBe(a.id);
  await jobs.wait(a.id);
  expect(runs).toBe(2);
  expect(jobs.get(a.id)?.state).toBe("succeeded");
});

// A run that keeps working on the first choice until it is stopped, as a
// runtime download does, and finishes any later one.
function switchingRun() {
  const runs: Array<string | undefined> = [];
  const signals: AbortSignal[] = [];
  let firstEnded = false;
  const startedAfterFirstEnded: boolean[] = [];
  const run: ConstructorParameters<typeof JobManager>[1] = async (
    input,
    signal,
    emit,
  ) => {
    runs.push(input.setupChoice);
    signals.push(signal);
    if (runs.length === 1) {
      emit({
        kind: "stage",
        stage: "runtime",
        state: "running",
        message:
          input.setupChoice === "pi"
            ? "Installing Pi…"
            : "Installing the runtime…",
        progress: { completed: 232, total: 16_100, unit: "bytes" },
      });
      await new Promise<void>((_resolve, reject) =>
        signal.addEventListener("abort", () =>
          // Stopping takes a moment; the next choice waits for it.
          setTimeout(() => {
            firstEnded = true;
            reject(signal.reason);
          }, 20),
        ),
      );
    }
    startedAfterFirstEnded.push(firstEnded);
    return { state: "ready", code: 0, message: "Complete" };
  };
  return { run, runs, signals, startedAfterFirstEnded };
}

test("choosing another runtime stops the running job instead of following it", async () => {
  const fake = switchingRun();
  const { jobs } = await setup(fake.run);
  const pi = await jobs.start({
    instance: "default",
    setupChoice: "pi",
  });
  await new Promise((resolve) => setTimeout(resolve, 10));
  expect(jobs.get(pi.id)?.message).toBe("Installing Pi…");
  // The same choice again, or a start that names none, follows the running
  // job.
  expect(
    (await jobs.start({ instance: "default", setupChoice: "pi" })).id,
  ).toBe(pi.id);
  expect((await jobs.start({ instance: "default" })).id).toBe(pi.id);
  // The person quits part way, reopens and picks the subscription.
  const [codex, again] = await Promise.all([
    jobs.start({ instance: "default", setupChoice: "codex" }),
    jobs.start({ instance: "default", setupChoice: "codex" }),
  ]);
  expect(codex.id).not.toBe(pi.id);
  expect(codex.setupChoice).toBe("codex");
  expect(again.id).toBe(codex.id);
  await jobs.wait(codex.id);
  expect(fake.signals[0]?.aborted).toBe(true);
  expect(jobs.get(pi.id)?.state).toBe("canceled");
  expect(jobs.get(codex.id)?.state).toBe("succeeded");
  // The subscription ran once, after the first job had ended, and no
  // later run was for Pi.
  expect(fake.runs).toEqual(["pi", "codex"]);
  expect(fake.startedAfterFirstEnded).toEqual([true]);
  expect(jobs.list()[0]?.id).toBe(codex.id);
});

test("choosing Pi after a subscription replaces the subscription job", async () => {
  const fake = switchingRun();
  const { jobs } = await setup(fake.run);
  const codex = await jobs.start({ instance: "default", setupChoice: "codex" });
  await new Promise((resolve) => setTimeout(resolve, 10));
  const pi = await jobs.start({
    instance: "default",
    setupChoice: "pi",
  });
  expect(pi.id).not.toBe(codex.id);
  expect(pi.setupChoice).toBe("pi");
  await jobs.wait(pi.id);
  expect(jobs.get(codex.id)?.state).toBe("canceled");
  expect(jobs.get(pi.id)?.state).toBe("succeeded");
  expect(fake.runs).toEqual(["codex", "pi"]);
  expect(fake.startedAfterFirstEnded).toEqual([true]);
});

// A run whose first job is starting the services, a step that only stops at
// its end, and stays there until `finish` is called.
function servicesRun() {
  const runs: Array<string | undefined> = [];
  let finish!: () => void;
  const finished = new Promise<void>((resolve) => (finish = resolve));
  let firstEnded = false;
  const startedAfterFirstEnded: boolean[] = [];
  const run: ConstructorParameters<typeof JobManager>[1] = async (
    input,
    _signal,
    emit,
  ) => {
    runs.push(input.setupChoice);
    if (runs.length === 1) {
      emit({
        kind: "stage",
        stage: "services",
        state: "running",
        message: "Starting the services…",
      });
      await finished;
      firstEnded = true;
    } else startedAfterFirstEnded.push(firstEnded);
    return { state: "ready", code: 0, message: "Complete" };
  };
  return { run, runs, finish, startedAfterFirstEnded };
}

const settled = <T>(value: Promise<T>, ms = 1_000) =>
  Promise.race([
    value,
    new Promise<never>((_resolve, reject) =>
      setTimeout(() => reject(new Error(`not settled in ${ms} ms`)), ms),
    ),
  ]);

test("a start that replaces a job starting its services answers at once and runs after it", async () => {
  const fake = servicesRun();
  const { jobs } = await setup(fake.run);
  const codex = await jobs.start({ instance: "default", setupChoice: "codex" });
  await new Promise((resolve) => setTimeout(resolve, 10));
  expect(jobs.get(codex.id)?.stage).toBe("services");
  // The person quit while the services were starting, reopened and chose
  // Pi. The request is answered while the Codex job goes on.
  const [pi, again] = await settled(
    Promise.all([
      jobs.start({ instance: "default", setupChoice: "pi" }),
      jobs.start({ instance: "default", setupChoice: "pi" }),
    ]),
  );
  expect(pi.id).not.toBe(codex.id);
  expect(pi).toMatchObject({ state: "queued", setupChoice: "pi" });
  expect(again.id).toBe(pi.id);
  expect((await settled(jobs.start({ instance: "default" }))).id).toBe(pi.id);
  await new Promise((resolve) => setTimeout(resolve, 20));
  expect(jobs.get(codex.id)).toMatchObject({
    state: "waiting_user",
    message: "Stopping after the current step.",
  });
  expect(jobs.get(pi.id)?.state).toBe("queued");
  expect(jobs.busy).toBe(true);
  expect(fake.runs).toEqual(["codex"]);
  fake.finish();
  await jobs.wait(pi.id);
  expect(jobs.get(codex.id)?.state).toBe("canceled");
  expect(jobs.get(pi.id)?.state).toBe("succeeded");
  expect(fake.runs).toEqual(["codex", "pi"]);
  expect(fake.startedAfterFirstEnded).toEqual([true]);
  expect(jobs.busy).toBe(false);
});

test("choosing again while a replacement waits still runs after the first job", async () => {
  const fake = servicesRun();
  const { jobs } = await setup(fake.run);
  const codex = await jobs.start({ instance: "default", setupChoice: "codex" });
  await new Promise((resolve) => setTimeout(resolve, 10));
  const pi = await settled(
    jobs.start({ instance: "default", setupChoice: "pi" }),
  );
  // Back to the subscription before the Codex job has ended.
  const claude = await settled(
    jobs.start({ instance: "default", setupChoice: "claude" }),
  );
  expect(claude.id).not.toBe(pi.id);
  expect(jobs.get(pi.id)?.state).toBe("canceled");
  await new Promise((resolve) => setTimeout(resolve, 20));
  expect(jobs.get(claude.id)?.state).toBe("queued");
  expect(fake.runs).toEqual(["codex"]);
  fake.finish();
  await jobs.wait(claude.id);
  expect(jobs.get(claude.id)?.state).toBe("succeeded");
  expect(jobs.get(codex.id)?.state).toBe("canceled");
  // The canceled Pi job never ran.
  expect(fake.runs).toEqual(["codex", "claude"]);
  expect(fake.startedAfterFirstEnded).toEqual([true]);
});

test("shutdown stops a replacement that is still waiting before it runs", async () => {
  const fake = servicesRun();
  const { jobs } = await setup(fake.run);
  const codex = await jobs.start({ instance: "default", setupChoice: "codex" });
  await new Promise((resolve) => setTimeout(resolve, 10));
  const pi = await settled(
    jobs.start({ instance: "default", setupChoice: "pi" }),
  );
  const stopped = jobs.shutdown();
  await new Promise((resolve) => setTimeout(resolve, 20));
  fake.finish();
  await settled(stopped);
  expect(jobs.get(codex.id)?.state).toBe("canceled");
  expect(jobs.get(pi.id)?.state).toBe("canceled");
  expect(fake.runs).toEqual(["codex"]);
});

test("shutdown cancels owned work and flushes final state before releasing ownership", async () => {
  const { jobs, dir } = await setup(async (_input, signal) => {
    await new Promise<void>((_resolve, reject) =>
      signal.addEventListener("abort", () => reject(new Error("stopped")), {
        once: true,
      }),
    );
  });
  const job = await jobs.start({ instance: "default" });
  await jobs.shutdown();
  expect(jobs.get(job.id)?.state).toBe("canceled");
  expect(
    JSON.parse(await readFile(path.join(dir, `${job.id}.json`), "utf8")).job
      .state,
  ).toBe("canceled");
});

test.each([
  undefined,
  { state: "unexpected", code: 0 },
  { state: "ready", code: 5 },
])(
  "does not claim success for malformed installation outcome %#",
  async (outcome) => {
    const { jobs } = await setup(async () => outcome);
    const job = await jobs.start({ instance: "default" });
    await jobs.wait(job.id);
    expect(jobs.get(job.id)?.state).toBe("failed");
    expect(jobs.get(job.id)?.errorCode).toBe("INSTALL_RESULT_INVALID");
  },
);

test.each([
  ["RUNTIME_PLAN_REFUSED", "RUNTIME_PLAN_REFUSED"],
  ["RUNTIME_ACTION_FAILED", "RUNTIME_ACTION_FAILED"],
  ["RUNTIME_EXTENSIONS_FAILED", "RUNTIME_EXTENSIONS_FAILED"],
  ["NATIVE_SOURCE_INSTALLATION_FAILED", "INSTALL_FAILED"],
])(
  "a failed installation with runtime cause %s reports it as %s",
  async (code, errorCode) => {
    const { jobs } = await setup(async () => ({
      code: 5,
      state: "failed",
      message: "The runtime could not be installed.",
      details: { code, stage: "runtime" },
    }));
    const job = await jobs.start({ instance: "default" });
    await jobs.wait(job.id);
    expect(jobs.get(job.id)).toMatchObject({ state: "failed", errorCode });
  },
);

test("a runtime failure stays on the persisted job after checkout cleanup logs", async () => {
  const { jobs, dir } = await setup(async (_input, _signal, emit) => {
    emit({
      kind: "stage",
      stage: "runtime",
      state: "failed",
      message: "Could not mount the model endpoint.",
    });
    emit({
      kind: "log",
      stage: "services",
      message: "Stopping PostgreSQL after the installation failure.",
    });
    return {
      code: 1,
      state: "failed",
      message: "Could not mount the model endpoint.",
      details: { stage: "runtime" },
    };
  });
  const job = await jobs.start({ instance: "default" });
  await jobs.wait(job.id);
  const saved: unknown = JSON.parse(
    await readFile(path.join(dir, `${job.id}.json`), "utf8"),
  );
  expect(saved).toMatchObject({
    job: {
      state: "failed",
      stage: "runtime",
      stages: expect.arrayContaining([
        expect.objectContaining({
          id: "runtime",
          state: "failed",
          message: "Could not mount the model endpoint.",
        }),
      ]),
    },
    events: expect.arrayContaining([
      expect.objectContaining({
        kind: "stage",
        stage: "runtime",
        state: "failed",
      }),
    ]),
  });
});

test("a job saved by a release with local models loads without its plan and retries with Pi", async () => {
  const { dir } = await setup(async () => {});
  const id = "0b9c7d3e-1f2a-4b5c-8d6e-7f8091a2b3c4";
  const at = new Date().toISOString();
  await writeFile(
    path.join(dir, `${id}.json`),
    JSON.stringify({
      job: {
        id,
        instance: "default",
        setupChoice: "local-models",
        shareGpu: true,
        state: "failed",
        createdAt: at,
        updatedAt: at,
        lastSequence: 0,
        stages: [],
        errorCode: "LOCAL_MODELS_RECOVERY_REQUIRED",
        errorCauseCode: "STACK_COMPONENT_FAILED",
        errorReasons: ["binding-unavailable"],
        localModelsPlan: { planId: "a".repeat(64) },
      },
      events: [],
    }),
    { mode: 0o600 },
  );
  await writeFile(
    path.join(dir, `${id}.input.json`),
    JSON.stringify({
      instance: "default",
      setupChoice: "local-models",
      shareGpu: true,
      localModelsApproval: "a".repeat(64),
    }),
    { mode: 0o600 },
  );
  const values: unknown[] = [];
  const restarted = new JobManager(dir, async (value) => {
    values.push(value);
    return { state: "ready", code: 0, message: "Complete" };
  });
  await restarted.load();
  const saved = restarted.get(id);
  expect(saved).toMatchObject({ setupChoice: "pi", state: "failed" });
  for (const key of [
    "shareGpu",
    "errorCauseCode",
    "errorReasons",
    "localModelsPlan",
  ])
    expect(saved).not.toHaveProperty(key);
  const retry = await restarted.retry(id);
  await restarted.wait(retry!.id);
  expect(values).toEqual([{ instance: "default", setupChoice: "pi" }]);
});
test("runtime byte and component progress replays after manager reload", async () => {
  const { jobs, dir } = await setup(async (_input, _signal, emit) => {
    emit({
      kind: "stage",
      stage: "runtime",
      state: "running",
      message: "Downloading the runtime",
      progress: { completed: 50, total: 100, unit: "bytes" },
    });
    emit({
      kind: "stage",
      stage: "runtime",
      state: "running",
      message: "Verifying the runtime",
      progress: { completed: 2, total: 7, unit: "components" },
    });
    return {
      code: 4,
      state: "action_required",
      message: "Choose a Harness",
      details: { code: "SETUP_SELECTION_REQUIRED" },
    };
  });
  const job = await jobs.start({ instance: "default" });
  await jobs.wait(job.id);
  const restarted = new JobManager(dir, async () => {});
  await restarted.load();
  expect(
    restarted
      .replay(job.id, 0)
      .filter((event) => event.progress)
      .map((event) => event.progress),
  ).toEqual([
    { completed: 50, total: 100, unit: "bytes" },
    { completed: 2, total: 7, unit: "components" },
  ]);
});

test("a retry after manager reload preserves private advanced settings", async () => {
  const original = {
    ...input,
    email: "private-owner@example.test",
    computerName: "Owner computer",
    port: 8099,
    runtimeModel: {
      baseUrl: "https://runtime.example.test/v1",
      model: "runtime-model",
      apiKey: "private-runtime-key",
    },
  };
  const waiting = {
    state: "action_required",
    code: 4,
    message: "Choose a Harness",
    details: { code: "SETUP_SELECTION_REQUIRED" },
  };
  const { jobs, dir } = await setup(async () => waiting);
  const first = await jobs.start(original);
  await jobs.wait(first.id);
  const received: unknown[] = [];
  const restarted = new JobManager(dir, async (value) => {
    received.push(value);
    return waiting;
  });
  await restarted.load();
  const retried = await restarted.retry(first.id);
  await restarted.wait(retried!.id);
  expect(received[0]).toEqual(original);
  expect(restarted.get(first.id)?.state).toBe("canceled");
  const publicState =
    JSON.stringify(restarted.list()) +
    JSON.stringify(restarted.replay(retried!.id, 0));
  for (const secret of [
    original.password,
    original.model.apiKey,
    original.runtimeModel.apiKey,
  ])
    expect(publicState).not.toContain(secret);
});

test("lists the latest successor before the job it replaced across manager reload", async () => {
  const { jobs, dir } = await setup(async () => ({
    state: "action_required",
    code: 4,
    message: "Review",
    details: { code: "SETUP_SELECTION_REQUIRED" },
  }));
  const first = await jobs.start({ instance: "default" });
  await jobs.wait(first.id);
  const successor = await jobs.retry(first.id);
  await jobs.wait(successor!.id);
  // Equal wall-clock timestamps can occur during immediate continuations. UUID/file order is not chronological.
  for (const [id, state, createdAt] of [
    [first.id, "canceled", "2026-01-01T00:00:00.000Z"],
    [successor!.id, "succeeded", "2026-01-01T00:00:00.001Z"],
  ] as const) {
    const filename = path.join(dir, `${id}.json`);
    const saved = JSON.parse(await readFile(filename, "utf8"));
    saved.job.state = state;
    saved.job.createdAt = createdAt;
    saved.job.updatedAt = "2026-01-01T00:00:00.002Z";
    await privateWrite(filename, saved);
  }
  const restarted = new JobManager(dir, async () => {});
  await restarted.load();
  expect(restarted.list().map((job) => job.id)).toEqual([
    successor!.id,
    first.id,
  ]);
  const restartedAgain = new JobManager(dir, async () => {});
  await restartedAgain.load();
  expect(restartedAgain.list().map((job) => job.id)).toEqual([
    successor!.id,
    first.id,
  ]);
});

test("lists a running successor before the job it replaced immediately", async () => {
  let calls = 0;
  const { jobs } = await setup(async (_input, signal) => {
    if (++calls === 1)
      return {
        state: "action_required",
        code: 4,
        message: "Review",
        details: { code: "SETUP_SELECTION_REQUIRED" },
      };
    await new Promise<void>((_resolve, reject) =>
      signal.addEventListener("abort", () => reject(new Error("Stopped")), {
        once: true,
      }),
    );
  });
  const first = await jobs.start({ instance: "default" });
  await jobs.wait(first.id);
  const successor = await jobs.retry(first.id);
  expect(jobs.list()[0]).toMatchObject({ id: successor!.id, state: "running" });
  await jobs.shutdown();
});
test("auth wait and stage byte progress survive reload and retry preserves private selected configuration", async () => {
  const { jobs, dir } = await setup(async (_value, _signal, emit) => {
    emit({
      kind: "stage",
      stage: "runtime",
      state: "running",
      message: "Installing runtime",
      progress: { completed: 128, total: 1024, unit: "bytes" },
    });
    emit({
      kind: "stage",
      stage: "images",
      state: "running",
      message: "Pulling images",
      progress: { completed: 256, unit: "bytes" },
    });
    return {
      code: 4,
      state: "action_required",
      message: "Sign in",
      details: {
        code: "RUNTIME_AUTH_REQUIRED",
        runtime: "claude",
        executable: "/private/secret",
        loginCommand: "claude auth login",
        loginInstructions: "Complete sign-in in your browser.",
      },
    };
  });
  const job = await jobs.start({ ...input, setupChoice: "claude" });
  await jobs.wait(job.id);
  const calls: unknown[] = [];
  const loaded = new JobManager(dir, async (value) => {
    calls.push(value);
    return { code: 0, state: "ready", message: "Ready" };
  });
  await loaded.load();
  expect(loaded.get(job.id)).toMatchObject({
    state: "waiting_user",
    setupChoice: "claude",
    runtimeAuth: { runtime: "claude", loginCommand: "claude auth login" },
  });
  expect(
    loaded.get(job.id)?.stages.find((stage) => stage.id === "runtime")
      ?.progress,
  ).toEqual({ completed: 128, total: 1024, unit: "bytes" });
  expect(
    loaded.get(job.id)?.stages.find((stage) => stage.id === "images")?.progress,
  ).toEqual({ completed: 256, unit: "bytes" });
  expect(JSON.stringify(loaded.get(job.id))).not.toContain("/private/secret");
  const retry = await loaded.retry(job.id);
  await loaded.wait(retry!.id);
  expect(calls).toEqual([{ ...input, setupChoice: "claude" }]);
});
test("a long failure keeps its first line and the cause at its end", async () => {
  const noise = Array.from(
    { length: 80 },
    (_, i) => ` Volume linger_source-modules-${i} Created`,
  ).join("\n");
  const { jobs } = await setup(async () => ({
    code: 1,
    state: "failed",
    message: `Source Docker up failed.${noise}\npostgres log:\nls: cannot open directory '/docker-entrypoint-initdb.d/': Permission denied`,
  }));
  const job = await jobs.start({ instance: "default" });
  await jobs.wait(job.id);
  const message = jobs.get(job.id)!.message ?? "";
  expect(message.length).toBeLessThanOrEqual(2000);
  expect(message.startsWith("Source Docker up failed.")).toBe(true);
  expect(message.endsWith("Permission denied")).toBe(true);
});
test("chunk progress replaces the previous update and keeps the log lines", async () => {
  const { jobs, dir } = await setup(async (_input, _signal, emit) => {
    for (const step of ["Copying bundled PostgreSQL", "Copying bundled Go"])
      for (let chunk = 1; chunk <= 400; chunk++) {
        emit({
          kind: "stage",
          stage: "release",
          state: "running",
          message: step,
          progress: { completed: chunk, total: 400, unit: "bytes" },
        });
        if (chunk % 100 === 0)
          emit({ kind: "log", message: `${step}: ${chunk} chunks` });
      }
    return { code: 0, state: "ready", message: "Ready" };
  });
  const job = await jobs.start({ instance: "default" });
  await jobs.wait(job.id);
  const events = jobs.replay(job.id, 0);
  expect(events.filter((event) => event.kind === "log")).toHaveLength(8);
  // One update per run of chunks between two log lines.
  const updates = events.filter((event) => event.progress);
  expect(updates).toHaveLength(8);
  expect(updates.at(-1)?.progress).toEqual({
    completed: 400,
    total: 400,
    unit: "bytes",
  });
  const sequences = events.map((event) => event.sequence);
  expect(sequences).toEqual([...sequences].sort((a, b) => a - b));
  const loaded = new JobManager(dir, async () => {});
  await loaded.load();
  expect(loaded.replay(job.id, 0)).toHaveLength(events.length);
});
test("a step update without a counter clears the finished download's bytes", async () => {
  let release!: () => void;
  const held = new Promise<void>((resolve) => (release = resolve));
  const { jobs } = await setup(async (_input, _signal, emit) => {
    emit({
      kind: "stage",
      stage: "runtime",
      state: "running",
      message: "Downloading the runtime…",
      progress: { completed: 5, total: 10, unit: "bytes", bytesPerSecond: 2 },
    });
    emit({
      kind: "stage",
      stage: "runtime",
      state: "running",
      message: "Installing the selected Harness…",
    });
    await held;
    return { code: 0, state: "ready", message: "Ready" };
  });
  const job = await jobs.start({ instance: "default" });
  await vi.waitFor(() =>
    expect(jobs.get(job.id)?.message).toBe("Installing the selected Harness…"),
  );
  expect(
    jobs.get(job.id)?.stages.find((stage) => stage.id === "runtime")?.progress,
  ).toBeUndefined();
  release();
  await jobs.wait(job.id);
});

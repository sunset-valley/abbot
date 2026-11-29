// @vitest-environment jsdom
import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { beforeEach, describe, expect, it, vi } from "vitest";

import type { Language } from "../i18n/language.js";
import zhCN from "../i18n/locales/zh-CN.json" with { type: "json" };
import { localizePage } from "../i18n/page.js";
import type {
  SetupCommand,
  SetupInspection,
  SetupLocalAccount,
  SetupState,
} from "../shared/setup.js";

import { setupMessages } from "./setup.messages.js";

const shellFile = (name: string) =>
  readFileSync(
    path.join(path.dirname(fileURLToPath(import.meta.url)), name),
    "utf8",
  );
const rawPage = shellFile("setup.html");
const messagesRuntime = shellFile("messages.html");
const PASSWORD = "a-private-password";

const state = (
  phase: SetupState["localServer"]["phase"],
  account?: SetupLocalAccount,
): SetupState => ({
  platform: "linux",
  version: "1.0.0",
  serverUrl: "http://localhost:3000",
  signedIn: phase === "ready",
  enrolled: phase === "ready",
  displayName: "Desk",
  preventSleep: false,
  openAtLogin: false,
  folders: [],
  localServer: {
    available: true,
    phase,
    message: "",
    steps: ["prepare", "services", "connect", "agents"],
    step: phase === "ready" ? "agents" : "services",
    progress: phase === "ready" ? 1 : 0.5,
    attempt: 1,
    inspection: { state: "unavailable" },
    location: { path: "~/.simplexai", custom: false },
    keys: { composio: false },
    ...(account ? { account } : {}),
  },
});

// A loaded page keeps its timers, including a once-a-second render while
// installing, so a page from an earlier test would redraw its own state into
// the next test's document. Each test stops the previous page's timers first.
let stopPage = () => {};

// Loads the setup page with a fake main process, mid-install by default.
const openPage = async (
  initial: SetupState = state("installing"),
  step = "installing",
  language: Language = "en",
) => {
  stopPage();
  const intervals: ReturnType<typeof setInterval>[] = [];
  const timeouts: ReturnType<typeof setTimeout>[] = [];
  stopPage = () => {
    intervals.forEach(clearInterval);
    timeouts.forEach(clearTimeout);
  };
  // The page as setup-window.ts serves it.
  const page = localizePage(rawPage, messagesRuntime, setupMessages, language);
  const [, body] = /<body[^>]*>([\s\S]*)<\/body>/.exec(page)!;
  const [, script] = /<script>([\s\S]*)<\/script>/.exec(body!)!;
  document.body.innerHTML = body!.replace(/<script>[\s\S]*<\/script>/, "");
  let listener: ((next: SetupState) => void) | undefined;
  let current = initial;
  const run = vi.fn(async (command: SetupCommand) => {
    if (command.op === "local.account.show")
      current = state("ready", {
        email: "owner@linger.local",
        ...(command.on ? { password: PASSWORD } : {}),
      });
    return current;
  });
  Object.assign(window, {
    matchMedia: () => ({ matches: true }),
    lingerSetup: {
      getState: async () => current,
      onState: (callback: (next: SetupState) => void) => {
        listener = callback;
        return () => {};
      },
      run,
    },
  });
  new Function("setInterval", "setTimeout", script!)(
    (...args: Parameters<typeof setInterval>) => {
      const id = setInterval(...args);
      intervals.push(id);
      return id;
    },
    (...args: Parameters<typeof setTimeout>) => {
      const id = setTimeout(...args);
      timeouts.push(id);
      return id;
    },
  );
  await vi.waitFor(() =>
    expect(
      document.querySelector(`section[data-step="${step}"].active`),
    ).not.toBeNull(),
  );
  const push = (next: SetupState) => {
    current = next;
    listener!(next);
  };
  return { run, push };
};

const $ = (id: string) => document.getElementById(id)!;

beforeEach(() => {
  document.body.innerHTML = "";
});

describe("setup page finish screen", () => {
  it("shows the account email with the password masked", async () => {
    const { push } = await openPage();
    push(state("ready", { email: "owner@linger.local" }));
    expect(
      document.querySelector('section[data-step="ready"].active'),
    ).not.toBeNull();
    expect($("account").hidden).toBe(false);
    expect($("account-email").textContent).toBe("owner@linger.local");
    expect($("account-password").textContent).toBe("•".repeat(12));
    expect($("account").textContent).not.toContain(PASSWORD);
    expect($("account-show").textContent).toBe("Show");
    expect($("account-copy").textContent).toBe("Copy");
    expect($("account-reveal").textContent?.trim()).toBe(
      "Open account file location",
    );
  });

  it("shows the password only after Show and hides it again", async () => {
    const { push, run } = await openPage();
    push(state("ready", { email: "owner@linger.local" }));
    $("account-show").click();
    await vi.waitFor(() =>
      expect($("account-password").textContent).toBe(PASSWORD),
    );
    expect(run).toHaveBeenCalledWith({ op: "local.account.show", on: true });
    expect($("account-show").textContent).toBe("Hide");
    $("account-show").click();
    await vi.waitFor(() =>
      expect($("account-password").textContent).toBe("•".repeat(12)),
    );
    expect(run).toHaveBeenLastCalledWith({
      op: "local.account.show",
      on: false,
    });
  });

  it("asks the main process to copy the password and reveal the file", async () => {
    const { push, run } = await openPage();
    push(state("ready", { email: "owner@linger.local" }));
    $("account-copy").click();
    await vi.waitFor(() =>
      expect($("account-copy").textContent).toBe("Copied"),
    );
    expect(run).toHaveBeenCalledWith({ op: "local.account.copy" });
    $("account-reveal").click();
    await vi.waitFor(() =>
      expect(run).toHaveBeenCalledWith({ op: "local.account.reveal" }),
    );
  });

  it("says why the account cannot be shown", async () => {
    const { push } = await openPage();
    push(
      state("ready", {
        error:
          "The local account file must be private and owned by the current user (chmod 600).",
      }),
    );
    expect($("account").hidden).toBe(false);
    expect($("account-fields").hidden).toBe(true);
    expect($("account-note").hidden).toBe(true);
    expect($("account-error").textContent).toContain("chmod 600");
  });
});

const GB = 1024 ** 3;
const codex: SetupInspection = { state: "checked", recommendation: "codex" };
const welcome = (inspection: SetupInspection): SetupState => {
  const base = state("idle");
  return { ...base, localServer: { ...base.localServer, inspection } };
};
const installed = (run: ReturnType<typeof vi.fn>) =>
  run.mock.calls
    .map(([command]) => command as SetupCommand)
    .filter((command) => command.op === "local.start");

describe("setup page Quick Install recommendation", () => {
  it("installs the installer's recommended runtime", async () => {
    const { run } = await openPage(welcome(codex), "welcome");
    expect($("plan-summary").textContent).toBe(
      "Recommended for this computer: Codex",
    );
    expect($("plan-why").hidden).toBe(true);
    // The model source offers only an account or an API key.
    expect(
      [
        ...document.querySelectorAll<HTMLButtonElement>(
          '[data-plan="source"] button',
        ),
      ].map((button) => button.dataset.value),
    ).toEqual(["subscription", "byok"]);
    $("local-install").click();
    await vi.waitFor(() =>
      expect(installed(run)).toEqual([{ op: "local.start", runtime: "codex" }]),
    );
  });

  it("lets the installer pick when this computer could not be checked", async () => {
    const { run } = await openPage(
      welcome({ state: "unavailable" }),
      "welcome",
    );
    expect($("plan-summary").textContent).toBe("Best Harness");
    expect($("plan-why").textContent).toBe(
      "Couldn't check the AI runtimes on this computer; the installer picks one as it installs.",
    );
    $("local-install").click();
    await vi.waitFor(() =>
      expect(installed(run)).toEqual([
        { op: "local.start", runtime: "recommended" },
      ]),
    );
  });

  it("says what Quick Install waits for until the check ends", async () => {
    const { push } = await openPage(welcome({ state: "checking" }), "welcome");
    const button = $("local-install") as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    expect(button.getAttribute("aria-busy")).toBe("true");
    expect($("local-install-label").textContent).toBe(
      "Checking this computer…",
    );
    expect($("local-install-label").querySelector(".spinner")).not.toBeNull();
    expect($("plan-summary").textContent).toBe(
      "Finding the best setup for this computer",
    );
    // The first run downloads the localmodels tool before checking.
    push(
      welcome({
        state: "checking",
        download: { completed: 12 * 1024 ** 2, total: 69 * 1024 ** 2 },
      }),
    );
    expect($("local-install-label").textContent).toBe(
      "Downloading setup tools…",
    );
    expect($("plan-why").textContent).toBe("12 MB of 69 MB · 57 MB left");
    expect($("plan-why").hidden).toBe(false);
    push(welcome(codex));
    expect(button.disabled).toBe(false);
    expect(button.getAttribute("aria-busy")).toBe("false");
    expect($("local-install-label").textContent).toBe("Quick Install");
    expect($("plan-summary").textContent).toBe(
      "Recommended for this computer: Codex",
    );
  });

  it("follows the tool's pick when Auto was chosen during the check", async () => {
    const { run, push } = await openPage(
      welcome({ state: "checking" }),
      "welcome",
    );
    $("local-customize").click();
    const source = (value: string) =>
      document.querySelector<HTMLButtonElement>(
        `[data-plan="source"] [data-value="${value}"]`,
      )!;
    const option = (value: string) =>
      document.querySelector<HTMLButtonElement>(
        `[data-plan="runtime"] [data-value="${value}"]`,
      )!;
    option("recommended").click();
    push(welcome(codex));
    expect(source("subscription").getAttribute("aria-checked")).toBe("true");
    expect($("subscription-row").hidden).toBe(false);
    expect($("byok-row").hidden).toBe(true);
    expect(option("recommended").hidden).toBe(true);
    expect(option("codex").getAttribute("aria-checked")).toBe("true");
    $("local-install").click();
    await vi.waitFor(() =>
      expect(installed(run)).toEqual([{ op: "local.start", runtime: "codex" }]),
    );
  });

  it("marks the recommendation under Customize and keeps model sources mutually exclusive", async () => {
    const { run } = await openPage(welcome(codex), "welcome");
    $("local-customize").click();
    const source = (value: string) =>
      document.querySelector<HTMLButtonElement>(
        `[data-plan="source"] [data-value="${value}"]`,
      )!;
    const option = (value: string) =>
      document.querySelector<HTMLButtonElement>(
        `[data-plan="runtime"] [data-value="${value}"]`,
      )!;
    expect(source("subscription").dataset.recommended).toBe("true");
    expect(source("subscription").getAttribute("aria-checked")).toBe("true");
    expect(source("byok").dataset.recommended).toBe("false");
    expect(option("codex").dataset.recommended).toBe("true");
    expect($("subscription-row").hidden).toBe(false);
    expect($("byok-row").hidden).toBe(true);
    source("byok").click();
    expect($("subscription-row").hidden).toBe(true);
    expect($("byok-row").hidden).toBe(false);
    source("subscription").click();
    expect($("subscription-row").hidden).toBe(false);
    expect($("byok-row").hidden).toBe(true);
    option("claude").click();
    expect($("local-install-label").textContent).toBe("Install");
    $("local-install").click();
    await vi.waitFor(() =>
      expect(installed(run)).toEqual([
        { op: "local.start", runtime: "claude" },
      ]),
    );
    $("local-customize").click();
    expect($("local-install-label").textContent).toBe("Quick Install");
    expect($("plan-summary").textContent).toBe(
      "Recommended for this computer: Codex",
    );
  });

  it("shows subscription Harnesses with detected status and lets the user pick Codex", async () => {
    const detectedCheck: SetupInspection = {
      state: "checked",
      recommendation: "claude",
      runtimes: [
        {
          runtime: "claude",
          installed: true,
          authenticated: true,
          ready: true,
        },
        {
          runtime: "codex",
          installed: false,
          authenticated: false,
          ready: false,
        },
        { runtime: "pi", installed: true, authenticated: true, ready: true },
      ],
    };
    const { run } = await openPage(welcome(detectedCheck), "welcome");
    expect($("local-install-label").textContent).toBe("Quick Install");
    $("local-customize").click();
    expect($("local-install-label").textContent).toBe("Install");

    const harness = (value: string) =>
      document.querySelector<HTMLButtonElement>(
        `[data-plan="runtime"] [data-value="${value}"]`,
      )!;
    expect(harness("claude").dataset.detected).toBe("true");
    expect(harness("claude").dataset.recommended).toBe("true");
    expect(harness("codex").dataset.detected).toBe("false");
    expect(harness("codex").dataset.recommended).toBe("false");
    expect($("runtime-sub").textContent).toBe(
      "Detected: Claude Code · Recommended: Claude Code.",
    );

    harness("codex").click();
    $("local-install").click();
    await vi.waitFor(() =>
      expect(run).toHaveBeenCalledWith({
        op: "local.start",
        runtime: "codex",
      }),
    );
  });

  // Types into a field as a person does.
  const type = (id: string, value: string) => {
    const input = $(id) as HTMLInputElement;
    input.value = value;
    input.dispatchEvent(new Event("input"));
  };
  const pick = (comboId: string, value: string) => {
    (
      $(comboId).parentElement!.querySelector(".cb-caret") as HTMLButtonElement
    ).click();
    $(`${comboId}-menu`)
      .querySelector<HTMLButtonElement>(`[data-value="${value}"]`)!
      .click();
  };
  const words = (id: string) => $(id).textContent!.replace(/\s+/g, " ").trim();
  const withLocal = (
    base: SetupState,
    localServer: Partial<SetupState["localServer"]>,
  ): SetupState => ({
    ...base,
    localServer: { ...base.localServer, ...localServer },
  });

  const selectProvider = (selectId: string, value: string) => {
    const select = $(selectId) as HTMLSelectElement;
    select.value = value;
    select.dispatchEvent(new Event("change"));
  };

  it("defaults API Key to OpenRouter with collapsed Advanced options, supports presets, refresh, Test and secret scrubbing", async () => {
    const { run } = await openPage(welcome(codex), "welcome");
    $("local-customize").click();
    const byokSource = document.querySelector<HTMLButtonElement>(
      '[data-plan="source"] [data-value="byok"]',
    )!;
    expect(byokSource.getAttribute("aria-describedby")).toBe("byok-tip-text");
    expect($("byok-tip-text").textContent).toContain("OpenRouter");
    byokSource.click();
    expect($("byok-row").hidden).toBe(false);
    expect($("subscription-row").hidden).toBe(true);
    expect(($("local-install") as HTMLButtonElement).disabled).toBe(true);
    // OpenRouter preset is selected by default and Advanced options start folded.
    const provider = $("byok-provider") as HTMLSelectElement;
    const advanced = $("byok-advanced") as HTMLDetailsElement;
    const path = $("byok-path") as HTMLInputElement;
    const endpoint = $("byok-endpoint") as HTMLInputElement;
    expect(provider.value).toBe("openrouter");
    expect(advanced.open).toBe(false);
    expect(($("byok-url") as HTMLInputElement).value).toBe(
      "https://openrouter.ai/api",
    );
    expect(path.value).toBe("/v1");
    expect(endpoint.value).toBe("/chat/completions");
    expect($("byok-status").hidden).toBe(true);
    expect($("byok-adv-url").textContent).toBe(
      "Sends OpenAI Chat Completions requests to https://openrouter.ai/api/v1/chat/completions",
    );

    // Selecting Zhipu GLM fills its base URL, path, and endpoint in one step.
    selectProvider("byok-provider", "zhipu");
    expect(($("byok-url") as HTMLInputElement).value).toBe(
      "https://open.bigmodel.cn",
    );
    expect(path.value).toBe("/api/paas/v4");
    expect(endpoint.value).toBe("/chat/completions");
    expect($("byok-adv-url").textContent).toBe(
      "Sends OpenAI Chat Completions requests to https://open.bigmodel.cn/api/paas/v4/chat/completions",
    );
    // Power users can still override the AI engine inside Advanced options.
    document
      .querySelector<HTMLButtonElement>(
        '[data-byok="runtime"] [data-value="codex"]',
      )!
      .click();
    type("byok-key", "sk-top-secret");

    // Refresh lists the endpoint's models and opens them.
    expect(($("byok-test") as HTMLButtonElement).disabled).toBe(true);
    run.mockImplementationOnce(async () =>
      withLocal(welcome(codex), {
        byokModels: {
          state: "ready",
          url: "https://open.bigmodel.cn/api/paas/v4/models",
          models: [
            { id: "glm-4.6", contextWindow: 204_800 },
            { id: "glm-4.5-air" },
          ],
        },
      }),
    );
    $("byok-list").click();
    const endpointOf = {
      baseUrl: "https://open.bigmodel.cn",
      path: "/api/paas/v4",
      endpoint: "/chat/completions",
      protocol: "openai-chat",
      apiKey: "sk-top-secret",
    };
    expect(run).toHaveBeenCalledWith({
      op: "local.byok.models",
      byok: endpointOf,
    });
    await vi.waitFor(() => expect($("byok-model-menu").hidden).toBe(false));
    expect(words("byok-model-menu")).toContain(
      "2 models from https://open.bigmodel.cn/api/paas/v4/models",
    );
    expect(words("byok-model-menu")).toContain("glm-4.6 200k context");
    $("byok-model-menu")
      .querySelector<HTMLButtonElement>('[data-value="glm-4.6"]')!
      .click();
    expect(($("byok-model") as HTMLInputElement).value).toBe("glm-4.6");
    expect(($("local-install") as HTMLButtonElement).disabled).toBe(false);
    expect($("plan-summary").textContent).toBe("API Key · Zhipu GLM · glm-4.6");

    // Test sends one request and floats the outcome under the button.
    run.mockImplementationOnce(async () =>
      withLocal(welcome(codex), {
        byokCheck: {
          state: "ready",
          protocol: "openai-chat",
          url: "https://open.bigmodel.cn/api/paas/v4/chat/completions",
          modelId: "glm-4.6",
          contextWindow: 204_800,
        },
      }),
    );
    $("byok-test").click();
    const config = { ...endpointOf, modelId: "glm-4.6", runtime: "codex" };
    expect(run).toHaveBeenCalledWith({ op: "local.byok.check", byok: config });
    await vi.waitFor(() => expect($("byok-toast").hidden).toBe(false));
    expect($("byok-toast").dataset.tone).toBe("ok");
    expect(words("byok-toast")).toBe(
      "Connected glm-4.6 · 200k context · OpenAI Chat Completionshttps://open.bigmodel.cn/api/paas/v4/chat/completions",
    );

    $("local-install").click();
    await vi.waitFor(() => {
      expect(installed(run)).toEqual([
        { op: "local.start", runtime: "codex", byok: config },
      ]);
      expect(($("byok-key") as HTMLInputElement).value).toBe("");
    });
  });

  it("reveals Base URL for custom endpoints, sends a pasted full address as is, and keeps a failed test until the fields change", async () => {
    const { run } = await openPage(welcome(codex), "welcome");
    $("local-customize").click();
    document
      .querySelector<HTMLButtonElement>(
        '[data-plan="source"] [data-value="byok"]',
      )!
      .click();
    selectProvider("byok-provider", "custom");
    document
      .querySelector<HTMLButtonElement>(
        '[data-byok="runtime"] [data-value="claude"]',
      )!
      .click();
    type("byok-url", "https://llm.example.com/gateway");
    pick("byok-path", "");
    pick("byok-endpoint", "");
    expect(($("byok-path") as HTMLInputElement).value).toBe("");
    // No known ending: the Claude Code engine's own format.
    expect($("byok-status").hidden).toBe(false);
    expect($("byok-status").textContent).toBe(
      "Sends Anthropic Messages (the Claude Code format) requests to https://llm.example.com/gateway",
    );
    type("byok-path", "a//b");
    expect($("byok-status").dataset.tone).toBe("err");
    expect(($("byok-list") as HTMLButtonElement).disabled).toBe(true);
    type("byok-path", "");
    type("byok-model", "claude-sonnet-4-6");

    run.mockImplementationOnce(async () =>
      withLocal(welcome(codex), {
        byokCheck: {
          state: "failed",
          message:
            "Nothing answered at https://llm.example.com/gateway (HTTP 404).",
        },
      }),
    );
    $("byok-test").click();
    expect(run).toHaveBeenCalledWith({
      op: "local.byok.check",
      byok: {
        baseUrl: "https://llm.example.com/gateway",
        path: "",
        endpoint: "",
        protocol: "anthropic",
        modelId: "claude-sonnet-4-6",
        runtime: "claude",
      },
    });
    await vi.waitFor(() => expect($("byok-toast").hidden).toBe(false));
    expect($("byok-toast").dataset.tone).toBe("err");
    expect(words("byok-toast")).toBe(
      "Couldn't connect Nothing answered at https://llm.example.com/gateway (HTTP 404).",
    );
    type("byok-model", "claude-opus-4-1");
    expect($("byok-toast").hidden).toBe(true);
  });

  it("offers the same BYOK fields inside the runtime sign-in dialog", async () => {
    const base = state("installing");
    const { run } = await openPage({
      ...base,
      localServer: {
        ...base.localServer,
        steps: ["prepare", "services", "signin", "connect", "agents"],
        step: "signin",
        signIn: { runtime: "claude", state: "required" },
      },
    });
    expect($("runtime-signin").hidden).toBe(false);
    expect($("runtime-signin-byok").hidden).toBe(true);
    $("runtime-signin-byok-toggle").click();
    expect($("runtime-signin-byok").hidden).toBe(false);
    expect(($("signin-byok-endpoint") as HTMLInputElement).value).toBe(
      "/messages",
    );
    expect($("signin-byok-list")).not.toBeNull();
    expect($("signin-byok-test")).not.toBeNull();
    type("signin-byok-url", "https://api.anthropic.com");
    type("signin-byok-key", "sk-ant-fallback");
    type("signin-byok-model", "claude-sonnet-4-6");
    $("runtime-signin-byok").dispatchEvent(
      new Event("submit", { cancelable: true }),
    );
    await vi.waitFor(() =>
      expect(run).toHaveBeenCalledWith({
        op: "local.signin.byok",
        byok: {
          runtime: "claude",
          baseUrl: "https://api.anthropic.com",
          path: "/v1",
          endpoint: "/messages",
          protocol: "anthropic",
          apiKey: "sk-ant-fallback",
          modelId: "claude-sonnet-4-6",
        },
      }),
    );
    expect(($("signin-byok-key") as HTMLInputElement).value).toBe("");
  });

  it("unblocks Install for BYOK as soon as fields are valid even while capability check or tool download runs", async () => {
    const { run, push } = await openPage(
      welcome({ state: "checking" }),
      "welcome",
    );
    const button = $("local-install") as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    expect(button.dataset.busy).toBe("true");
    expect(button.getAttribute("aria-busy")).toBe("true");
    expect($("local-install-label").querySelector(".spinner")).not.toBeNull();

    $("local-customize").click();
    document
      .querySelector<HTMLButtonElement>(
        '[data-plan="source"] [data-value="byok"]',
      )!
      .click();
    // Before required fields are entered, Install shows plain text (no spinner) and stays disabled.
    expect(button.disabled).toBe(true);
    expect(button.dataset.busy).toBe("false");
    expect(button.getAttribute("aria-busy")).toBe("false");
    expect($("local-install-label").textContent).toBe("Install");
    expect($("local-install-label").querySelector(".spinner")).toBeNull();

    // Tool download progress arrives while the user enters BYOK fields.
    push(
      welcome({
        state: "checking",
        download: { completed: 8 * 1024 ** 2, total: 64 * 1024 ** 2 },
      }),
    );
    selectProvider("byok-provider", "custom");
    document
      .querySelector<HTMLButtonElement>(
        '[data-byok="runtime"] [data-value="codex"]',
      )!
      .click();
    type("byok-url", "https://api.example.com");
    expect(button.disabled).toBe(true);
    expect($("local-install-label").querySelector(".spinner")).toBeNull();

    type("byok-model", "gpt-5.4");
    expect(button.disabled).toBe(false);
    expect(button.dataset.busy).toBe("false");
    expect(button.getAttribute("aria-busy")).toBe("false");
    expect($("local-install-label").textContent).toBe("Install");
    expect($("local-install-label").querySelector(".spinner")).toBeNull();

    button.click();
    await vi.waitFor(() =>
      expect(installed(run)).toEqual([
        {
          op: "local.start",
          runtime: "codex",
          byok: {
            runtime: "codex",
            baseUrl: "https://api.example.com",
            path: "/v1",
            endpoint: "/responses",
            protocol: "openai-responses",
            modelId: "gpt-5.4",
          },
        },
      ]),
    );
  });

  it("keeps BYOK selection and fields intact when a late capability check finishes", async () => {
    for (const lateResult of [
      codex,
      { state: "checked", recommendation: "claude" } as const,
    ]) {
      const { run, push } = await openPage(
        welcome({ state: "checking" }),
        "welcome",
      );
      $("local-customize").click();
      document
        .querySelector<HTMLButtonElement>(
          '[data-plan="source"] [data-value="byok"]',
        )!
        .click();
      document
        .querySelector<HTMLButtonElement>(
          '[data-byok="runtime"] [data-value="pi"]',
        )!
        .click();
      type("byok-url", "https://llm.example.com");
      type("byok-key", "sk-keep-me");
      type("byok-model", "qwen3-coder");

      push(welcome(lateResult));

      expect(
        document
          .querySelector('[data-plan="source"] [data-value="byok"]')!
          .getAttribute("aria-checked"),
      ).toBe("true");
      expect($("byok-row").hidden).toBe(false);
      expect(($("byok-url") as HTMLInputElement).value).toBe(
        "https://llm.example.com",
      );
      expect(($("byok-key") as HTMLInputElement).value).toBe("sk-keep-me");
      expect(($("byok-model") as HTMLInputElement).value).toBe("qwen3-coder");
      expect(($("local-install") as HTMLButtonElement).disabled).toBe(false);

      $("local-install").click();
      await vi.waitFor(() =>
        expect(installed(run)).toEqual([
          {
            op: "local.start",
            runtime: "pi",
            byok: {
              runtime: "pi",
              baseUrl: "https://llm.example.com",
              path: "/v1",
              endpoint: "/chat/completions",
              protocol: "openai-chat",
              apiKey: "sk-keep-me",
              modelId: "qwen3-coder",
            },
          },
        ]),
      );
    }
  });

  it("re-disables Install with spinner when switching off BYOK while capability check is still running", async () => {
    await openPage(welcome({ state: "checking" }), "welcome");
    const button = $("local-install") as HTMLButtonElement;
    const source = (value: string) =>
      document.querySelector<HTMLButtonElement>(
        `[data-plan="source"] [data-value="${value}"]`,
      )!;
    const runtime = (value: string) =>
      document.querySelector<HTMLButtonElement>(
        `[data-plan="runtime"] [data-value="${value}"]`,
      )!;

    $("local-customize").click();
    source("byok").click();
    type("byok-url", "https://api.example.com");
    type("byok-model", "claude-sonnet-4-6");
    expect(button.disabled).toBe(false);

    source("subscription").click();
    runtime("recommended").click();
    expect(button.disabled).toBe(true);
    expect(button.dataset.busy).toBe("true");
    expect($("local-install-label").querySelector(".spinner")).not.toBeNull();

    source("byok").click();
    expect(button.disabled).toBe(false);

    // Clicking "Use defaults" closes Customize and waits for the check again.
    $("local-customize").click();
    expect(button.disabled).toBe(true);
    expect(button.dataset.busy).toBe("true");
    expect(button.getAttribute("aria-busy")).toBe("true");
    expect($("local-install-label").querySelector(".spinner")).not.toBeNull();
  });
});

describe("setup page permissions", () => {
  it("names the menu bar on macOS and the system tray elsewhere", async () => {
    const permissions = () =>
      document.querySelector('[data-step="permissions"]')!.textContent!;
    for (const [platform, place] of [
      ["darwin", "menu bar"],
      ["win32", "system tray"],
      ["linux", "system tray"],
    ] as const) {
      await openPage({ ...welcome(codex), platform }, "welcome");
      const words = permissions().replace(/\s+/g, " ");
      expect(words).toContain(`Change these later from the ${place} or`);
      expect(words).toContain(`Start in the ${place} when you log in.`);
      if (platform !== "darwin") expect(words).not.toContain("menu bar");
    }
  });
});

describe("setup page download progress", () => {
  const installing = (transfer?: SetupState["localServer"]["transfer"]) => {
    const base = state("installing");
    return {
      ...base,
      localServer: { ...base.localServer, ...(transfer ? { transfer } : {}) },
    };
  };

  it("says only the file's bytes when the tool counts one file", async () => {
    await openPage(
      installing({
        label: "Downloading Linger…",
        completed: 3 * GB,
        total: 4 * GB,
        bytesPerSecond: 50 * 1024 ** 2,
        partial: true,
      }),
    );
    expect($("installing-transfer-bytes").textContent).toBe(
      "This file: 3.0 GB of 4.0 GB · 50 MB/s",
    );
  });
});

describe("setup page slow runtime lookup", () => {
  beforeEach(() => {
    Element.prototype.scrollIntoView = () => {};
  });
  const withLocal = (
    phase: SetupState["localServer"]["phase"],
    fields: Partial<SetupState["localServer"]>,
  ): SetupState => {
    const base = state(phase);
    return { ...base, localServer: { ...base.localServer, ...fields } };
  };

  it("says what the bar waits on while the installer checks the runtime", async () => {
    const { push } = await openPage(withLocal("installing", {}));
    expect($("installing-waiting").hidden).toBe(true);
    push(withLocal("installing", { waiting: "runtime" }));
    expect($("installing-waiting").hidden).toBe(false);
    expect($("installing-waiting").textContent).toBe(
      "Checking the AI runtime on this computer. On some computers this takes a few minutes; the bar moves on once it finishes.",
    );
    push(withLocal("installing", {}));
    expect($("installing-waiting").hidden).toBe(true);
  });

  it("words a runtime lookup that did not finish, with Try Again", async () => {
    await openPage(
      withLocal("failed", {
        message:
          "Checking the AI runtime on this computer did not finish in time.",
        failure: "runtime_lookup_timed_out",
      }),
    );
    expect($("installing-waiting").hidden).toBe(true);
    expect($("installing-error").textContent).toBe(
      "Checking the AI runtime did not finish in 10 minutes. Try Again picks up the same check; if it stops again, save diagnostics and send them to Linger support.",
    );
    expect($("installing-actions").hidden).toBe(false);
    expect($("local-retry").hidden).toBe(false);
  });

  it("words both in Chinese", async () => {
    const { push } = await openPage(
      withLocal("installing", { waiting: "runtime" }),
      "installing",
      "zh-CN",
    );
    expect($("installing-waiting").textContent).toBe(zhCN.setup.waitingRuntime);
    push(
      withLocal("failed", {
        message: "Lost the connection to the installer.",
        failure: "runtime_lookup_unreachable",
      }),
    );
    expect($("installing-error").textContent).toBe(
      zhCN.setup.runtimeLookupUnreachable,
    );
  });
});

describe("setup page Send Diagnostics", () => {
  // A failure scrolls its actions into view, which jsdom lacks.
  beforeEach(() => {
    Element.prototype.scrollIntoView = () => {};
  });

  const failed = (
    diagnosticsSend?: SetupState["diagnosticsSend"],
  ): SetupState => {
    const base = state("failed");
    return {
      ...base,
      localServer: { ...base.localServer, message: "Services did not start" },
      ...(diagnosticsSend ? { diagnosticsSend } : {}),
    };
  };

  it("hides Send Diagnostics while no receiver is set up", async () => {
    await openPage(failed());
    expect($("installing-diagnostics").hidden).toBe(false);
    expect($("send-diagnostics").hidden).toBe(true);
    expect($("send-modal").hidden).toBe(true);
  });

  it("asks before sending and lists every file", async () => {
    const { run, push } = await openPage(failed({ phase: "idle" }));
    expect($("send-diagnostics").hidden).toBe(false);
    $("send-diagnostics").click();
    await vi.waitFor(() =>
      expect(run).toHaveBeenCalledWith({
        op: "diagnostics.send",
        action: "start",
      }),
    );
    push(failed({ phase: "preparing" }));
    expect($("send-modal").hidden).toBe(false);
    expect($("send-title").textContent).toBe("Preparing diagnostics");
    expect($("send-primary").hidden).toBe(true);
    push(
      failed({
        phase: "confirm",
        host: "diagnostics.example.com",
        files: ["summary.json", "desktop/logs/main.log"],
        bytes: 2048,
      }),
    );
    expect($("send-title").textContent).toBe(
      "Send diagnostics to diagnostics.example.com?",
    );
    expect($("send-lead").textContent).toContain("2 files, 2 KB");
    expect($("send-lead").textContent).toContain("home folder path");
    expect(
      [...$("send-files").querySelectorAll("li")].map((li) => li.textContent),
    ).toEqual(["summary.json", "desktop/logs/main.log"]);
    expect($("send-primary").textContent).toBe("Send");
    expect($("send-close").textContent).toBe("Cancel");
    $("send-primary").click();
    await vi.waitFor(() =>
      expect(run).toHaveBeenLastCalledWith({
        op: "diagnostics.send",
        action: "confirm",
      }),
    );
  });

  it("shows progress, then the report id to copy", async () => {
    const { run, push } = await openPage(failed({ phase: "idle" }));
    push(
      failed({
        phase: "sending",
        host: "diagnostics.example.com",
        sent: 512,
        total: 2048,
      }),
    );
    expect($("send-title").textContent).toBe("Sending diagnostics");
    expect($("send-lead").textContent).toBe(
      "Uploading to diagnostics.example.com… 25%",
    );
    expect($("send-track").hidden).toBe(false);
    expect($("send-fill").style.width).toBe("25%");
    expect($("send-close").hidden).toBe(true);
    push(
      failed({
        phase: "sent",
        host: "diagnostics.example.com",
        reportId: "LD-7K3Q9XPM",
      }),
    );
    expect($("send-report").hidden).toBe(false);
    expect($("send-report-id").textContent).toBe("LD-7K3Q9XPM");
    $("send-primary").click();
    await vi.waitFor(() =>
      expect($("send-primary").textContent).toBe("Copied"),
    );
    expect(run).toHaveBeenCalledWith({
      op: "diagnostics.send",
      action: "copy",
    });
    $("send-close").click();
    await vi.waitFor(() =>
      expect(run).toHaveBeenLastCalledWith({
        op: "diagnostics.send",
        action: "cancel",
      }),
    );
  });

  it("offers Try Again only when it can help", async () => {
    const { run, push } = await openPage(failed({ phase: "idle" }));
    push(failed({ phase: "failed", error: "Couldn't reach it", retry: true }));
    expect($("send-error").textContent).toBe("Couldn't reach it");
    expect($("send-primary").textContent).toBe("Try Again");
    $("send-primary").click();
    await vi.waitFor(() =>
      expect(run).toHaveBeenLastCalledWith({
        op: "diagnostics.send",
        action: "retry",
      }),
    );
    push(failed({ phase: "failed", error: "Too large", retry: false }));
    expect($("send-primary").hidden).toBe(true);
    expect($("send-lead").textContent).toContain("Save Diagnostics");
    expect($("send-close").textContent).toBe("Close");
  });
});

describe("setup page installation failure plan", () => {
  beforeEach(() => {
    Element.prototype.scrollIntoView = () => {};
  });

  it("shows data-kept guidance on installation failure and restores progress text on retry", async () => {
    const folder = "D:\\Software\\Linger";
    const errorMessage = `Windows private path validation failed: ${folder} is inside a linked folder. Use a current-user owned local directory without links or shared access.`;
    const base = state("failed");
    const failedState: SetupState = {
      ...base,
      platform: "win32",
      localServer: {
        ...base.localServer,
        message: errorMessage,
        location: { path: folder, custom: true },
        refusal: {
          code: "WINDOWS_PRIVATE_PATH_UNSAFE",
          reason: "UNSAFE_PARENT_LINK",
        },
      },
    };
    const { push } = await openPage(failedState);
    expect($("installing-error").textContent).toBe(errorMessage);
    expect($("installing-plan").textContent).toBe(
      "Your data is kept. Fix the problem and try again.",
    );
    push(state("installing"));
    expect($("installing-plan").textContent).toBe(
      "This takes a few minutes. You can keep working.",
    );
  });
});

describe("setup page in Chinese", () => {
  const zh = zhCN.setup;
  const fill = (text: string, values: Record<string, string>) =>
    text.replace(/\{(\w+)\}/gu, (_, name: string) => values[name]!);

  it("speaks the language it was served in", async () => {
    await openPage(welcome(codex), "welcome", "zh-CN");
    // The harness loads the body only; static text comes from data-t.
    expect(document.querySelector('[data-t="welcomeTitle"]')!.textContent).toBe(
      zh.welcomeTitle,
    );
    expect($("plan-summary").textContent).toBe(
      fill(zh.recommendedPlan, { plan: "Codex" }),
    );
    expect($("local-install-label").textContent).toBe(zh.quickInstall);
  });

  it("counts the download its way", async () => {
    const base = state("installing");
    await openPage(
      {
        ...base,
        localServer: {
          ...base.localServer,
          transfer: {
            label: "Downloading Linger…",
            completed: 3 * GB,
            total: 4 * GB,
            bytesPerSecond: 50 * 1024 ** 2,
            partial: true,
          },
        },
      },
      "installing",
      "zh-CN",
    );
    expect($("installing-transfer-bytes").textContent).toBe(
      `${fill(zh.thisFile, {
        amount: fill(zh.amountOf, { done: "3.0 GB", total: "4.0 GB" }),
      })} · 50 MB/s`,
    );
  });
});

describe("setup page install location and customizing layout", () => {
  const fill = (text: string, values: Record<string, string>) =>
    text.replace(/\{(\w+)\}/gu, (_, name: string) => values[name]!);
  const withLocation = (
    inspection: SetupInspection,
    location: SetupState["localServer"]["location"],
  ): SetupState => {
    const base = welcome(inspection);
    return {
      ...base,
      localServer: {
        ...base.localServer,
        location,
      },
    };
  };
  it("renders a quiet install-location bar and shows Reset only for custom folders (EN and zh-CN)", async () => {
    const { run, push } = await openPage(
      withLocation(codex, {
        path: "~/.linger",
        custom: false,
        freeBytes: 80 * GB,
        minFreeBytes: 20 * GB,
      }),
      "welcome",
    );
    expect($("install-location").hidden).toBe(false);
    expect($("install-location").dataset.warn).toBe("false");
    expect($("location-path").textContent).toBe("~/.linger");
    expect($("location-path").title).toBe("~/.linger");
    expect($("location-sub").hidden).toBe(true);
    expect($("location-sub").textContent).toBe("");
    expect($("location-reset").hidden).toBe(true);
    expect(($("local-install") as HTMLButtonElement).disabled).toBe(false);

    $("location-change").click();
    await vi.waitFor(() =>
      expect(run).toHaveBeenCalledWith({ op: "local.location.pick" }),
    );

    push(
      withLocation(codex, {
        path: "/Volumes/Data/Linger",
        custom: true,
        freeBytes: 120 * GB,
        minFreeBytes: 20 * GB,
      }),
    );
    expect($("install-location").dataset.warn).toBe("false");
    expect($("location-path").textContent).toBe("/Volumes/Data/Linger");
    expect($("location-reset").hidden).toBe(false);
    expect($("location-reset").textContent).toBe("Reset");
    $("location-reset").click();
    await vi.waitFor(() =>
      expect(run).toHaveBeenCalledWith({ op: "local.location.reset" }),
    );

    await openPage(
      withLocation(codex, {
        path: "/Volumes/Data/Linger",
        custom: true,
        freeBytes: 120 * GB,
        minFreeBytes: 20 * GB,
      }),
      "welcome",
      "zh-CN",
    );
    expect($("location-reset").hidden).toBe(false);
    expect($("location-reset").textContent).toBe(zhCN.setup.resetLocation);
  });

  it("warns and disables Quick Install when default disk space is below minFreeBytes in EN and zh-CN", async () => {
    await openPage(
      withLocation(codex, {
        path: "C:\\Users\\demo\\.linger",
        custom: false,
        freeBytes: 10 * GB,
        minFreeBytes: 20 * GB,
      }),
      "welcome",
    );
    expect($("install-location").dataset.warn).toBe("true");
    expect($("location-sub").hidden).toBe(false);
    expect($("location-sub").dataset.warn).toBe("true");
    expect($("location-sub").textContent).toBe(
      "Needs 20 GB free; this disk has 10 GB.",
    );
    expect(($("local-install") as HTMLButtonElement).disabled).toBe(true);
    expect($("location-reset").hidden).toBe(true);

    await openPage(
      withLocation(codex, {
        path: "C:\\Users\\demo\\.linger",
        custom: false,
        freeBytes: 10 * GB,
        minFreeBytes: 20 * GB,
      }),
      "welcome",
      "zh-CN",
    );
    expect($("install-location").dataset.warn).toBe("true");
    expect($("location-sub").hidden).toBe(false);
    expect($("location-sub").textContent).toBe(
      fill(zhCN.setup.locationSpaceLow, { needed: "20", free: "10" }),
    );
    expect(($("local-install") as HTMLButtonElement).disabled).toBe(true);
    expect($("location-reset").hidden).toBe(true);
  });

  it("gives location.error precedence over spaceLow and shows full error text with Reset", async () => {
    const errorMessage =
      "Linger can't write to this folder. Choose another one.";
    await openPage(
      withLocation(codex, {
        path: "~/.linger",
        custom: false,
        freeBytes: 5 * GB,
        minFreeBytes: 20 * GB,
        error: errorMessage,
      }),
      "welcome",
    );
    expect($("install-location").dataset.warn).toBe("true");
    expect($("location-sub").hidden).toBe(false);
    expect($("location-sub").textContent).toBe(errorMessage);
    expect(($("local-install") as HTMLButtonElement).disabled).toBe(true);
    expect($("location-reset").hidden).toBe(false);
  });

  it("syncs document.body.dataset.customizing when toggling Customize and leaving welcome", async () => {
    await openPage(welcome(codex), "welcome");
    expect(document.body.dataset.customizing).toBe("false");

    $("local-customize").click();
    expect(document.body.dataset.customizing).toBe("true");

    $("local-customize").click();
    expect(document.body.dataset.customizing).toBe("false");

    // Enter customizing, then leave welcome via a step transition: body flag resets to false.
    $("local-customize").click();
    expect(document.body.dataset.customizing).toBe("true");
    document
      .querySelector<HTMLButtonElement>('#team [data-go="server"]')!
      .click();
    expect(document.body.dataset.customizing).toBe("false");
  });

  it("handles legacy snapshots without freeBytes/minFreeBytes cleanly", async () => {
    await openPage(
      withLocation(codex, {
        path: "~/.linger",
        custom: false,
      }),
      "welcome",
    );
    expect($("install-location").hidden).toBe(false);
    expect($("install-location").dataset.warn).toBe("false");
    expect($("location-path").textContent).toBe("~/.linger");
    expect($("location-sub").hidden).toBe(true);
    expect(($("local-install") as HTMLButtonElement).disabled).toBe(false);
  });

  it("warns and disables Quick Install when freeBytes is 0", async () => {
    await openPage(
      withLocation(codex, {
        path: "~/.linger",
        custom: false,
        freeBytes: 0,
        minFreeBytes: 20 * GB,
      }),
      "welcome",
    );
    expect($("install-location").dataset.warn).toBe("true");
    expect($("location-sub").hidden).toBe(false);
    expect($("location-sub").textContent).toBe(
      "Needs 20 GB free; this disk has 0 GB.",
    );
    expect(($("local-install") as HTMLButtonElement).disabled).toBe(true);
    expect($("location-reset").hidden).toBe(true);
  });

  it("shows rejectedPath while location.error is active and restores location.path once cleared", async () => {
    const errorMessage =
      "Linger can't write to this folder. Choose another one.";
    const { push } = await openPage(
      withLocation(codex, {
        path: "~/.linger",
        custom: false,
        freeBytes: 80 * GB,
        minFreeBytes: 20 * GB,
        error: errorMessage,
        rejectedPath: "/Volumes/ReadOnly/Linger",
      }),
      "welcome",
    );
    expect($("install-location").dataset.warn).toBe("true");
    expect($("location-path").textContent).toBe("/Volumes/ReadOnly/Linger");
    expect($("location-path").title).toBe("/Volumes/ReadOnly/Linger");
    expect($("location-sub").hidden).toBe(false);
    expect($("location-sub").textContent).toBe(errorMessage);
    expect($("location-reset").hidden).toBe(false);
    expect(($("local-install") as HTMLButtonElement).disabled).toBe(true);

    push(
      withLocation(codex, {
        path: "~/.linger",
        custom: false,
        freeBytes: 80 * GB,
        minFreeBytes: 20 * GB,
      }),
    );
    expect($("install-location").dataset.warn).toBe("false");
    expect($("location-path").textContent).toBe("~/.linger");
    expect($("location-path").title).toBe("~/.linger");
    expect($("location-sub").hidden).toBe(true);
    expect($("location-reset").hidden).toBe(true);
    expect(($("local-install") as HTMLButtonElement).disabled).toBe(false);
  });
});

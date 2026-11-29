import { expect, test } from "vitest";
import { validateByok, validateInput, validateRetry } from "./validation.js";
test("drops the GPU and plan fields a desktop with local models still sends", () => {
  const input = validateInput({
    instance: "default",
    setupChoice: "pi",
    shareGpu: true,
    localModelsApproval: "a".repeat(64),
    localModelsReplan: true,
  });
  expect(input).toEqual({ instance: "default", setupChoice: "pi" });
  expect(() =>
    validateRetry({ localModelsApproval: "a".repeat(64) }),
  ).not.toThrow();
  expect(() => validateRetry({ password: "secret-password" })).toThrow();
});
test.each(["codex", "claude", "pi"])(
  "accepts explicit setup choice %s",
  (setupChoice) => {
    expect(validateInput({ instance: "default", setupChoice })).toMatchObject({
      setupChoice,
    });
  },
);
test.each(["auto", "local-models"])(
  "refuses setup choice %s, including the retired local models",
  (setupChoice) => {
    expect(() => validateInput({ instance: "default", setupChoice })).toThrow(
      "Invalid setup choice",
    );
  },
);
test.each([{ foundationModels: [] }, { preparation: "docker" }])(
  "rejects malformed selection %#",
  (options) => {
    expect(() => validateInput({ instance: "default", ...options })).toThrow();
  },
);

test("validates BYOK check and installation inputs", () => {
  expect(
    validateByok({
      baseUrl: "https://api.openai.com/",
      path: "/v1",
      endpoint: "/responses",
      protocol: "openai-responses",
      apiKey: "sk-test",
      modelId: "gpt-5.4",
      runtime: "codex",
    }),
  ).toMatchObject({
    baseUrl: "https://api.openai.com",
    path: "/v1",
    endpoint: "/responses",
    protocol: "openai-responses",
    modelId: "gpt-5.4",
    runtime: "codex",
  });
  expect(() =>
    validateByok({
      baseUrl: "https://api.openai.com",
      path: "v1",
      endpoint: "/responses",
      protocol: "openai-responses",
      modelId: "gpt-5.4",
    }),
  ).toThrow();
  expect(
    validateInput({
      instance: "default",
      setupChoice: "claude",
      byok: {
        baseUrl: "https://api.anthropic.com",
        path: "/v1",
        endpoint: "/messages",
        protocol: "anthropic",
        apiKey: "sk-ant-test",
        modelId: "claude-sonnet-4-6",
      },
    }),
  ).toMatchObject({
    setupChoice: "claude",
    byok: {
      baseUrl: "https://api.anthropic.com",
      modelId: "claude-sonnet-4-6",
      runtime: "claude",
    },
  });
  expect(() =>
    validateInput({
      instance: "default",
      setupChoice: "local-models",
      byok: {
        baseUrl: "https://api.openai.com",
        path: "/v1",
        endpoint: "/chat/completions",
        protocol: "openai-chat",
        modelId: "gpt-5.4",
      },
    }),
  ).toThrow();
});

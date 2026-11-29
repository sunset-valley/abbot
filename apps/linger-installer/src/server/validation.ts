import { validateByokConfiguration } from "@linger/local-installation/byok-source";
import type { components } from "@linger/wire-contracts/linger-installer/types";
type Input = components["schemas"]["InstallationInput"];
type Model = components["schemas"]["ModelConfiguration"];
type Byok = components["schemas"]["ByokConfiguration"];

export function validateByok(value: unknown): Byok {
  return validateByokConfiguration(value);
}
function object(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== "object" || Array.isArray(value))
    throw new Error("Invalid input");
  return value as Record<string, unknown>;
}
function fields(value: Record<string, unknown>, allowed: string[]) {
  if (Object.keys(value).some((key) => !allowed.includes(key)))
    throw new Error("Invalid input");
}
export function instanceName(value: unknown): string {
  if (typeof value !== "string" || !/^[a-z][a-z0-9-]{0,39}$/.test(value))
    throw new Error("Invalid instance");
  return value;
}
export function validateModel(value: unknown): Model {
  const model = object(value);
  fields(model, ["baseUrl", "model", "apiKey"]);
  if (
    typeof model.baseUrl !== "string" ||
    typeof model.model !== "string" ||
    !/^[-a-zA-Z0-9_./:]{1,256}$/.test(model.model) ||
    typeof model.apiKey !== "string" ||
    !model.apiKey.trim() ||
    model.apiKey.length > 16384 ||
    /[\r\n\0]/.test(model.apiKey)
  )
    throw new Error("Invalid model");
  const url = new URL(model.baseUrl);
  if (
    url.username ||
    url.password ||
    url.search ||
    url.hash ||
    !(
      url.protocol === "https:" ||
      (url.protocol === "http:" &&
        ["localhost", "127.0.0.1", "[::1]"].includes(url.hostname))
    )
  )
    throw new Error("Invalid model URL");
  return { baseUrl: model.baseUrl, model: model.model, apiKey: model.apiKey };
}
// Keys a desktop from a release that offered local models may still send;
// they name a GPU or model plan this installer no longer has, so they are
// dropped instead of refusing the request.
const RETIRED_LOCAL_MODEL_FIELDS = [
  "shareGpu",
  "localModelsApproval",
  "localModelsReplan",
];
/** A retry body carries only retired local model fields, which are ignored. */
export function validateRetry(value: unknown): void {
  if (value === undefined) return;
  fields(object(value), RETIRED_LOCAL_MODEL_FIELDS);
}
export function validateInput(value: unknown): Input {
  const input = { ...object(value) };
  fields(input, [
    ...RETIRED_LOCAL_MODEL_FIELDS,
    "setupChoice",
    "instance",
    "port",
    "email",
    "password",
    "computerName",
    "model",
    "runtimeModel",
    "byok",
    "preparation",
  ]);
  for (const key of RETIRED_LOCAL_MODEL_FIELDS) delete input[key];
  instanceName(input.instance);
  // A "local-models" choice is refused like any unknown one: no runtime here
  // serves local models any more.
  if (
    input.setupChoice !== undefined &&
    !["codex", "claude", "pi"].includes(String(input.setupChoice))
  )
    throw new Error("Invalid setup choice");
  if (
    input.preparation !== undefined &&
    !["codex", "claude", "pi"].includes(String(input.preparation))
  )
    throw new Error("Invalid dependency");
  if (
    input.preparation &&
    Object.keys(input).some(
      (key) => !["instance", "preparation", "setupChoice"].includes(key),
    )
  )
    throw new Error("Dependency jobs cannot change instance configuration");
  if (
    input.port !== undefined &&
    (!Number.isSafeInteger(input.port) ||
      Number(input.port) < 1024 ||
      Number(input.port) > 65535)
  )
    throw new Error("Invalid port");
  if (
    input.email !== undefined &&
    (typeof input.email !== "string" ||
      input.email.length > 320 ||
      !/^\S+@[^\s@]+\.[^\s@]+$/.test(input.email))
  )
    throw new Error("Invalid email");
  if (
    input.password !== undefined &&
    (typeof input.password !== "string" ||
      input.password.length < 8 ||
      input.password.length > 256 ||
      /\p{Cc}/u.test(input.password))
  )
    throw new Error("Invalid password");
  if (
    input.computerName !== undefined &&
    (typeof input.computerName !== "string" ||
      !input.computerName.trim() ||
      input.computerName.length > 120 ||
      /[\r\n\0]/.test(input.computerName))
  )
    throw new Error("Invalid computer name");
  if (input.model !== undefined) validateModel(input.model);
  if (input.runtimeModel !== undefined) validateModel(input.runtimeModel);
  if (input.byok !== undefined) {
    const byok = validateByok(input.byok);
    input.byok =
      byok.runtime === undefined &&
      (input.setupChoice === "codex" ||
        input.setupChoice === "claude" ||
        input.setupChoice === "pi")
        ? { ...byok, runtime: input.setupChoice }
        : byok;
  }
  return input as Input;
}

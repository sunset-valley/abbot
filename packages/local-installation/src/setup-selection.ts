import path from "node:path";
import {
  atomicPrivate,
  readPrivate,
  loadInstance,
  type Instance,
} from "./instance.js";
import { setupChoices, type SetupChoice } from "./setup-plan.js";
export function validateSetupChoice(
  value: unknown,
): asserts value is SetupChoice {
  if (!setupChoices.includes(value as SetupChoice))
    throw new Error("Invalid setup choice");
}
// Installs from releases that offered local models saved this choice, whose
// runtime was Pi; such an install keeps Pi with a cloud or BYOK model source.
const RETIRED_LOCAL_MODELS_CHOICE = "local-models";
export async function readSetupChoice(
  instance: Pick<Instance, "root"> | { name: string; home?: string },
): Promise<SetupChoice | undefined> {
  const loaded = "root" in instance ? instance : await loadInstance(instance);
  if (!loaded) return undefined;
  const saved = await readPrivate(path.join(loaded.root, "setup-choice.json"));
  if (!saved) return undefined;
  const value = JSON.parse(saved);
  if (!value || Object.keys(value).length !== 1)
    throw new Error("Invalid saved setup choice");
  if (value.choice === RETIRED_LOCAL_MODELS_CHOICE) return "pi";
  validateSetupChoice(value.choice);
  return value.choice;
}
/** Caller owns the instance lock. */
export async function writeSetupChoice(
  instance: Instance,
  choice: SetupChoice,
): Promise<void> {
  validateSetupChoice(choice);
  await atomicPrivate(
    path.join(instance.root, "setup-choice.json"),
    JSON.stringify({ choice }),
  );
}

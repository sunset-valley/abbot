import type { Schemas } from "@/lib/api";
import type { LocalComputer } from "./queries";

export type Runtime = Schemas["LocalComputerRuntime"];
export type Model = Schemas["AgentModel"];

/** What the form picks, each step narrowing the next. */
export interface Placement {
  computerId: string;
  runtimeType: string;
  model: string;
  effort: string;
  grantId: string;
}

export function readyRuntimes(
  computer: LocalComputer | undefined,
  keep?: string,
): Runtime[] {
  // A runtime its owner turned off takes no new agents; an agent already on
  // it keeps showing it so the form does not move it silently.
  return (computer?.runtimes ?? []).filter(
    (runtime) =>
      (runtime.status === "ready" && runtime.enabled !== false) ||
      runtime.type === keep,
  );
}

export function writableGrants(computer: LocalComputer | undefined) {
  return (computer?.workspace_grants ?? []).filter(
    (grant) => grant.mode === "workspace-write",
  );
}

function defaultModel(runtime: Runtime | undefined) {
  return (
    runtime?.models.find((model) => model.is_default) ?? runtime?.models[0]
  );
}

/**
 * Fills every field the current choice leaves open, keeping a value only while
 * the newly chosen parent still offers it. Effort "" means the model default.
 */
export function settlePlacement(
  computers: readonly LocalComputer[],
  draft: Partial<Placement>,
): Placement {
  const computer =
    computers.find((c) => c.computer_id === draft.computerId) ?? computers[0];
  const runtimes = readyRuntimes(computer, draft.runtimeType);
  const runtime =
    runtimes.find((r) => r.type === draft.runtimeType) ?? runtimes[0];
  const models = runtime?.models ?? [];
  const model =
    models.find((m) => m.id === draft.model) ??
    (draft.model && runtime?.type === draft.runtimeType && models.length === 0
      ? { id: draft.model, label: draft.model }
      : defaultModel(runtime));
  const efforts = model?.allowed_reasoning_effort ?? [];
  const grants = writableGrants(computer);
  return {
    computerId: computer?.computer_id ?? "",
    runtimeType: runtime?.type ?? "",
    model: model?.id ?? "",
    effort: draft.effort && efforts.includes(draft.effort) ? draft.effort : "",
    grantId:
      grants.find((g) => g.grant_id === draft.grantId)?.grant_id ??
      grants[0]?.grant_id ??
      "",
  };
}

export function runtimeConfig(
  placement: Placement,
): Schemas["AgentRuntimeConfig"] {
  return {
    model: placement.model,
    ...(placement.effort && { reasoning_effort: placement.effort }),
    placement: {
      type: "local",
      computer_id: placement.computerId,
      runtime_type: placement.runtimeType as Schemas["LocalRuntimeType"],
      workspace_grant_id: placement.grantId,
    },
  };
}

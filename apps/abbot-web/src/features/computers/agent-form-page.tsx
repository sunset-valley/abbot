import { useState, type FormEvent, type ReactNode } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { Button } from "@/components/ui/button";
import { Field } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { SettingsSection } from "@/features/settings/settings-layout";
import { t, type MessageKey } from "@/i18n";
import { ApiError } from "@/lib/api";
import {
  readyRuntimes,
  runtimeConfig,
  settlePlacement,
  writableGrants,
  type Placement,
} from "./agent-placement";
import {
  useAgents,
  useComputers,
  useCreateAgent,
  useUpdateAgent,
  type LocalComputer,
  type TenantAgent,
} from "./queries";

const saveErrors: Record<string, MessageKey> = {
  AGENT_CONFIGURATION_CONFLICT: "agents.conflict",
  AGENT_BUSY: "agents.busy",
  AGENT_LIMIT_REACHED: "agents.limit",
  AGENT_PLACEMENT_TARGET_UNAVAILABLE: "agents.placementUnavailable",
};

const controlClass =
  "h-10 w-full rounded-md border border-line bg-raised px-3 text-sm text-ink hover:border-line-strong focus:border-accent focus:ring-3 focus:ring-accent-soft focus:outline-none disabled:opacity-60";

function Labeled({
  id,
  label,
  hint,
  children,
}: {
  id: string;
  label: string;
  hint?: string;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="text-[13px] font-medium text-muted">
        {label}
      </label>
      {children}
      {hint && <p className="text-[12.5px] text-faint">{hint}</p>}
    </div>
  );
}

function Select({
  id,
  value,
  onChange,
  options,
}: {
  id: string;
  value: string;
  onChange: (value: string) => void;
  options: { value: string; label: string }[];
}) {
  return (
    <select
      id={id}
      value={value}
      onChange={(event) => onChange(event.target.value)}
      disabled={options.length === 0}
      className={controlClass}
    >
      {options.map((option) => (
        <option key={option.value} value={option.value}>
          {option.label}
        </option>
      ))}
    </select>
  );
}

function initialPlacement(agent: TenantAgent | undefined): Partial<Placement> {
  const placement = agent?.runtime.placement;
  return {
    computerId: placement?.computer_id,
    runtimeType: placement?.runtime_type,
    model: agent?.runtime.model,
    effort: agent?.runtime.reasoning_effort,
    grantId: placement?.workspace_grant_id,
  };
}

function AgentForm({
  tenantId,
  computers,
  agent,
}: {
  tenantId: string;
  computers: LocalComputer[];
  agent?: TenantAgent;
}) {
  const navigate = useNavigate();
  const create = useCreateAgent(tenantId);
  const update = useUpdateAgent(tenantId, agent?.actor.id ?? "");
  const [name, setName] = useState(agent?.actor.display_name ?? "");
  const [description, setDescription] = useState(agent?.description ?? "");
  const [instructions, setInstructions] = useState(agent?.instructions ?? "");
  const [shared, setShared] = useState(
    agent ? agent.visibility_scope === "workspace" : false,
  );
  const [placement, setPlacement] = useState(() =>
    settlePlacement(computers, initialPlacement(agent)),
  );
  const mutation = agent ? update : create;
  const listPath = `/t/${tenantId}/settings/agents`;

  const computer = computers.find(
    (c) => c.computer_id === placement.computerId,
  );
  const runtimes = readyRuntimes(computer, initialPlacement(agent).runtimeType);
  const runtime = runtimes.find((r) => r.type === placement.runtimeType);
  const model = runtime?.models.find((m) => m.id === placement.model);
  const grants = writableGrants(computer);
  const choose = (patch: Partial<Placement>) =>
    setPlacement((current) =>
      settlePlacement(computers, { ...current, ...patch }),
    );

  const complete =
    name.trim() &&
    instructions.trim() &&
    placement.runtimeType &&
    placement.model &&
    placement.grantId;

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!complete || mutation.isPending) return;
    const runtimeBody = runtimeConfig(placement);
    if (agent) {
      update.mutate(
        {
          expected_configuration_revision: agent.configuration_revision,
          name: name.trim(),
          description: description.trim(),
          instructions,
          runtime: runtimeBody,
        },
        { onSuccess: () => void navigate(listPath) },
      );
    } else {
      create.mutate(
        {
          name: name.trim(),
          ...(description.trim() && { description: description.trim() }),
          instructions,
          runtime: runtimeBody,
          visibility_scope: shared ? "workspace" : "sponsor",
        },
        { onSuccess: () => void navigate(listPath) },
      );
    }
  };

  const errorCode =
    mutation.error instanceof ApiError ? mutation.error.code : undefined;

  return (
    <form onSubmit={submit} className="flex flex-col gap-6">
      <SettingsSection
        title={agent ? agent.actor.display_name : t("agents.new")}
      >
        <Field
          label={t("agents.name")}
          value={name}
          maxLength={120}
          onChange={(event) => setName(event.target.value)}
        />
        <Field
          label={t("agents.description")}
          value={description}
          maxLength={2000}
          onChange={(event) => setDescription(event.target.value)}
        />
        <Labeled
          id="agent-instructions"
          label={t("agents.instructions")}
          hint={t("agents.instructionsHint")}
        >
          <textarea
            id="agent-instructions"
            value={instructions}
            rows={8}
            maxLength={50000}
            onChange={(event) => setInstructions(event.target.value)}
            className="w-full rounded-md border border-line bg-raised px-3 py-2 text-sm hover:border-line-strong focus:border-accent focus:ring-3 focus:ring-accent-soft focus:outline-none"
          />
        </Labeled>
      </SettingsSection>
      <SettingsSection title={t("agents.runtime")}>
        <div className="grid gap-4 sm:grid-cols-2">
          <Labeled id="agent-computer" label={t("agents.computer")}>
            <Select
              id="agent-computer"
              value={placement.computerId}
              onChange={(computerId) => choose({ computerId })}
              options={computers.map((c) => ({
                value: c.computer_id,
                label: `${c.display_name} · ${t(
                  c.status === "online"
                    ? "computers.online"
                    : "computers.offline",
                )}`,
              }))}
            />
          </Labeled>
          <Labeled id="agent-runtime" label={t("agents.runtime")}>
            <Select
              id="agent-runtime"
              value={placement.runtimeType}
              onChange={(runtimeType) => choose({ runtimeType })}
              options={runtimes.map((r) => ({
                value: r.type,
                label: r.version ? `${r.type} ${r.version}` : r.type,
              }))}
            />
          </Labeled>
          <Labeled id="agent-model" label={t("agents.model")}>
            <Select
              id="agent-model"
              value={placement.model}
              onChange={(value) => choose({ model: value })}
              options={(runtime?.models ?? []).map((m) => ({
                value: m.id,
                label: m.label,
              }))}
            />
          </Labeled>
          <Labeled id="agent-effort" label={t("agents.effort")}>
            <Select
              id="agent-effort"
              value={placement.effort}
              onChange={(effort) => choose({ effort })}
              options={[
                { value: "", label: t("agents.effortDefault") },
                ...(model?.allowed_reasoning_effort ?? []).map((effort) => ({
                  value: effort,
                  label: effort,
                })),
              ]}
            />
          </Labeled>
          <Labeled id="agent-workspace" label={t("agents.workspace")}>
            <Select
              id="agent-workspace"
              value={placement.grantId}
              onChange={(grantId) => choose({ grantId })}
              options={grants.map((g) => ({
                value: g.grant_id,
                label: g.label,
              }))}
            />
          </Labeled>
          {!agent && (
            <Labeled id="agent-visibility" label={t("agents.visibility")}>
              <Select
                id="agent-visibility"
                value={shared ? "workspace" : "sponsor"}
                onChange={(value) => setShared(value === "workspace")}
                options={[
                  { value: "sponsor", label: t("agents.private") },
                  { value: "workspace", label: t("agents.shared") },
                ]}
              />
            </Labeled>
          )}
        </div>
        {runtimes.length === 0 && (
          <p className="text-[12.5px] text-warning">{t("agents.noRuntime")}</p>
        )}
        {runtimes.length > 0 && grants.length === 0 && (
          <p className="text-[12.5px] text-warning">
            {t("agents.noWorkspace")}
          </p>
        )}
      </SettingsSection>
      {mutation.isError && (
        <p className="text-danger">
          {t((errorCode && saveErrors[errorCode]) || "agents.saveFailed")}
        </p>
      )}
      <div className="flex justify-end gap-2">
        <Link
          to={listPath}
          className="flex h-9 items-center rounded-md px-3.5 text-sm font-medium text-muted hover:bg-hover hover:text-ink"
        >
          {t("agents.cancel")}
        </Link>
        <Button type="submit" loading={mutation.isPending} disabled={!complete}>
          {agent ? t("agents.save") : t("agents.create")}
        </Button>
      </div>
    </form>
  );
}

/** settings/agents/new and settings/agents/:agentId. */
export function AgentFormPage() {
  const { tenantId = "", agentId } = useParams();
  const computers = useComputers(tenantId);
  const agents = useAgents(tenantId);
  if (computers.isPending || (agentId && agents.isPending))
    return (
      <div className="grid place-items-center py-10 text-faint">
        <Spinner />
      </div>
    );
  const agent = agentId
    ? agents.data?.find((item) => item.actor.id === agentId)
    : undefined;
  if (agentId && !agent)
    return <p className="text-muted">{t("agents.notFound")}</p>;
  if (!computers.data || computers.data.length === 0)
    return <p className="text-muted">{t("agents.needComputer")}</p>;
  return (
    <AgentForm
      // After a conflict the refetched revision arrives as a prop, so the
      // reader's edits stay and the next save is checked against it.
      key={agent?.actor.id ?? "new"}
      tenantId={tenantId}
      computers={computers.data}
      agent={agent}
    />
  );
}

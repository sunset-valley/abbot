import { MessageSquare, Pencil, Plus, Trash2 } from "lucide-react";
import { Link, useNavigate, useParams } from "react-router";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { cn } from "@/components/ui/cn";
import { Spinner } from "@/components/ui/spinner";
import { useSession } from "@/features/auth/session";
import { SettingsSection } from "@/features/settings/settings-layout";
import { t, type MessageKey } from "@/i18n";
import { ApiError } from "@/lib/api";
import {
  useAgentAvailability,
  useAgents,
  useComputers,
  useDeleteAgent,
  useOpenDirectRoom,
  type AgentAvailability,
  type TenantAgent,
} from "./queries";

const availabilityTone = {
  online: "bg-success",
  error: "bg-danger",
  offline: "bg-faint",
  unknown: "bg-faint",
} as const;

const deleteErrors: Record<string, MessageKey> = {
  PENDING_CARD_DECISION: "agents.pendingCard",
  AGENT_BUSY: "agents.busy",
};

function AgentRow({
  agent,
  availability,
  computerName,
  tenantId,
  isOwner,
}: {
  agent: TenantAgent;
  availability?: AgentAvailability;
  computerName?: string;
  tenantId: string;
  isOwner: boolean;
}) {
  const navigate = useNavigate();
  const remove = useDeleteAgent(tenantId);
  const direct = useOpenDirectRoom(tenantId);
  const name = agent.actor.display_name;
  const status = availability?.availability.status ?? "unknown";
  const placement = agent.runtime.placement;
  const errorCode =
    remove.error instanceof ApiError ? remove.error.code : undefined;

  const message = () =>
    direct.mutate(agent.actor.id, {
      onSuccess: (room) => void navigate(`/t/${tenantId}/rooms/${room.id}`),
    });

  const onDelete = () => {
    if (window.confirm(t("agents.deleteConfirm", { name })))
      remove.mutate(agent.actor.id);
  };

  return (
    <div className="flex flex-col gap-2 rounded-md border border-line bg-raised p-4">
      <div className="flex items-start gap-3">
        <Avatar id={agent.actor.id} name={name} kind="agent" size={36} />
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-semibold">{name}</span>
            {agent.agent_type === "anotherme" && (
              <span className="rounded-sm bg-accent-soft px-1.5 text-[11.5px] font-medium text-accent">
                {t("agents.anotherMe")}
              </span>
            )}
            <span
              className="flex items-center gap-1 text-[12px] text-muted"
              title={availability?.availability.reason}
            >
              <span
                className={cn(
                  "size-1.5 rounded-full",
                  availabilityTone[status],
                )}
              />
              {availability?.availability.label}
            </span>
          </div>
          {agent.description && (
            <p className="text-[13px] text-muted">{agent.description}</p>
          )}
          <p className="mt-0.5 text-[12px] text-faint">
            {[
              placement?.runtime_type,
              agent.runtime.model,
              computerName,
              t(
                agent.visibility_scope === "workspace"
                  ? "agents.shared"
                  : "agents.private",
              ),
              !isOwner &&
                t("agents.notOwner", { name: agent.created_by.display_name }),
            ]
              .filter(Boolean)
              .join(" · ")}
          </p>
        </div>
        <div className="flex shrink-0 gap-1">
          <Button
            size="sm"
            variant="secondary"
            onClick={message}
            loading={direct.isPending}
          >
            <MessageSquare className="size-3.5" />
            {t("agents.message")}
          </Button>
          {isOwner && (
            <Link
              to={`/t/${tenantId}/settings/agents/${agent.actor.id}`}
              title={t("agents.edit")}
              aria-label={t("agents.edit")}
              className="grid size-7 place-items-center rounded-sm text-muted hover:bg-hover hover:text-ink"
            >
              <Pencil className="size-3.5" />
            </Link>
          )}
          {isOwner && agent.agent_type !== "anotherme" && (
            <button
              type="button"
              onClick={onDelete}
              disabled={remove.isPending}
              title={t("agents.delete")}
              aria-label={t("agents.delete")}
              className="grid size-7 place-items-center rounded-sm text-muted hover:bg-danger-soft hover:text-danger disabled:opacity-50"
            >
              <Trash2 className="size-3.5" />
            </button>
          )}
        </div>
      </div>
      {remove.isError && (
        <p className="text-[12.5px] text-danger">
          {t((errorCode && deleteErrors[errorCode]) || "agents.saveFailed")}
        </p>
      )}
    </div>
  );
}

export function AgentsPage() {
  const { tenantId = "" } = useParams();
  const agents = useAgents(tenantId);
  const availability = useAgentAvailability(tenantId);
  const computers = useComputers(tenantId);
  const session = useSession();
  const selfIds = new Set(
    session.data?.identity.actors.map((actor) => actor.id) ?? [],
  );
  const computerNames = new Map(
    computers.data?.map((computer) => [
      computer.computer_id,
      computer.display_name,
    ]) ?? [],
  );
  const hasComputer = (computers.data?.length ?? 0) > 0;

  return (
    <>
      <p className="text-muted">{t("agents.intro")}</p>
      <SettingsSection
        title={t("settings.agents")}
        action={
          hasComputer ? (
            <Link
              to={`/t/${tenantId}/settings/agents/new`}
              className="flex h-7 items-center gap-1.5 rounded-sm bg-accent px-2.5 text-[13px] font-medium text-on-accent hover:bg-accent-hover"
            >
              <Plus className="size-3.5" />
              {t("agents.new")}
            </Link>
          ) : undefined
        }
      >
        {!computers.isPending && !hasComputer && (
          <p className="rounded-md bg-sunken px-3 py-2 text-[13px] text-muted">
            {t("agents.needComputer")}{" "}
            <Link
              to={`/t/${tenantId}/settings/computers`}
              className="font-medium text-accent hover:underline"
            >
              {t("computers.connect")}
            </Link>
          </p>
        )}
        {agents.isPending ? (
          <div className="grid place-items-center py-6 text-faint">
            <Spinner />
          </div>
        ) : agents.isError ? (
          <p className="text-danger">{t("error.title")}</p>
        ) : agents.data.length === 0 ? (
          <p className="text-faint">{t("agents.empty")}</p>
        ) : (
          agents.data.map((agent) => (
            <AgentRow
              key={agent.actor.id}
              agent={agent}
              availability={availability.data?.get(agent.actor.id)}
              computerName={
                agent.runtime.placement?.computer_id
                  ? computerNames.get(agent.runtime.placement.computer_id)
                  : undefined
              }
              tenantId={tenantId}
              isOwner={selfIds.has(agent.created_by.id)}
            />
          ))
        )}
      </SettingsSection>
    </>
  );
}

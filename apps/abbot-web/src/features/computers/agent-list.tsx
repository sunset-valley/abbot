import { MessageSquare, Pencil, Trash2 } from "lucide-react";
import { Link, useNavigate } from "react-router";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { cn } from "@/components/ui/cn";
import { useSession } from "@/features/auth/session";
import { t, type MessageKey } from "@/i18n";
import { ApiError } from "@/lib/api";
import {
  useAgentAvailability,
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
  editPath,
  tenantId,
  isOwner,
}: {
  agent: TenantAgent;
  availability?: AgentAvailability;
  editPath?: string;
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
    const prompt =
      agent.agent_type === "anotherme"
        ? "agents.deleteAnotherMeConfirm"
        : "agents.deleteConfirm";
    if (window.confirm(t(prompt, { name }))) remove.mutate(agent.actor.id);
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
          {isOwner && editPath && (
            <Link
              to={editPath}
              title={t("agents.edit")}
              aria-label={t("agents.edit")}
              className="grid size-7 place-items-center rounded-sm text-muted hover:bg-hover hover:text-ink"
            >
              <Pencil className="size-3.5" />
            </Link>
          )}
          {isOwner && (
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

/** Agents placed on one computer, or with no computer when `computerId` is unset. */
export function AgentList({
  tenantId,
  agents,
  computerId,
}: {
  tenantId: string;
  agents: readonly TenantAgent[];
  computerId?: string;
}) {
  const availability = useAgentAvailability(tenantId);
  const session = useSession();
  const selfIds = new Set(
    session.data?.identity.actors.map((actor) => actor.id) ?? [],
  );
  return agents.map((agent) => (
    <AgentRow
      key={agent.actor.id}
      agent={agent}
      availability={availability.data?.get(agent.actor.id)}
      editPath={
        computerId &&
        `/t/${tenantId}/settings/computers/${computerId}/agents/${agent.actor.id}`
      }
      tenantId={tenantId}
      isOwner={selfIds.has(agent.created_by.id)}
    />
  ));
}

/** Groups agents by the computer they run on; "" holds the unplaced ones. */
export function agentsByComputer(agents: readonly TenantAgent[]) {
  const groups = new Map<string, TenantAgent[]>();
  for (const agent of agents) {
    const key = agent.runtime.placement?.computer_id ?? "";
    groups.set(key, [...(groups.get(key) ?? []), agent]);
  }
  return groups;
}

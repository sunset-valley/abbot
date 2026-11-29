import { ChevronLeft, Folder, Monitor, Plus } from "lucide-react";
import { Link, useNavigate, useParams } from "react-router";
import { Button } from "@/components/ui/button";
import { cn } from "@/components/ui/cn";
import { Spinner } from "@/components/ui/spinner";
import { SettingsSection } from "@/features/settings/settings-layout";
import { t, type MessageKey } from "@/i18n";
import { ApiError } from "@/lib/api";
import { AgentList, agentsByComputer } from "./agent-list";
import { ComputerStatus, computerMeta } from "./computers-page";
import {
  useAgents,
  useComputers,
  useRemoveComputer,
  useSetRuntimeEnabled,
  type LocalComputer,
} from "./queries";

const removeErrors: Record<string, MessageKey> = {
  LOCAL_COMPUTER_HAS_AGENTS: "computers.hasAgents",
  LOCAL_COMPUTER_BUSY: "computers.busy",
};

function ComputerDetails({
  computer,
  tenantId,
}: {
  computer: LocalComputer;
  tenantId: string;
}) {
  const navigate = useNavigate();
  const remove = useRemoveComputer(tenantId);
  const errorCode =
    remove.error instanceof ApiError ? remove.error.code : undefined;

  const onRemove = () => {
    if (
      window.confirm(
        t("computers.removeConfirm", { name: computer.display_name }),
      )
    )
      remove.mutate(computer.computer_id, {
        onSuccess: () => void navigate(`/t/${tenantId}/settings/computers`),
      });
  };

  return (
    <div className="flex flex-col gap-3 rounded-md border border-line bg-raised p-4">
      <div className="flex items-start gap-3">
        <Monitor className="mt-0.5 size-5 shrink-0 text-faint" />
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-semibold">{computer.display_name}</span>
            <ComputerStatus computer={computer} />
          </div>
          <div className="text-[12.5px] text-faint">
            {computerMeta(computer)}
          </div>
        </div>
        <Button
          size="sm"
          variant="ghost"
          loading={remove.isPending}
          onClick={onRemove}
        >
          {t("computers.remove")}
        </Button>
      </div>
      {remove.isError && (
        <p className="text-[12.5px] text-danger">
          {t(
            (errorCode && removeErrors[errorCode]) || "computers.removeFailed",
          )}
        </p>
      )}
      {computer.workspace_grants.length > 0 && (
        <div>
          <h3 className="mb-1 text-[12px] font-medium text-muted">
            {t("computers.workspaces")}
          </h3>
          <ul className="flex flex-col gap-0.5 text-[12.5px]">
            {computer.workspace_grants.map((grant) => (
              <li key={grant.grant_id} className="flex items-center gap-1.5">
                <Folder className="size-3.5 text-faint" />
                <span className="truncate">{grant.label}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}

/** Accessible on/off switch; the label names what it turns on. */
function Switch({
  checked,
  disabled,
  label,
  onChange,
}: {
  checked: boolean;
  disabled?: boolean;
  label: string;
  onChange: (checked: boolean) => void;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={cn(
        "relative h-5 w-9 shrink-0 rounded-full transition-colors disabled:opacity-50",
        checked ? "bg-accent" : "bg-line-strong",
      )}
    >
      <span
        className={cn(
          "absolute top-0.5 left-0.5 size-4 rounded-full bg-white shadow-sm transition-transform",
          checked && "translate-x-4",
        )}
      />
    </button>
  );
}

/** The runtimes this computer reports, each with its own on/off switch. */
function ProviderSection({
  computer,
  tenantId,
}: {
  computer: LocalComputer;
  tenantId: string;
}) {
  const toggle = useSetRuntimeEnabled(tenantId, computer.computer_id);
  const error = toggle.error instanceof ApiError ? toggle.error : undefined;
  const inUse = error?.code === "LOCAL_COMPUTER_RUNTIME_IN_USE";
  return (
    <SettingsSection title={t("computers.providers")}>
      <p className="text-[13px] text-muted">{t("computers.providersHint")}</p>
      {computer.runtimes.length === 0 ? (
        <p className="text-faint">{t("computers.noRuntimes")}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-line">
          {computer.runtimes.map((runtime) => {
            const on = runtime.enabled !== false;
            return (
              <li
                key={runtime.type}
                className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0"
              >
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className={cn("font-medium", !on && "text-muted")}>
                      {runtime.type}
                    </span>
                    {runtime.version && (
                      <span className="truncate text-[12.5px] text-faint">
                        {runtime.version}
                      </span>
                    )}
                  </div>
                </div>
                <span
                  className={cn(
                    "text-[12.5px]",
                    !on
                      ? "text-faint"
                      : runtime.status === "ready"
                        ? "text-success"
                        : "text-warning",
                  )}
                >
                  {on
                    ? t(`runtime.${runtime.status}`)
                    : t("computers.runtimeOff")}
                </span>
                <Switch
                  checked={on}
                  disabled={toggle.isPending}
                  label={t("computers.runtimeSwitch", { name: runtime.type })}
                  onChange={(enabled) =>
                    toggle.mutate({ runtimeType: runtime.type, enabled })
                  }
                />
              </li>
            );
          })}
        </ul>
      )}
      {error && (
        <p className="text-[12.5px] text-danger">
          {inUse
            ? t("computers.runtimeInUse", {
                names: error.details
                  .filter((detail) => detail.field === "agents")
                  .map((detail) => detail.reason)
                  .join(", "),
              })
            : t("computers.runtimeSwitchFailed")}
        </p>
      )}
    </SettingsSection>
  );
}

/** settings/computers/:computerId: one computer and the agents on it. */
export function ComputerPage() {
  const { tenantId = "", computerId = "" } = useParams();
  const computers = useComputers(tenantId);
  const agents = useAgents(tenantId);
  const listPath = `/t/${tenantId}/settings/computers`;
  if (computers.isPending)
    return (
      <div className="grid place-items-center py-10 text-faint">
        <Spinner />
      </div>
    );
  const computer = computers.data?.find((c) => c.computer_id === computerId);
  const mine = agentsByComputer(agents.data ?? []).get(computerId) ?? [];
  return (
    <>
      <Link
        to={listPath}
        className="-mb-2 flex w-fit items-center gap-1 text-[13px] text-muted hover:text-ink"
      >
        <ChevronLeft className="size-4" />
        {t("settings.computers")}
      </Link>
      {!computer ? (
        <p className="text-muted">{t("computers.notFound")}</p>
      ) : (
        <>
          <ComputerDetails computer={computer} tenantId={tenantId} />
          <ProviderSection computer={computer} tenantId={tenantId} />
          <SettingsSection
            title={t("settings.agents")}
            action={
              <Link
                to={`${listPath}/${computerId}/agents/new`}
                className="flex h-7 items-center gap-1.5 rounded-sm bg-accent px-2.5 text-[13px] font-medium text-on-accent hover:bg-accent-hover"
              >
                <Plus className="size-3.5" />
                {t("agents.new")}
              </Link>
            }
          >
            {agents.isPending ? (
              <div className="grid place-items-center py-6 text-faint">
                <Spinner />
              </div>
            ) : agents.isError ? (
              <p className="text-danger">{t("error.title")}</p>
            ) : mine.length === 0 ? (
              <p className="text-faint">{t("agents.empty")}</p>
            ) : (
              <AgentList
                tenantId={tenantId}
                agents={mine}
                computerId={computerId}
              />
            )}
          </SettingsSection>
        </>
      )}
    </>
  );
}

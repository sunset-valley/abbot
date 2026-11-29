import { Check, Copy, Folder, Monitor } from "lucide-react";
import { useState } from "react";
import { useParams } from "react-router";
import { Button } from "@/components/ui/button";
import { cn } from "@/components/ui/cn";
import { Spinner } from "@/components/ui/spinner";
import { SettingsSection } from "@/features/settings/settings-layout";
import { t, type MessageKey } from "@/i18n";
import { ApiError } from "@/lib/api";
import { formatListTime } from "@/features/rooms/format";
import { useComputers, useRemoveComputer, type LocalComputer } from "./queries";

type Platform = "unix" | "windows";

/** The release the Agent Service serves at /install/ for this deployment. */
function installCommand(platform: Platform, origin: string) {
  return platform === "windows"
    ? `irm '${origin}/install/linger-computer.ps1' | iex`
    : `curl -fsSL "${origin}/install/linger-computer.sh" | bash`;
}

function ConnectPanel() {
  const [platform, setPlatform] = useState<Platform>(() =>
    navigator.userAgent.includes("Windows") ? "windows" : "unix",
  );
  const [copied, setCopied] = useState(false);
  const command = installCommand(platform, window.location.origin);

  const copy = () => {
    void navigator.clipboard.writeText(command).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  };

  return (
    <SettingsSection title={t("computers.connect")}>
      <p className="text-muted">{t("computers.connectHint")}</p>
      <div className="flex gap-1">
        {(["unix", "windows"] as const).map((value) => (
          <button
            key={value}
            type="button"
            onClick={() => setPlatform(value)}
            aria-pressed={platform === value}
            className={cn(
              "h-7 rounded-sm px-2.5 text-[12.5px] font-medium",
              platform === value
                ? "bg-hover text-ink"
                : "text-muted hover:text-ink",
            )}
          >
            {t(value === "unix" ? "computers.unix" : "computers.windows")}
          </button>
        ))}
      </div>
      <div className="flex items-center gap-2 rounded-md border border-line bg-sunken py-1.5 pr-1.5 pl-3">
        <code className="min-w-0 flex-1 truncate font-mono text-[12.5px]">
          {command}
        </code>
        <Button size="sm" variant="secondary" onClick={copy}>
          {copied ? (
            <Check className="size-3.5" />
          ) : (
            <Copy className="size-3.5" />
          )}
          {copied ? t("computers.copied") : t("computers.copy")}
        </Button>
      </div>
    </SettingsSection>
  );
}

const removeErrors: Record<string, MessageKey> = {
  LOCAL_COMPUTER_HAS_AGENTS: "computers.hasAgents",
  LOCAL_COMPUTER_BUSY: "computers.busy",
};

function ComputerCard({
  computer,
  tenantId,
}: {
  computer: LocalComputer;
  tenantId: string;
}) {
  const remove = useRemoveComputer(tenantId);
  const online = computer.status === "online";
  const errorCode =
    remove.error instanceof ApiError ? remove.error.code : undefined;

  const onRemove = () => {
    if (
      window.confirm(
        t("computers.removeConfirm", { name: computer.display_name }),
      )
    )
      remove.mutate(computer.computer_id);
  };

  return (
    <div className="flex flex-col gap-3 rounded-md border border-line bg-raised p-4">
      <div className="flex items-start gap-3">
        <Monitor className="mt-0.5 size-5 shrink-0 text-faint" />
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-semibold">{computer.display_name}</span>
            <span
              className={cn(
                "flex items-center gap-1 text-[12px]",
                online ? "text-success" : "text-faint",
              )}
            >
              <span
                className={cn(
                  "size-1.5 rounded-full",
                  online ? "bg-success" : "bg-faint",
                )}
              />
              {t(online ? "computers.online" : "computers.offline")}
            </span>
            {computer.upgrade_required && (
              <span className="rounded-sm bg-marker-soft px-1.5 text-[11.5px] font-medium text-marker">
                {t("computers.upgrade")}
              </span>
            )}
          </div>
          <div className="text-[12.5px] text-faint">
            {[
              computer.platform,
              computer.daemon_version && `v${computer.daemon_version}`,
              !online &&
                computer.last_seen_at &&
                t("computers.lastSeen", {
                  time: formatListTime(computer.last_seen_at),
                }),
            ]
              .filter(Boolean)
              .join(" · ")}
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
      <div className="grid gap-3 sm:grid-cols-2">
        <div>
          <h3 className="mb-1 text-[12px] font-medium text-muted">
            {t("computers.runtimes")}
          </h3>
          {computer.runtimes.length === 0 ? (
            <p className="text-[12.5px] text-faint">
              {t("computers.noRuntimes")}
            </p>
          ) : (
            <ul className="flex flex-col gap-0.5 text-[12.5px]">
              {computer.runtimes.map((runtime) => (
                <li key={runtime.type} className="flex items-center gap-2">
                  <span className="font-medium">{runtime.type}</span>
                  {runtime.version && (
                    <span className="text-faint">{runtime.version}</span>
                  )}
                  <span
                    className={cn(
                      "ml-auto",
                      runtime.status === "ready"
                        ? "text-success"
                        : "text-warning",
                    )}
                  >
                    {t(`runtime.${runtime.status}`)}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>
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
    </div>
  );
}

export function ComputersPage() {
  const { tenantId = "" } = useParams();
  const computers = useComputers(tenantId);
  return (
    <>
      <p className="text-muted">{t("computers.intro")}</p>
      <SettingsSection title={t("settings.computers")}>
        {computers.isPending ? (
          <div className="grid place-items-center py-6 text-faint">
            <Spinner />
          </div>
        ) : computers.isError ? (
          <p className="text-danger">{t("error.title")}</p>
        ) : computers.data.length === 0 ? (
          <p className="text-faint">{t("computers.empty")}</p>
        ) : (
          computers.data.map((computer) => (
            <ComputerCard
              key={computer.computer_id}
              computer={computer}
              tenantId={tenantId}
            />
          ))
        )}
      </SettingsSection>
      <ConnectPanel />
    </>
  );
}

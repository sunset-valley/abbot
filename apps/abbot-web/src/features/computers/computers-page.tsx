import { Check, ChevronRight, Copy, Monitor } from "lucide-react";
import { useState } from "react";
import { Link, useParams } from "react-router";
import { Button } from "@/components/ui/button";
import { cn } from "@/components/ui/cn";
import { Spinner } from "@/components/ui/spinner";
import { SettingsSection } from "@/features/settings/settings-layout";
import { t } from "@/i18n";
import { formatListTime } from "@/features/rooms/format";
import { AgentList, agentsByComputer } from "./agent-list";
import { useAgents, useComputers, type LocalComputer } from "./queries";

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

/** Online state, shared by the list and the computer page. */
export function ComputerStatus({ computer }: { computer: LocalComputer }) {
  const online = computer.status === "online";
  return (
    <>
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
    </>
  );
}

export function computerMeta(computer: LocalComputer) {
  return [
    computer.platform,
    computer.daemon_version && `v${computer.daemon_version}`,
    computer.status !== "online" &&
      computer.last_seen_at &&
      t("computers.lastSeen", { time: formatListTime(computer.last_seen_at) }),
  ]
    .filter(Boolean)
    .join(" · ");
}

export function ComputersPage() {
  const { tenantId = "" } = useParams();
  const computers = useComputers(tenantId);
  const agents = useAgents(tenantId);
  const groups = agentsByComputer(agents.data ?? []);
  const known = new Set(computers.data?.map((c) => c.computer_id));
  // Agents whose computer is gone or was never set have no page of their own.
  const unplaced = [...groups]
    .filter(([computerId]) => !known.has(computerId))
    .flatMap(([, list]) => list);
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
            <Link
              key={computer.computer_id}
              to={`/t/${tenantId}/settings/computers/${computer.computer_id}`}
              className="flex items-center gap-3 rounded-md border border-line bg-raised p-4 hover:border-line-strong"
            >
              <Monitor className="size-5 shrink-0 text-faint" />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-semibold">{computer.display_name}</span>
                  <ComputerStatus computer={computer} />
                </div>
                <div className="text-[12.5px] text-faint">
                  {computerMeta(computer)}
                </div>
              </div>
              <span className="shrink-0 text-[12.5px] text-muted">
                {t("computers.agentCount", {
                  count: String(groups.get(computer.computer_id)?.length ?? 0),
                })}
              </span>
              <ChevronRight className="size-4 shrink-0 text-faint" />
            </Link>
          ))
        )}
      </SettingsSection>
      {unplaced.length > 0 && (
        <SettingsSection title={t("computers.unplaced")}>
          <p className="text-[13px] text-muted">
            {t("computers.unplacedHint")}
          </p>
          <AgentList tenantId={tenantId} agents={unplaced} />
        </SettingsSection>
      )}
      <ConnectPanel />
    </>
  );
}

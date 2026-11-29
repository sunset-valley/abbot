import { Bot, Monitor, SlidersHorizontal } from "lucide-react";
import type { ReactNode } from "react";
import { NavLink, Outlet, useParams } from "react-router";
import { cn } from "@/components/ui/cn";
import { t } from "@/i18n";

function Tab({
  to,
  icon,
  label,
  end = false,
}: {
  to: string;
  icon: ReactNode;
  label: string;
  end?: boolean;
}) {
  return (
    <NavLink
      to={to}
      end={end}
      className={({ isActive }) =>
        cn(
          "flex h-8 items-center gap-2 rounded-md px-2.5 text-[13.5px] font-medium transition-colors [&_svg]:size-4",
          isActive
            ? "bg-hover text-ink"
            : "text-muted hover:bg-hover hover:text-ink",
        )
      }
    >
      {icon}
      {label}
    </NavLink>
  );
}

/** Settings sections share one page frame with a section list on the left. */
export function SettingsLayout() {
  const { tenantId = "" } = useParams();
  const base = `/t/${tenantId}/settings`;
  return (
    <div className="flex h-full">
      <nav className="flex w-52 shrink-0 flex-col gap-0.5 border-r border-line bg-surface/60 px-2 pt-4">
        <h1 className="px-2.5 pb-3 text-[15px] font-semibold">
          {t("settings.title")}
        </h1>
        <Tab
          to={base}
          end
          icon={<SlidersHorizontal />}
          label={t("settings.general")}
        />
        <Tab
          to={`${base}/computers`}
          icon={<Monitor />}
          label={t("settings.computers")}
        />
        <Tab
          to={`${base}/agents`}
          icon={<Bot />}
          label={t("settings.agents")}
        />
      </nav>
      <div className="min-w-0 flex-1 overflow-y-auto">
        <div className="mx-auto flex max-w-3xl flex-col gap-6 px-6 py-10">
          <Outlet />
        </div>
      </div>
    </div>
  );
}

export function SettingsSection({
  title,
  action,
  children,
}: {
  title: string;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="rounded-lg border border-line bg-surface">
      <header className="flex items-center justify-between gap-3 border-b border-line px-5 py-3">
        <h2 className="text-[13.5px] font-semibold">{title}</h2>
        {action}
      </header>
      <div className="flex flex-col gap-4 px-5 py-4">{children}</div>
    </section>
  );
}

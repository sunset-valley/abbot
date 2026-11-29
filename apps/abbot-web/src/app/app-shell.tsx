import {
  BookOpen,
  LibraryBig,
  MessagesSquare,
  PanelLeftClose,
  PanelLeftOpen,
  Settings,
} from "lucide-react";
import { useState, type ReactNode } from "react";
import { NavLink, Outlet, useMatch, useParams } from "react-router";
import { cn } from "@/components/ui/cn";
import { Logo, LogoMark } from "@/components/ui/logo";
import { useLiveEvents } from "@/features/rooms/live-events";
import { t } from "@/i18n";

const COLLAPSED_KEY = "abbot.sidebarCollapsed";

function readCollapsed() {
  try {
    return localStorage.getItem(COLLAPSED_KEY) === "1";
  } catch {
    return false;
  }
}

function NavItem({
  to,
  icon,
  label,
  collapsed,
  quiet = false,
}: {
  to: string;
  icon: ReactNode;
  label: string;
  collapsed: boolean;
  /** Shows the active page by text color only; the background is for hover. */
  quiet?: boolean;
}) {
  return (
    <NavLink
      to={to}
      title={collapsed ? label : undefined}
      aria-label={collapsed ? label : undefined}
      className={({ isActive }) =>
        cn(
          "flex h-9 items-center gap-2.5 rounded-md text-[13.5px] font-medium transition-colors [&_svg]:size-[18px] [&_svg]:shrink-0",
          collapsed ? "justify-center" : "px-2.5",
          "hover:bg-hover hover:text-ink",
          isActive ? cn("text-ink", !quiet && "bg-hover") : "text-muted",
        )
      }
    >
      {icon}
      {!collapsed && label}
    </NavLink>
  );
}

export function AppShell() {
  const { tenantId = "" } = useParams();
  const openRoom = useMatch("/t/:tenantId/rooms/:roomId");
  const [collapsed, setCollapsed] = useState(readCollapsed);
  useLiveEvents(tenantId, openRoom?.params.roomId);
  const base = `/t/${tenantId}`;
  const toggleLabel = collapsed ? t("nav.expand") : t("nav.collapse");

  const toggle = () => {
    const next = !collapsed;
    setCollapsed(next);
    try {
      localStorage.setItem(COLLAPSED_KEY, next ? "1" : "0");
    } catch {
      // Private mode: the choice lasts for this page only.
    }
  };

  return (
    <div className="flex h-full">
      <aside
        className={cn(
          "flex shrink-0 flex-col border-r border-line bg-surface transition-[width] duration-150",
          collapsed ? "w-14" : "w-60",
        )}
      >
        <div
          className={cn(
            "flex items-center pt-4 pb-5",
            collapsed ? "justify-center" : "px-4",
          )}
        >
          {collapsed ? <LogoMark className="size-7" /> : <Logo />}
        </div>
        <nav className="flex flex-col gap-0.5 px-2">
          <NavItem
            to={`${base}/rooms`}
            icon={<MessagesSquare />}
            label={t("nav.rooms")}
            collapsed={collapsed}
          />
          <NavItem
            to={`${base}/library`}
            icon={<LibraryBig />}
            label={t("nav.library")}
            collapsed={collapsed}
          />
          <NavItem
            to={`${base}/wiki`}
            icon={<BookOpen />}
            label={t("nav.wiki")}
            collapsed={collapsed}
          />
        </nav>
        <div
          className={cn(
            "mt-auto flex gap-0.5 border-t border-line p-2",
            collapsed && "flex-col items-stretch",
          )}
        >
          <div className="min-w-0 flex-1">
            <NavItem
              to={`${base}/settings`}
              icon={<Settings />}
              label={t("nav.settings")}
              collapsed={collapsed}
              quiet
            />
          </div>
          <button
            type="button"
            onClick={toggle}
            title={toggleLabel}
            aria-label={toggleLabel}
            aria-expanded={!collapsed}
            className="grid h-9 shrink-0 place-items-center rounded-md px-2.5 text-muted hover:bg-hover hover:text-ink [&_svg]:size-4"
          >
            {collapsed ? <PanelLeftOpen /> : <PanelLeftClose />}
          </button>
        </div>
      </aside>
      <main className="min-w-0 flex-1">
        <Outlet />
      </main>
    </div>
  );
}

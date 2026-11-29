import {
  BookOpen,
  LibraryBig,
  LogOut,
  MessagesSquare,
  Settings,
} from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Link, NavLink, Outlet, useMatch, useParams } from "react-router";
import { Avatar } from "@/components/ui/avatar";
import { cn } from "@/components/ui/cn";
import { LogoMark } from "@/components/ui/logo";
import { useLogout, useSession } from "@/features/auth/session";
import { useLiveEvents } from "@/features/rooms/live-events";
import { t } from "@/i18n";

function NavItem({
  to,
  icon,
  label,
}: {
  to: string;
  icon: ReactNode;
  label: string;
}) {
  return (
    <NavLink
      to={to}
      title={label}
      aria-label={label}
      className={({ isActive }) =>
        cn(
          "flex h-9 items-center justify-center rounded-md transition-colors [&_svg]:size-[18px] [&_svg]:shrink-0",
          "hover:bg-hover hover:text-ink",
          isActive ? "bg-hover text-ink" : "text-muted",
        )
      }
    >
      {icon}
    </NavLink>
  );
}

const menuItemClass =
  "flex h-10 w-full items-center gap-2.5 px-4 text-left text-[13.5px] text-ink hover:bg-hover [&_svg]:size-4 [&_svg]:text-muted";

function UserMenu({ base, tenantId }: { base: string; tenantId: string }) {
  const session = useSession();
  const logout = useLogout();
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: PointerEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open]);

  const identity = session.data?.identity;
  if (!identity) return null;
  const actor =
    identity.actors.find((candidate) => candidate.tenant_id === tenantId) ??
    identity.actors[0];
  const email = identity.account.email;
  const name = actor?.display_name || email;

  return (
    <div ref={root} className="relative flex justify-center">
      {open && (
        <div
          role="menu"
          aria-label={t("nav.account")}
          className="absolute bottom-full left-0 z-30 mb-2 w-60 overflow-hidden rounded-lg border border-line bg-raised shadow-pop"
        >
          <div className="min-w-0 px-4 py-3">
            <div className="truncate text-sm font-semibold text-ink">
              {name}
            </div>
            <div className="truncate text-[13px] text-muted">{email}</div>
          </div>
          <div className="border-t border-line">
            <Link
              role="menuitem"
              to={`${base}/settings`}
              className={menuItemClass}
              onClick={() => setOpen(false)}
            >
              <Settings />
              {t("nav.settings")}
            </Link>
          </div>
          <div className="border-t border-line">
            <button
              type="button"
              role="menuitem"
              className={cn(menuItemClass, "disabled:opacity-60")}
              disabled={logout.isPending}
              onClick={() => logout.mutate()}
            >
              <LogOut />
              {t("auth.signOut")}
            </button>
          </div>
        </div>
      )}
      <button
        type="button"
        title={name}
        aria-label={t("nav.account")}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((value) => !value)}
        className="grid size-9 place-items-center rounded-full hover:bg-hover"
      >
        <Avatar id={actor?.id ?? identity.account.id} name={name} size={28} />
      </button>
    </div>
  );
}

export function AppShell() {
  const { tenantId = "" } = useParams();
  const openRoom = useMatch("/t/:tenantId/rooms/:roomId");
  useLiveEvents(tenantId, openRoom?.params.roomId);
  const base = `/t/${tenantId}`;

  return (
    <div className="flex h-full">
      <aside className="flex w-14 shrink-0 flex-col border-r border-line bg-surface">
        <div className="flex items-center justify-center pt-4 pb-5">
          <LogoMark className="size-7" />
        </div>
        <nav className="flex flex-col gap-0.5 px-2">
          <NavItem
            to={`${base}/rooms`}
            icon={<MessagesSquare />}
            label={t("nav.rooms")}
          />
          <NavItem
            to={`${base}/library`}
            icon={<LibraryBig />}
            label={t("nav.library")}
          />
          <NavItem
            to={`${base}/wiki`}
            icon={<BookOpen />}
            label={t("nav.wiki")}
          />
        </nav>
        <div className="mt-auto p-2 pb-3">
          <UserMenu base={base} tenantId={tenantId} />
        </div>
      </aside>
      <main className="min-w-0 flex-1">
        <Outlet />
      </main>
    </div>
  );
}

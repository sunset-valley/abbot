import {
  BookOpen,
  LibraryBig,
  LogOut,
  MessagesSquare,
  Monitor,
  Moon,
  Sun,
} from "lucide-react";
import type { ReactNode } from "react";
import { NavLink, Outlet, useParams } from "react-router";
import { cn } from "@/components/ui/cn";
import { Logo } from "@/components/ui/logo";
import { useLogout, useSession } from "@/features/auth/session";
import { useTheme } from "./theme";

function NavItem({
  to,
  icon,
  children,
}: {
  to: string;
  icon: ReactNode;
  children: ReactNode;
}) {
  return (
    <NavLink
      to={to}
      className={({ isActive }) =>
        cn(
          "flex h-9 items-center gap-2.5 rounded-md px-2.5 text-[13.5px] font-medium transition-colors [&_svg]:size-[18px]",
          isActive
            ? "bg-hover text-ink"
            : "text-muted hover:bg-hover hover:text-ink",
        )
      }
    >
      {icon}
      {children}
    </NavLink>
  );
}

const themeIcon = { system: <Monitor />, light: <Sun />, dark: <Moon /> };
const themeLabel = { system: "跟随系统", light: "浅色", dark: "深色" };

export function AppShell() {
  const { tenantId } = useParams();
  const session = useSession();
  const logout = useLogout();
  const theme = useTheme();
  const base = `/t/${tenantId}`;
  const email = session.data?.identity.account.email;

  return (
    <div className="flex h-full">
      <aside className="flex w-60 shrink-0 flex-col border-r border-line bg-surface">
        <div className="px-4 pt-4 pb-5">
          <Logo />
        </div>
        <nav className="flex flex-col gap-0.5 px-2">
          <NavItem to={`${base}/rooms`} icon={<MessagesSquare />}>
            对话
          </NavItem>
          <NavItem to={`${base}/library`} icon={<LibraryBig />}>
            文档库
          </NavItem>
          <NavItem to={`${base}/wiki`} icon={<BookOpen />}>
            Wiki
          </NavItem>
        </nav>
        <div className="mt-auto border-t border-line p-2">
          <div
            className="truncate px-2.5 py-1.5 text-[12.5px] text-faint"
            title={email}
          >
            {email}
          </div>
          <div className="flex gap-0.5">
            <button
              type="button"
              onClick={theme.cycle}
              title={`主题：${themeLabel[theme.pref]}`}
              aria-label={`主题：${themeLabel[theme.pref]}`}
              className="grid size-8 place-items-center rounded-md text-muted hover:bg-hover hover:text-ink [&_svg]:size-4"
            >
              {themeIcon[theme.pref]}
            </button>
            <button
              type="button"
              onClick={() => logout.mutate()}
              className="flex h-8 flex-1 items-center gap-2 rounded-md px-2 text-[13px] text-muted hover:bg-hover hover:text-ink [&_svg]:size-4"
            >
              <LogOut />
              退出登录
            </button>
          </div>
        </div>
      </aside>
      <main className="min-w-0 flex-1">
        <Outlet />
      </main>
    </div>
  );
}

import { LogOut, Monitor, Moon, Sun } from "lucide-react";
import type { ReactNode } from "react";
import { useTheme, type ThemePreference } from "@/app/theme";
import { Button } from "@/components/ui/button";
import { cn } from "@/components/ui/cn";
import { useLogout, useSession } from "@/features/auth/session";
import { t } from "@/i18n";
import { SettingsSection } from "./settings-layout";

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-4">
      <span className="text-muted">{label}</span>
      {children}
    </div>
  );
}

const themes: { value: ThemePreference; icon: ReactNode }[] = [
  { value: "system", icon: <Monitor /> },
  { value: "light", icon: <Sun /> },
  { value: "dark", icon: <Moon /> },
];

export function GeneralSettings() {
  const session = useSession();
  const logout = useLogout();
  const theme = useTheme();

  return (
    <>
      <SettingsSection title={t("settings.account")}>
        <Row label={t("auth.email")}>
          <span className="truncate">
            {session.data?.identity.account.email}
          </span>
        </Row>
        <div className="flex justify-end">
          <Button
            variant="secondary"
            loading={logout.isPending}
            onClick={() => logout.mutate()}
          >
            <LogOut className="size-4" />
            {t("auth.signOut")}
          </Button>
        </div>
      </SettingsSection>
      <SettingsSection title={t("settings.appearance")}>
        <Row label={t("settings.theme")}>
          <div
            role="radiogroup"
            aria-label={t("settings.theme")}
            className="flex rounded-md border border-line bg-sunken p-0.5"
          >
            {themes.map(({ value, icon }) => (
              <button
                key={value}
                type="button"
                role="radio"
                aria-checked={theme.pref === value}
                onClick={() => theme.setPref(value)}
                className={cn(
                  "flex h-8 items-center gap-1.5 rounded-sm px-3 text-[13px] font-medium transition-colors [&_svg]:size-4",
                  theme.pref === value
                    ? "bg-raised text-ink shadow-card"
                    : "text-muted hover:text-ink",
                )}
              >
                {icon}
                {t(`theme.${value}`)}
              </button>
            ))}
          </div>
        </Row>
      </SettingsSection>
    </>
  );
}

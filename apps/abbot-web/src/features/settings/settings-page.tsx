import { LogOut, Monitor, Moon, Sun } from "lucide-react";
import type { ReactNode } from "react";
import { useTheme, type ThemePreference } from "@/app/theme";
import { Button } from "@/components/ui/button";
import { cn } from "@/components/ui/cn";
import { useLogout, useSession } from "@/features/auth/session";
import { t } from "@/i18n";

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="rounded-lg border border-line bg-surface">
      <h2 className="border-b border-line px-5 py-3 text-[13.5px] font-semibold">
        {title}
      </h2>
      <div className="flex flex-col gap-4 px-5 py-4">{children}</div>
    </section>
  );
}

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

export function SettingsPage() {
  const session = useSession();
  const logout = useLogout();
  const theme = useTheme();

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto flex max-w-2xl flex-col gap-6 px-6 py-10">
        <h1 className="text-xl font-semibold">{t("settings.title")}</h1>
        <Section title={t("settings.account")}>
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
        </Section>
        <Section title={t("settings.appearance")}>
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
        </Section>
      </div>
    </div>
  );
}

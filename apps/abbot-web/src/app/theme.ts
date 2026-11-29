import { useCallback, useEffect, useState } from "react";

export type ThemePreference = "system" | "light" | "dark";
const STORAGE_KEY = "abbot.theme";

function apply(pref: ThemePreference) {
  const root = document.documentElement;
  if (pref === "system") delete root.dataset.theme;
  else root.dataset.theme = pref;
}

export function initTheme() {
  apply(
    (localStorage.getItem(STORAGE_KEY) as ThemePreference | null) ?? "system",
  );
}

export function useTheme() {
  const [pref, setPref] = useState<ThemePreference>(
    () =>
      (localStorage.getItem(STORAGE_KEY) as ThemePreference | null) ?? "system",
  );
  useEffect(() => apply(pref), [pref]);
  const cycle = useCallback(() => {
    setPref((current) => {
      const next: ThemePreference =
        current === "system"
          ? "light"
          : current === "light"
            ? "dark"
            : "system";
      localStorage.setItem(STORAGE_KEY, next);
      return next;
    });
  }, []);
  return { pref, cycle };
}

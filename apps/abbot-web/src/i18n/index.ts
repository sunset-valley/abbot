import { en, type MessageKey } from "./locales/en";
import { zhCN } from "./locales/zh-CN";

export type Locale = "en" | "zh-CN";
export type { MessageKey };

const catalogs: Record<Locale, Record<MessageKey, string>> = {
  en,
  "zh-CN": zhCN,
};
const STORAGE_KEY = "abbot.locale";

/** Saved choice first, then the browser's preferred languages. */
export function detectLocale(): Locale {
  const saved =
    typeof localStorage === "undefined"
      ? null
      : localStorage.getItem(STORAGE_KEY);
  if (saved === "en" || saved === "zh-CN") return saved;
  const languages = typeof navigator === "undefined" ? [] : navigator.languages;
  return languages.some((l) => l.toLowerCase().startsWith("zh"))
    ? "zh-CN"
    : "en";
}

let current: Locale = detectLocale();

export function setLocale(locale: Locale) {
  current = locale;
  if (typeof document !== "undefined") document.documentElement.lang = locale;
}

export const getLocale = () => current;

/** Looks up a message and fills `{name}` placeholders. */
export function t(key: MessageKey, vars?: Record<string, string>): string {
  const template = catalogs[current][key] ?? en[key];
  return vars
    ? template.replace(
        /\{(\w+)\}/gu,
        (_, name: string) => vars[name] ?? `{${name}}`,
      )
    : template;
}

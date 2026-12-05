// Unsent text in each conversation's composer, kept in this browser so
// switching conversations or reloading doesn't lose it.

const KEY = "bot.drafts";
const MAX = 50;

type Drafts = Record<string, { text: string; at: number }>;

function read(): Drafts {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(KEY) ?? "null");
    return v && typeof v === "object" ? (v as Drafts) : {};
  } catch {
    return {};
  }
}

export function readDraft(key: string): string {
  return read()[key]?.text ?? "";
}

/** Saves the draft, or forgets it once it's empty. Keeps the newest MAX. */
export function saveDraft(key: string, text: string, now = Date.now()) {
  const all = read();
  if (text.trim()) all[key] = { text, at: now };
  else if (key in all) delete all[key];
  else return;
  const keys = Object.keys(all).sort((a, b) => all[b].at - all[a].at);
  for (const k of keys.slice(MAX)) delete all[k];
  try {
    localStorage.setItem(KEY, JSON.stringify(all));
  } catch {
    // The draft just won't survive a reload.
  }
}

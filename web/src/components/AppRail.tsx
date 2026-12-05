import type { Section } from "../router";
import { Icon, type IconName } from "./Icon";

const ITEMS: { key: Section; label: string; icon: IconName }[] = [
  { key: "chat", label: "Chat", icon: "message" },
  { key: "mail", label: "Mail", icon: "mail" },
  { key: "routines", label: "Routines", icon: "clock" },
];

/** The far-left column of sections; a tab bar along the bottom on phones. */
export function AppRail({
  section,
  onSelect,
}: {
  section: Section;
  onSelect: (s: Section) => void;
}) {
  const item = (s: { key: Section; label: string; icon: IconName }) => (
    <button
      key={s.key}
      className={`rail-item${section === s.key ? " active" : ""}`}
      aria-current={section === s.key ? "page" : undefined}
      aria-label={s.label}
      title={s.label}
      onClick={() => onSelect(s.key)}
    >
      <span className="rail-icon">
        <Icon name={s.icon} size={20} />
      </span>
      <span className="rail-label">{s.label}</span>
    </button>
  );
  return (
    <nav className="rail" aria-label="Sections">
      <img className="rail-brand" src="/logo.svg" alt="Bot" />
      {ITEMS.map(item)}
      <span className="rail-spacer" />
      {item({ key: "settings", label: "Settings", icon: "settings" })}
    </nav>
  );
}

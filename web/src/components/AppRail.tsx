import type { Section } from "../router";
import { useTodos } from "../todos";
import { Icon, type IconName } from "./Icon";

const ITEMS: { key: Section; label: string; icon: IconName }[] = [
  { key: "chat", label: "Chat", icon: "message" },
  { key: "todos", label: "To-dos", icon: "listTodo" },
  { key: "mail", label: "Mail", icon: "mail" },
  { key: "routines", label: "Routines", icon: "clock" },
];

/** The far-left column of sections; a tab bar along the bottom on phones. */
export function AppRail({
  section,
  onSelect,
  chatUnread,
}: {
  section: Section;
  onSelect: (s: Section) => void;
  /** Conversations have something new while another section is open. */
  chatUnread?: boolean;
}) {
  const { todos } = useTodos();
  const open = todos.filter((t) => t.status === "open").length;
  const badge = (s: Section) =>
    s === "chat" && chatUnread ? (
      <span className="rail-dot" role="img" aria-label="New messages" />
    ) : s === "todos" && open > 0 ? (
      <span className="rail-badge" aria-label={`${open} open`}>
        {open > 99 ? "99+" : open}
      </span>
    ) : null;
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
        {badge(s.key)}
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

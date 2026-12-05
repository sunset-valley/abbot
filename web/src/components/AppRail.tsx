import { useEffect, useRef, useState } from "react";
import { api } from "../api";
import type { Section } from "../router";
import { useTodos } from "../todos";
import { confirmDialog } from "./Dialog";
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
  onSignedOut,
}: {
  section: Section;
  onSelect: (s: Section) => void;
  onSignedOut: () => void;
}) {
  const { todos } = useTodos();
  const open = todos.filter((t) => t.status === "open").length;
  const badge = (s: Section) =>
    s === "todos" && open > 0 ? (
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
      <AccountMenu onSignedOut={onSignedOut} />
    </nav>
  );
}

function AccountMenu({ onSignedOut }: { onSignedOut: () => void }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("mousedown", close);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", close);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  async function signOut() {
    setOpen(false);
    if (
      !(await confirmDialog("Sign out of Bot on this device?", {
        danger: true,
        confirmLabel: "Sign out",
      }))
    )
      return;
    await api.logout();
    onSignedOut();
  }

  return (
    <div ref={ref} className="rail-account">
      <button
        className={`rail-item${open ? " active" : ""}`}
        aria-label="Account"
        title="Account"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        <span className="rail-icon">
          <span className="rail-avatar">
            <Icon name="key" size={14} />
          </span>
        </span>
        <span className="rail-label">Account</span>
      </button>
      {open && (
        <div className="menu rail-menu" role="menu">
          <div className="rail-menu-head">
            <span className="rail-avatar">
              <Icon name="key" size={14} />
            </span>
            <span>
              <strong>Owner</strong>
              <span className="menu-note">Signed in on this device</span>
            </span>
          </div>
          <hr />
          <button
            role="menuitem"
            className="danger"
            onClick={() => void signOut()}
          >
            <Icon name="logout" />
            Sign out…
          </button>
        </div>
      )}
    </div>
  );
}

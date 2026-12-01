import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import Markdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import { api, ApiError, type Card, type MailState } from "../api";
import { subscribe } from "../events";
import { shortTime } from "../time";
import { Icon } from "./Icon";
import { gmailLink, newTab } from "./MailPreview";

// A mail card: the messages an agent showed, which the owner can select,
// mark read and star in place. Clicking a message opens it in the preview
// pane. Headers are plain text; summaries are inline Markdown without raw
// HTML or images.

// Summaries are one line: inline Markdown only.
const inlineOnly = ["p", "strong", "em", "code", "a", "del"];
const summaryComponents: Components = {
  p: ({ children }) => <>{children}</>,
  a: newTab,
};

export function MailCard({
  card,
  openId,
  onOpen,
}: {
  card: Card;
  /** The message of this card open in the preview pane. */
  openId?: string;
  onOpen: (id: string) => void;
}) {
  // Keyed by the IDs' text, so a re-sent message doesn't refetch the state.
  const idKey = card.items.map((i) => i.id).join(",");
  const ids = useMemo(() => idKey.split(","), [idKey]);
  const [state, setState] = useState<MailState | null>(null);
  const [gone, setGone] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const allBox = useRef<HTMLInputElement>(null);

  const load = useCallback(() => {
    api.mailState(card.connection_id, ids).then(
      (s) => {
        setState(s);
        setGone(false);
      },
      (e: unknown) => {
        if (e instanceof ApiError && e.status === 404) setGone(true);
      },
    );
  }, [card.connection_id, ids]);

  useEffect(() => {
    load();
    return subscribe((e) => {
      if (e.type === "ready") load();
      if (
        e.type === "gmail.changed" &&
        e.data.connection_id === card.connection_id &&
        e.data.ids.some((id) => ids.includes(id))
      )
        load();
    });
  }, [load, card.connection_id, ids]);

  const reconnect = state?.status === "reconnect";
  const disabled = busy || gone || reconnect;
  const live = (id: string) => state?.messages[id];
  const unreadCount = ids.filter((id) => live(id)?.unread).length;
  const all = selected.size === ids.length;
  const some = selected.size > 0 && !all;

  useEffect(() => {
    if (allBox.current) allBox.current.indeterminate = some;
  }, [some]);

  const change = async (
    target: string[],
    diff: { add?: string[]; remove?: string[] },
  ) => {
    if (target.length === 0) return;
    setBusy(true);
    setError("");
    try {
      const s = await api.mailModify(card.connection_id, target, diff);
      setState((prev) => ({
        status: s.status,
        messages: { ...prev?.messages, ...s.messages },
      }));
      return true;
    } catch (e) {
      setError(
        e instanceof Error ? e.message : "Gmail did not take the change.",
      );
      return false;
    } finally {
      setBusy(false);
    }
  };

  const onSelected = async (diff: { add?: string[]; remove?: string[] }) => {
    if (await change([...selected], diff)) setSelected(new Set());
  };

  const toggle = (set: Set<string>, id: string) => {
    const next = new Set(set);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    return next;
  };

  return (
    <section className="mail-card" aria-label={card.title || "Mail"}>
      <header className="mail-card-head">
        <Icon name="mail" size={15} />
        <span className="mail-card-title">{card.title || "Mail"}</span>
        <span className="meta">
          {card.account}
          {state && ` · ${unreadCount ? `${unreadCount} unread` : "all read"}`}
        </span>
      </header>
      <div className="mail-toolbar">
        <label className="mail-check">
          <input
            ref={allBox}
            type="checkbox"
            checked={all}
            disabled={gone}
            onChange={() => setSelected(all ? new Set() : new Set(ids))}
            aria-label={all ? "Select none" : "Select all"}
          />
        </label>
        <span className="meta small">
          {selected.size ? `${selected.size} selected` : "Select all"}
        </span>
        <span className="mail-toolbar-actions">
          <button
            className="ghost"
            disabled={disabled || selected.size === 0}
            onClick={() => void onSelected({ remove: ["UNREAD"] })}
          >
            <Icon name="check" size={14} />
            Mark read
          </button>
          <button
            className="ghost"
            disabled={disabled || selected.size === 0}
            onClick={() => void onSelected({ add: ["STARRED"] })}
          >
            <Icon name="star" size={14} />
            Star
          </button>
        </span>
      </div>
      {(gone || reconnect || error) && (
        <p className="mail-note small">
          {gone
            ? "This Gmail connection was removed; the card shows what it held."
            : reconnect
              ? "Google no longer accepts this connection. Reconnect it in Settings → Gmail."
              : error}
        </p>
      )}
      <ul className="mail-list">
        {card.items.map((item) => {
          const s = live(item.id);
          const unread = !!s?.unread;
          // The owner's star marks it important too, over the agent's view.
          const important = !!s?.starred || (s?.important ?? item.important);
          const summary = s?.summary || item.summary;
          const isOpen = openId === item.id;
          return (
            <li
              key={item.id}
              className={`mail-row${unread ? " unread" : ""}${s?.cached && !unread ? " read" : ""}${isOpen ? " open" : ""}`}
            >
              <div className="mail-row-main">
                <label
                  className="mail-check"
                  onClick={(e) => e.stopPropagation()}
                >
                  <input
                    type="checkbox"
                    checked={selected.has(item.id)}
                    disabled={gone}
                    onChange={() => setSelected((sel) => toggle(sel, item.id))}
                    aria-label={`Select ${item.subject || "message"}`}
                  />
                </label>
                <button
                  className="mail-row-open"
                  onClick={() => onOpen(item.id)}
                  aria-current={isOpen || undefined}
                >
                  <span
                    className="mail-dot"
                    aria-label={unread ? "Unread" : undefined}
                  />
                  <span className="mail-lines">
                    <span className="mail-line1">
                      <span className="mail-from">
                        {item.from || "(no sender)"}
                      </span>
                      {important && (
                        <span className="mail-badge">Important</span>
                      )}
                      <time className="meta" dateTime={item.received_at}>
                        {shortTime(item.received_at)}
                      </time>
                    </span>
                    <span className="mail-subject">
                      {item.subject || "(no subject)"}
                    </span>
                    {summary && (
                      <span className="mail-summary">
                        <Markdown
                          remarkPlugins={[remarkGfm]}
                          allowedElements={inlineOnly}
                          unwrapDisallowed
                          components={summaryComponents}
                        >
                          {summary}
                        </Markdown>
                      </span>
                    )}
                  </span>
                </button>
                <button
                  className={`ghost icon-btn mail-star${s?.starred ? " on" : ""}`}
                  disabled={disabled}
                  onClick={() =>
                    void change(
                      [item.id],
                      s?.starred
                        ? { remove: ["STARRED"] }
                        : { add: ["STARRED"] },
                    )
                  }
                  aria-label={s?.starred ? "Unstar" : "Star"}
                  title={s?.starred ? "Unstar" : "Star"}
                >
                  <Icon name={s?.starred ? "starFilled" : "star"} size={15} />
                </button>
                <a
                  className="mail-gmail icon-btn"
                  href={gmailLink(card.account, item.id)}
                  target="_blank"
                  rel="noreferrer noopener"
                  aria-label="Open in Gmail"
                  title="Open in Gmail"
                >
                  <Icon name="external" size={14} />
                </a>
              </div>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

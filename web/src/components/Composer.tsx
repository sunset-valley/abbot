import { useMemo, useRef, useState } from "react";
import { errorMessage, type Agent } from "../api";

// mentionQuery returns the partial name after an "@" right before the caret,
// or null when the caret is not in a mention.
export function mentionQuery(text: string, caret: number): string | null {
  const m = /(?:^|[^\w@])@([A-Za-z0-9_-]*)$/.exec(text.slice(0, caret));
  return m ? m[1] : null;
}

/** Whether body @mentions one of the agents, matched like the server does. */
export function mentionsAny(body: string, agents: Agent[]): boolean {
  const names = new Set(agents.map((a) => a.name.toLowerCase()));
  for (const m of body.matchAll(/(?:^|[^\w@])@([A-Za-z0-9][A-Za-z0-9_-]*)/g)) {
    if (names.has(m[1].toLowerCase())) return true;
  }
  return false;
}

export function Composer({
  agents,
  onSend,
  dm,
}: {
  agents: Agent[];
  onSend: (body: string) => Promise<void>;
  /** In a DM the agent answers every message, so no mentions are needed. */
  dm?: boolean;
}) {
  const [text, setText] = useState("");
  const [caret, setCaret] = useState(0);
  const [active, setActive] = useState(0);
  const [error, setError] = useState("");
  const [sending, setSending] = useState(false);
  const ref = useRef<HTMLTextAreaElement>(null);

  const query = dm ? null : mentionQuery(text, caret);
  const unaddressed =
    !dm &&
    agents.length > 0 &&
    text.trim() !== "" &&
    !mentionsAny(text, agents);
  const suggestions = useMemo(
    () =>
      query === null
        ? []
        : agents.filter((a) =>
            a.name.toLowerCase().startsWith(query.toLowerCase()),
          ),
    [agents, query],
  );

  function pick(agent: Agent) {
    const before = text
      .slice(0, caret)
      .replace(/@[A-Za-z0-9_-]*$/, `@${agent.name} `);
    const next = before + text.slice(caret);
    setText(next);
    setActive(0);
    requestAnimationFrame(() => {
      ref.current?.focus();
      ref.current?.setSelectionRange(before.length, before.length);
      setCaret(before.length);
    });
  }

  async function submit() {
    const body = text.trim();
    if (!body || sending) return;
    setSending(true);
    setError("");
    try {
      await onSend(body);
      setText("");
      setCaret(0);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setSending(false);
    }
  }

  function onKeyDown(e: React.KeyboardEvent<HTMLTextAreaElement>) {
    // Input methods use Enter to confirm a candidate; never send then.
    if (e.nativeEvent.isComposing) return;
    if (suggestions.length > 0) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        const step = e.key === "ArrowDown" ? 1 : -1;
        setActive((i) => (i + step + suggestions.length) % suggestions.length);
        return;
      }
      if (e.key === "Enter" || e.key === "Tab") {
        e.preventDefault();
        pick(suggestions[Math.min(active, suggestions.length - 1)]);
        return;
      }
    }
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      void submit();
    }
  }

  return (
    <div className="composer">
      {suggestions.length > 0 && (
        <ul className="mentions" role="listbox">
          {suggestions.map((a, i) => (
            <li key={a.id} role="option" aria-selected={i === active}>
              <button
                type="button"
                onMouseDown={(e) => {
                  e.preventDefault();
                  pick(a);
                }}
              >
                {a.avatar && <span className="avatar">{a.avatar}</span>}@
                {a.name}
                <span className="muted small"> {a.provider}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
      <textarea
        ref={ref}
        rows={3}
        placeholder={
          dm
            ? `Message ${agents[0]?.name ?? "the agent"}`
            : agents.length
              ? `Message the room. @${agents[0].name} to ask an agent.`
              : "Message the room"
        }
        value={text}
        onChange={(e) => {
          setText(e.target.value);
          setCaret(e.target.selectionStart);
          setActive(0);
          setError("");
        }}
        onSelect={(e) => setCaret(e.currentTarget.selectionStart)}
        onKeyDown={onKeyDown}
      />
      <div className="composer-bar">
        {error ? (
          <span className="error small">{error}</span>
        ) : unaddressed ? (
          <span className="notice-text small">
            No @mention: no agent will reply to this.
          </span>
        ) : (
          <span className="muted small">
            Enter to send, Shift+Enter for a new line
          </span>
        )}
        <button
          onClick={() => void submit()}
          disabled={sending || !text.trim()}
        >
          Send
        </button>
      </div>
    </div>
  );
}

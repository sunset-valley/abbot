import { useLayoutEffect, useMemo, useRef, useState } from "react";
import { AgentAvatar } from "./Avatar";
import { Icon } from "./Icon";
import { errorMessage, type Agent } from "../api";

// mentionQuery returns the partial name after an "@" right before the caret,
// or null when the caret is not in a mention. Names may contain spaces, so
// the partial may too.
export function mentionQuery(text: string, caret: number): string | null {
  const m = /(?:^|[^\w@-])@([A-Za-z0-9_-][A-Za-z0-9 _-]{0,31}|)$/.exec(
    text.slice(0, caret),
  );
  return m ? m[1] : null;
}

const nameChar = /[A-Za-z0-9_-]/;

/**
 * Whether body @mentions one of the agents, matched like the server does:
 * at each "@" the longest agent name that follows, ignoring case.
 */
export function mentionsAny(body: string, agents: Agent[]): boolean {
  const names = agents
    .map((a) => a.name.toLowerCase())
    .filter(Boolean)
    .sort((a, b) => b.length - a.length);
  const lower = body.toLowerCase();
  for (let i = 0; i < lower.length; i++) {
    if (lower[i] !== "@") continue;
    const prev = lower[i - 1];
    if (prev && (nameChar.test(prev) || prev === "@")) continue;
    for (const n of names) {
      const next = lower[i + 1 + n.length];
      if (
        lower.startsWith(n, i + 1) &&
        (next === undefined || !nameChar.test(next))
      )
        return true;
    }
  }
  return false;
}

const mac =
  typeof navigator !== "undefined" &&
  /Mac|iPhone|iPad/.test(navigator.platform);
const queueKey = mac ? "⌘Enter" : "Ctrl+Enter";

export function Composer({
  agents,
  onSend,
  busy,
  onAttach,
  dm,
  roomName,
}: {
  agents: Agent[];
  /**
   * Sends the message. interrupt asks to stop the replies in progress of
   * the agents it wakes instead of queueing it behind them.
   */
  onSend: (body: string, interrupt: boolean) => Promise<void>;
  /** An agent is replying in the room right now. */
  busy?: boolean;
  /** Uploads files into the room; returns a note to show. */
  onAttach?: (files: FileList) => Promise<string>;
  /** In a DM the agent answers every message, so no mentions are needed. */
  dm?: boolean;
  roomName: string;
}) {
  const [text, setText] = useState("");
  const [caret, setCaret] = useState(0);
  const [active, setActive] = useState(0);
  const [error, setError] = useState("");
  const [sending, setSending] = useState(false);
  const [note, setNote] = useState("");
  const ref = useRef<HTMLTextAreaElement>(null);
  const fileInput = useRef<HTMLInputElement>(null);

  // Grow with the text up to the CSS max-height, then scroll.
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${el.scrollHeight}px`;
  }, [text]);

  async function attach(list: FileList | null) {
    if (!list?.length || !onAttach) return;
    setError("");
    try {
      setNote(await onAttach(list));
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      if (fileInput.current) fileInput.current.value = "";
    }
  }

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
    const start = caret - (query?.length ?? 0) - 1;
    const before = `${text.slice(0, start)}@${agent.name} `;
    const next = before + text.slice(caret);
    setText(next);
    setActive(0);
    requestAnimationFrame(() => {
      ref.current?.focus();
      ref.current?.setSelectionRange(before.length, before.length);
      setCaret(before.length);
    });
  }

  async function submit(interrupt: boolean) {
    const body = text.trim();
    if (!body || sending) return;
    setSending(true);
    setError("");
    try {
      await onSend(body, interrupt && !!busy);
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
      // Enter interrupts a reply in progress; Cmd/Ctrl+Enter queues behind it.
      e.preventDefault();
      void submit(!(e.metaKey || e.ctrlKey));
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
                <AgentAvatar agent={a} size={26} />
                <span>@{a.name}</span>
                <span className="meta">{a.provider}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
      <div className="composer-box">
        <button
          type="button"
          className="icon-btn"
          aria-label="Add files to the room"
          title="Add files to the room"
          onClick={() => fileInput.current?.click()}
          disabled={!onAttach}
        >
          <Icon name="plus" />
        </button>
        <input
          ref={fileInput}
          type="file"
          multiple
          hidden
          onChange={(e) => void attach(e.target.files)}
        />
        <textarea
          ref={ref}
          rows={1}
          aria-label={`Message ${roomName}`}
          placeholder={`Message ${roomName}`}
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            setCaret(e.target.selectionStart);
            setActive(0);
            setError("");
            setNote("");
          }}
          onSelect={(e) => setCaret(e.currentTarget.selectionStart)}
          onKeyDown={onKeyDown}
        />
        <button
          type="button"
          className="send"
          onClick={() => void submit(true)}
          disabled={sending || !text.trim()}
          aria-label="Send"
          title={
            busy
              ? `Interrupt and send (Enter); queue with ${queueKey}`
              : "Send (Enter)"
          }
        >
          <Icon name="arrowUp" />
        </button>
      </div>
      <div
        className={`composer-note${error ? " error" : unaddressed ? " warn" : ""}`}
        aria-live="polite"
      >
        {error
          ? error
          : unaddressed
            ? "No @mention: no agent will reply to this."
            : note ||
              (text
                ? busy
                  ? `Enter to interrupt the reply and send, ${queueKey} to queue`
                  : "Enter to send, Shift+Enter for a new line"
                : !dm && agents.length
                  ? `@${agents[0].name} to ask an agent`
                  : "")}
      </div>
    </div>
  );
}

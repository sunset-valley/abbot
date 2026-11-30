import { useCallback, useEffect, useState } from "react";
import {
  api,
  errorMessage,
  type Agent,
  type AgentContext,
  type ContextSettings,
  type Tokens,
} from "../api";
import { subscribe } from "../events";

const fmt = (n: number) =>
  n >= 1000 ? `${Math.round(n / 100) / 10}k` : String(n);
const pct = (part: number, whole: number) =>
  whole > 0 ? `${Math.round((part / whole) * 1000) / 10}%` : "0%";

interface Kind {
  key: keyof Tokens;
  label: string;
  hint: string;
  color: string;
}

/** What a reply sent to the model: the conversation, instructions and tools. */
export const SENT: Kind[] = [
  {
    key: "cache_read",
    label: "From cache",
    hint: "Sent again unchanged (instructions, tools, earlier history), read from the prompt cache",
    color: "var(--tok-cache-read)",
  },
  {
    key: "cache_write",
    label: "Cached now",
    hint: "Sent and stored in the prompt cache for the next call",
    color: "var(--tok-cache-write)",
  },
  {
    key: "input",
    label: "New",
    hint: "Sent without the cache: new messages and tool results",
    color: "var(--tok-input)",
  },
];

/** What the model wrote back. */
export const GENERATED: Kind[] = [
  {
    key: "output",
    label: "Reply",
    hint: "Reply text and tool calls",
    color: "var(--tok-output)",
  },
  {
    key: "thinking",
    label: "Thinking",
    hint: "Reasoning before answering",
    color: "var(--tok-thinking)",
  },
];

const sum = (t: Tokens, kinds: Kind[]) =>
  kinds.reduce((n, k) => n + t[k.key], 0);

export const totalTokens = (t: Tokens) => sum(t, SENT) + sum(t, GENERATED);

/** What each agent in the conversation carries, and a way to start over. */
export function RoomContext({
  roomId,
  members,
}: {
  roomId: string;
  members: Agent[];
}) {
  const [agents, setAgents] = useState<AgentContext[]>([]);
  const [settings, setSettings] = useState<ContextSettings | null>(null);
  const [open, setOpen] = useState(false);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      const r = await api.roomContext(roomId);
      // Keep the same objects when nothing changed, so the panel does not
      // re-render (and flicker) on every refresh.
      setAgents((old) =>
        JSON.stringify(old) === JSON.stringify(r.agents) ? old : r.agents,
      );
      setSettings((old) =>
        JSON.stringify(old) === JSON.stringify(r.settings) ? old : r.settings,
      );
      setError("");
    } catch (err) {
      setError(errorMessage(err));
    }
  }, [roomId]);

  useEffect(() => {
    void load();
    // A reply produces several events; refresh once they settle.
    let timer = 0;
    const later = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(() => void load(), 600);
    };
    const off = subscribe((e) => {
      if (e.type === "ready") later();
      if (
        (e.type === "message.created" || e.type === "message.updated") &&
        e.data.room_id === roomId
      )
        later();
    });
    return () => {
      window.clearTimeout(timer);
      off();
    };
  }, [roomId, load, members.length]);

  async function reset(agentId: string) {
    try {
      await api.newSession(roomId, agentId);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  const name = (id: string) => members.find((m) => m.id === id)?.name ?? id;
  const limit = settings?.token_limit ?? 0;
  // Collapsed, the header shows the fullest agent's share of the limit.
  const fullest = agents.reduce((m, c) => Math.max(m, c.last_input), 0);
  return (
    <section className="room-context">
      <button
        className="context-toggle"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
      >
        <span className={`chevron ${open ? "open" : ""}`} aria-hidden>
          ▸
        </span>
        <h3>Context</h3>
        {!open && fullest > 0 && (
          <span className="muted small context-summary">
            {fmt(fullest)}
            {limit > 0 && ` · ${pct(fullest, limit)} of limit`}
          </span>
        )}
      </button>
      {open && (
        <>
          {agents.length === 0 && <p className="muted small">No agents yet.</p>}
          <ul className="context-agents">
            {agents.map((c) => (
              <AgentRow
                key={c.agent_id}
                c={c}
                name={name(c.agent_id)}
                limit={limit}
                messages={settings?.messages}
                onReset={() => void reset(c.agent_id)}
              />
            ))}
          </ul>
        </>
      )}
      {error && <p className="error small">{error}</p>}
    </section>
  );
}

function AgentRow({
  c,
  name,
  limit,
  messages,
  onReset,
}: {
  c: AgentContext;
  name: string;
  limit: number;
  messages?: number;
  onReset: () => void;
}) {
  const total = totalTokens(c.last);
  const used = limit > 0 ? Math.min(100, (c.last_input / limit) * 100) : 0;
  return (
    <li className="context-agent">
      <div className="context-row">
        <strong>{name}</strong>
        <span className="muted small">
          {c.running
            ? "replying…"
            : c.session
              ? "resumes its session"
              : `new session, last ${messages ?? "?"} messages`}
        </span>
      </div>
      {total > 0 ? (
        <>
          <TokenGroup
            title="Sent to the model"
            name={name}
            t={c.last}
            kinds={SENT}
          />
          {limit > 0 && (
            <>
              <div
                className="limit-bar"
                role="meter"
                aria-valuemin={0}
                aria-valuemax={limit}
                aria-valuenow={c.last_input}
                aria-label={`${name}'s input against the limit`}
              >
                <span
                  style={{ width: `${used}%` }}
                  className={used >= 80 ? "high" : ""}
                />
              </div>
              <span className="muted small">
                {pct(c.last_input, limit)} of the {fmt(limit)} limit
              </span>
            </>
          )}
          <TokenGroup
            title="Written by the model"
            name={name}
            t={c.last}
            kinds={GENERATED}
          />
          <span className="muted small">
            Summed over every model call in the last reply (one per tool step).
          </span>
        </>
      ) : (
        <span className="muted small">No replies here yet.</span>
      )}
      <div className="context-row">
        <span className="muted small">
          {c.unseen > 0
            ? `${c.unseen} new message${c.unseen === 1 ? "" : "s"} for it`
            : "Up to date"}
        </span>
        {c.session && (
          <button
            className="link small"
            onClick={onReset}
            title="Its next reply starts a new session with the recent messages"
          >
            New session
          </button>
        )}
      </div>
    </li>
  );
}

function TokenGroup({
  title,
  name,
  t,
  kinds,
}: {
  title: string;
  name: string;
  t: Tokens;
  kinds: Kind[];
}) {
  const total = sum(t, kinds);
  const shown = kinds.filter((k) => t[k.key] > 0);
  return (
    <div className="token-group">
      <div className="context-row small">
        <span>{title}</span>
        <span className="num">{total.toLocaleString()}</span>
      </div>
      {total > 0 && (
        <>
          <div
            className="token-bar"
            role="img"
            aria-label={`${name}: ${title.toLowerCase()} by kind`}
          >
            {shown.map((k) => (
              <span
                key={k.key}
                style={{
                  width: `${(t[k.key] / total) * 100}%`,
                  background: k.color,
                }}
                title={`${k.label}: ${t[k.key].toLocaleString()} (${pct(t[k.key], total)})`}
              />
            ))}
          </div>
          <ul className="token-legend">
            {shown.map((k) => (
              <li key={k.key} title={k.hint}>
                <span className="dot" style={{ background: k.color }} />
                <span>{k.label}</span>
                <span className="num">{t[k.key].toLocaleString()}</span>
                <span className="num muted">{pct(t[k.key], total)}</span>
              </li>
            ))}
          </ul>
        </>
      )}
    </div>
  );
}

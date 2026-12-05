import { useCallback, useEffect, useState } from "react";
import {
  api,
  errorMessage,
  type AgentContext,
  type ContextSettings,
  type Tokens,
} from "../api";
import { subscribe } from "../events";
import { Icon } from "./Icon";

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

/** What each agent in the conversation carries, kept fresh after replies. */
export function useRoomContext(roomId: string, memberCount: number) {
  const [agents, setAgents] = useState<AgentContext[]>([]);
  const [settings, setSettings] = useState<ContextSettings | null>(null);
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
        (e.type === "message.created" ||
          e.type === "message.updated" ||
          e.type === "context.changed") &&
        e.data.room_id === roomId
      )
        later();
    });
    return () => {
      window.clearTimeout(timer);
      off();
    };
  }, [roomId, load, memberCount]);

  const reset = useCallback(
    async (agentId: string) => {
      try {
        await api.newSession(roomId, agentId);
        await load();
      } catch (err) {
        setError(errorMessage(err));
      }
    },
    [roomId, load],
  );

  return { agents, settings, error, reset, reload: load };
}

/** One agent's context in this conversation, and a way to start over. */
export function AgentContextBlock({
  c,
  name,
  limit,
  messages,
  onReset,
}: {
  c?: AgentContext;
  name: string;
  limit: number;
  messages?: number;
  onReset: () => void;
}) {
  const total = c ? totalTokens(c.last) : 0;
  const used = c && limit > 0 ? Math.min(100, (c.last_input / limit) * 100) : 0;
  return (
    <div className="ctx-agent">
      <div className="section-head small">
        <span className="row-text">
          <span className="detail-title">Context</span>
          <span className="row-sub">
            {!c
              ? "Loading…"
              : c.compacting
                ? "Organizing memory and compacting…"
                : c.running
                  ? "Replying…"
                  : c.session
                    ? "Resumes its session"
                    : c.summary
                      ? "New session from its summary and the last 10 messages"
                      : `New session, last ${messages ?? "?"} messages`}
          </span>
        </span>
        {c?.session && (
          <button
            className="small"
            onClick={onReset}
            title="Its next reply starts a new session with the recent messages, without a summary"
          >
            <Icon name="refresh" size={14} />
            New session
          </button>
        )}
      </div>
      {c && total > 0 ? (
        <>
          <div
            style={{ display: "flex", alignItems: "baseline", gap: 8 }}
            title="What its last model call was sent. At the limit it organizes its memory and compacts after the reply."
          >
            <span className="ctx-big">{fmt(c.last_input)}</span>
            <span className="muted">
              {limit > 0 ? `of ${fmt(limit)} per call` : "per call"}
            </span>
            <span style={{ flex: 1 }} />
            {limit > 0 && (
              <span className={`badge${used >= 80 ? " warn" : ""}`}>
                {pct(c.last_input, limit)}
              </span>
            )}
          </div>
          {limit > 0 && (
            <div
              className="limit-bar"
              role="meter"
              aria-valuemin={0}
              aria-valuemax={limit}
              aria-valuenow={c.last_input}
              aria-label={`${name}'s context against the limit`}
            >
              <span
                style={{ width: `${used}%` }}
                className={used >= 80 ? "high" : ""}
              />
            </div>
          )}
          {/* The per-kind breakdown is for digging in; it stays folded so
              the panel leads with how full the context is. */}
          <details className="token-details">
            <summary>
              <Icon name="chevronRight" size={13} className="token-caret" />
              Token breakdown
            </summary>
            <TokenGroup
              title="Sent to the model"
              name={name}
              t={c.last}
              kinds={SENT}
            />
            <TokenGroup
              title="Written by the model"
              name={name}
              t={c.last}
              kinds={GENERATED}
            />
            <span className="meta">
              The breakdown sums every model call in the last reply, one per
              tool step.
            </span>
          </details>
        </>
      ) : (
        c && <span className="row-sub">No replies here yet.</span>
      )}
      {c && (
        <span className="meta">
          {c.unseen > 0
            ? `${c.unseen} new message${c.unseen === 1 ? "" : "s"} for it`
            : "Up to date"}
        </span>
      )}
    </div>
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
      <div className="section-head small">
        <span className="muted">{title}</span>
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

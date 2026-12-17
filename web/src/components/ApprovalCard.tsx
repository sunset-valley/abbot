import { useRef, useState } from "react";
import { api, ApiError, type ApprovalCard as Card } from "../api";
import { Icon } from "./Icon";

// An approval card: a write an agent asked to make through a connection,
// such as recording a transaction in ezBookkeeping. The server holds it
// until the owner approves (it then writes) or rejects it, optionally
// saying why. Either way the agent gets the decision as the owner's message.

const STATUS: Record<Card["status"], string> = {
  pending: "Waiting for approval",
  running: "Recording…",
  done: "Recorded",
  failed: "Failed",
  rejected: "Rejected",
};

/** add_transaction → Add transaction. */
export function humanize(key: string) {
  const s = key.replace(/[_-]+/g, " ").trim();
  return s.charAt(0).toUpperCase() + s.slice(1);
}

/** ezBookkeeping's transaction types, offered as a menu when editing. */
const TYPES = ["expense", "income", "transfer"];

type Scalar = string | number | boolean;

function scalar(v: unknown): v is Scalar {
  return (
    typeof v === "string" || typeof v === "number" || typeof v === "boolean"
  );
}

/**
 * The owner's edits as arguments of the same kinds as the card's, only those
 * that changed; or an error naming a number that doesn't read as one.
 */
export function changedArgs(
  args: Record<string, unknown>,
  draft: Record<string, string>,
): { args?: Record<string, Scalar>; error?: string } {
  const out: Record<string, Scalar> = {};
  for (const [k, text] of Object.entries(draft)) {
    const was = args[k];
    if (!scalar(was) || text === String(was)) continue;
    if (typeof was === "number") {
      const n = Number(text.trim());
      if (text.trim() === "" || !Number.isFinite(n))
        return { error: `${humanize(k)} must be a number.` };
      if (n !== was) out[k] = n;
    } else if (typeof was === "boolean") {
      out[k] = text === "true";
    } else {
      out[k] = text;
    }
  }
  return Object.keys(out).length ? { args: out } : {};
}

function show(v: unknown): string {
  if (v === null || v === undefined || v === "") return "—";
  if (Array.isArray(v)) return v.map(show).join(", ");
  if (typeof v === "object") return JSON.stringify(v);
  return String(v);
}

export function ApprovalCard({
  card,
  messageId,
}: {
  card: Card;
  messageId: string;
}) {
  const [busy, setBusy] = useState(false);
  const [rejecting, setRejecting] = useState(false);
  // The arguments as the owner is editing them, as text; null when not editing.
  const [draft, setDraft] = useState<Record<string, string> | null>(null);
  const [note, setNote] = useState("");
  const [error, setError] = useState("");
  const noteBox = useRef<HTMLTextAreaElement>(null);
  const pending = card.status === "pending";

  const startEditing = () => {
    const d: Record<string, string> = {};
    for (const [k, v] of Object.entries(card.args ?? {}))
      if (scalar(v)) d[k] = String(v);
    setDraft(d);
    setError("");
  };

  const decide = async (approve: boolean) => {
    let edits: Record<string, Scalar> | undefined;
    if (approve && draft) {
      const c = changedArgs(card.args ?? {}, draft);
      if (c.error) {
        setError(c.error);
        return;
      }
      edits = c.args;
    }
    setBusy(true);
    setError("");
    try {
      if (edits) await api.decideCard(messageId, card.id, true, "", edits);
      else
        await api.decideCard(messageId, card.id, approve, approve ? "" : note);
      // The card shows the outcome when the message update arrives.
    } catch (e) {
      setError(
        e instanceof ApiError && e.code === "CARD_DECIDED"
          ? "This was decided already."
          : e instanceof Error
            ? e.message
            : "Couldn't send your decision.",
      );
    } finally {
      setBusy(false);
    }
  };

  const args = Object.entries(card.args ?? {});
  return (
    <section
      className={`approval-card status-${card.status}`}
      aria-label={`${card.title || "Approval"}: ${card.summary}`}
    >
      <header className="approval-head">
        <Icon name="wallet" size={15} />
        <span className="approval-title">
          {card.title || "Approval"} · {humanize(card.tool)}
        </span>
        <span className="approval-status">{STATUS[card.status]}</span>
      </header>
      <p className="approval-summary">{card.summary}</p>
      {args.length > 0 && (
        <dl className="approval-args">
          {args.map(([k, v]) => (
            <div key={k}>
              <dt>
                {pending && draft && k in draft ? (
                  <label htmlFor={`${card.id}-${k}`}>{humanize(k)}</label>
                ) : (
                  humanize(k)
                )}
              </dt>
              <dd>
                {pending && draft && k in draft ? (
                  <ArgInput
                    id={`${card.id}-${k}`}
                    name={k}
                    was={v as Scalar}
                    value={draft[k]}
                    disabled={busy}
                    onChange={(text) => setDraft({ ...draft, [k]: text })}
                  />
                ) : (
                  show(v)
                )}
              </dd>
            </div>
          ))}
        </dl>
      )}
      {(card.status === "done" || card.status === "failed") && card.result && (
        <p className="approval-result small">{card.result}</p>
      )}
      {card.status === "rejected" && card.note && (
        <p className="approval-result small">{card.note}</p>
      )}
      {error && <p className="approval-error small">{error}</p>}
      {pending && rejecting && (
        <textarea
          ref={noteBox}
          className="approval-note"
          rows={2}
          maxLength={1000}
          placeholder="Why, or what to change (optional)"
          value={note}
          onChange={(e) => setNote(e.target.value)}
          disabled={busy}
        />
      )}
      {pending && (
        <footer className="approval-foot">
          {rejecting ? (
            <>
              <button
                className="ghost"
                onClick={() => setRejecting(false)}
                disabled={busy}
              >
                Cancel
              </button>
              <button
                className="danger"
                onClick={() => void decide(false)}
                disabled={busy}
              >
                Reject
              </button>
            </>
          ) : (
            <>
              {draft ? (
                <button
                  className="ghost"
                  onClick={() => {
                    setDraft(null);
                    setError("");
                  }}
                  disabled={busy}
                >
                  Discard edits
                </button>
              ) : (
                args.some(([, v]) => scalar(v)) && (
                  <button
                    className="ghost"
                    onClick={startEditing}
                    disabled={busy}
                  >
                    Edit
                  </button>
                )
              )}
              <button
                className="ghost"
                onClick={() => {
                  setDraft(null);
                  setRejecting(true);
                  requestAnimationFrame(() => noteBox.current?.focus());
                }}
                disabled={busy}
              >
                Reject…
              </button>
              <button
                className="primary"
                onClick={() => void decide(true)}
                disabled={busy}
              >
                {busy ? "Recording…" : draft ? "Approve with edits" : "Approve"}
              </button>
            </>
          )}
        </footer>
      )}
    </section>
  );
}

/** One argument's field: a menu for a transaction type or true/false, else text. */
function ArgInput({
  id,
  name,
  was,
  value,
  disabled,
  onChange,
}: {
  id: string;
  name: string;
  was: Scalar;
  value: string;
  disabled: boolean;
  onChange: (text: string) => void;
}) {
  const options =
    typeof was === "boolean"
      ? ["true", "false"]
      : name === "type" && TYPES.includes(String(was))
        ? TYPES
        : null;
  if (options)
    return (
      <select
        id={id}
        className="approval-input"
        value={value}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
      >
        {options.map((o) => (
          <option key={o} value={o}>
            {o}
          </option>
        ))}
      </select>
    );
  return (
    <input
      id={id}
      className="approval-input"
      inputMode={typeof was === "number" ? "decimal" : undefined}
      value={value}
      disabled={disabled}
      onChange={(e) => onChange(e.target.value)}
    />
  );
}

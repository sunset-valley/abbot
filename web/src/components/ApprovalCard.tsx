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
  const [note, setNote] = useState("");
  const [error, setError] = useState("");
  const noteBox = useRef<HTMLTextAreaElement>(null);
  const pending = card.status === "pending";

  const decide = async (approve: boolean) => {
    setBusy(true);
    setError("");
    try {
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
              <dt>{humanize(k)}</dt>
              <dd>{show(v)}</dd>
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
              <button
                className="ghost"
                onClick={() => {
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
                {busy ? "Recording…" : "Approve"}
              </button>
            </>
          )}
        </footer>
      )}
    </section>
  );
}

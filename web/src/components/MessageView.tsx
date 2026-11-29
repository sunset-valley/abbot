import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { api, type Message } from "../api";

function time(iso: string) {
  return new Date(iso).toLocaleTimeString([], {
    hour: "2-digit",
    minute: "2-digit",
  });
}

export function MessageView({
  message: m,
  tool,
}: {
  message: Message;
  tool?: string;
}) {
  const isOwner = m.author_kind === "owner";
  return (
    <article
      className={`message ${isOwner ? "from-owner" : "from-agent"} status-${m.status}`}
    >
      <header>
        <span className="author">{isOwner ? "You" : m.author_name}</span>
        <time dateTime={m.created_at}>{time(m.created_at)}</time>
      </header>
      {isOwner ? (
        <div className="body plain">{m.body}</div>
      ) : (
        m.body && (
          <div className="body markdown">
            <Markdown remarkPlugins={[remarkGfm]}>{m.body}</Markdown>
          </div>
        )
      )}
      {m.status === "streaming" && (
        <div className="activity">
          <span className="dot" aria-hidden="true" />
          {tool ? `Using ${tool}…` : m.body ? "Writing…" : "Thinking…"}
          {m.turn_id && (
            <button
              className="link small"
              onClick={() => void api.cancelTurn(m.turn_id!)}
            >
              Stop
            </button>
          )}
        </div>
      )}
      {m.status === "failed" && (
        <p className="error small">{m.error || "The reply failed."}</p>
      )}
      {m.status === "cancelled" && <p className="muted small">Stopped.</p>}
    </article>
  );
}

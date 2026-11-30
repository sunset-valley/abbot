import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { api, type Message } from "../api";

// roomFileFromHref maps a link in a message to a room file path: a
// relative link ("notes/plan.md") or a file:// link into the agent's local
// copy of this room. Other links stay ordinary links.
export function roomFileFromHref(
  href: string | undefined,
  roomId: string,
): string | null {
  if (!href) return null;
  if (href.startsWith("file://")) {
    const marker = `/rooms/${roomId}/`;
    const i = href.indexOf(marker);
    return i >= 0 ? decodeURIComponent(href.slice(i + marker.length)) : null;
  }
  if (
    /^[a-z][a-z0-9+.-]*:/i.test(href) ||
    href.startsWith("/") ||
    href.startsWith("#")
  )
    return null;
  return decodeURIComponent(href.replace(/^\.\//, ""));
}

function time(iso: string) {
  return new Date(iso).toLocaleTimeString([], {
    hour: "2-digit",
    minute: "2-digit",
  });
}

export function MessageView({
  message: m,
  tool,
  onOpenFile,
}: {
  message: Message;
  tool?: string;
  onOpenFile: (path: string) => void;
}) {
  const isOwner = m.author_kind === "owner";
  if (m.routine_id && m.author_kind === "system") {
    // A routine run's trigger: one line, which also stands for a quiet
    // run's reply.
    return (
      <div
        className={`routine-line small ${m.quiet ? "muted" : ""}`}
        title={m.body}
      >
        <span aria-hidden="true">⏰</span> {m.author_name}
        {m.quiet && " · nothing new"} ·{" "}
        <time dateTime={m.created_at}>{time(m.created_at)}</time>
      </div>
    );
  }
  if (m.routine_id && m.quiet) return null; // folded into the trigger line
  return (
    <article
      className={`message ${isOwner ? "from-owner" : "from-agent"} status-${m.status}`}
    >
      <header>
        <span className="author">{isOwner ? "You" : m.author_name}</span>
        <time dateTime={m.created_at}>{time(m.created_at)}</time>
        {m.source === "slack" && isOwner && (
          <span className="muted small">via Slack</span>
        )}
        {m.memory === false && (
          <span
            className="muted small"
            title="The librarian skips this message"
          >
            not remembered
          </span>
        )}
        {m.status !== "streaming" && (
          <button
            className="link small memory-toggle"
            onClick={() => void api.setMessageMemory(m.id, m.memory === false)}
            title={
              m.memory === false
                ? "Let the librarian remember this message"
                : "Keep this message out of the wiki"
            }
          >
            {m.memory === false ? "Remember" : "Forget"}
          </button>
        )}
      </header>
      {m.body && (
        <div className="body markdown">
          <Markdown
            remarkPlugins={[remarkGfm]}
            components={{
              a: ({ href, children }) => {
                const file = roomFileFromHref(href, m.room_id);
                if (file) {
                  return (
                    <a
                      href="#"
                      onClick={(e) => {
                        e.preventDefault();
                        onOpenFile(file);
                      }}
                    >
                      {children}
                    </a>
                  );
                }
                return (
                  <a href={href} target="_blank" rel="noreferrer noopener">
                    {children}
                  </a>
                );
              },
            }}
          >
            {m.body}
          </Markdown>
        </div>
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
      {m.files.length > 0 && (
        <div className="file-chips">
          {m.files.map((f) => (
            <button
              key={f}
              className="chip"
              onClick={() => onOpenFile(f)}
              title={`Open ${f}`}
            >
              {f}
            </button>
          ))}
        </div>
      )}
      {m.status === "failed" && (
        <p className="error small">{m.error || "The reply failed."}</p>
      )}
      {m.status === "cancelled" && <p className="muted small">Stopped.</p>}
    </article>
  );
}

import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { api, fileUrl, type Agent, type Card, type Message } from "../api";
import { clock } from "../time";
import { AgentAvatar, agentColor } from "./Avatar";
import { Icon } from "./Icon";
import { ApprovalCard } from "./ApprovalCard";
import { ChoiceCard } from "./ChoiceCard";
import { MailCard } from "./MailCard";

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

const imageFile = /\.(png|jpe?g|gif|webp|avif|bmp|svg)$/i;

// Long owner messages fold to this height, like a pasted brief in Claude.
const FOLD_PX = 240;

// OwnerBubble is the owner's message in a gray rounded bubble; a long one
// folds behind a fade with a Show more toggle.
function OwnerBubble({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  const [long, setLong] = useState(false);
  const [open, setOpen] = useState(false);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const measure = () => setLong(el.scrollHeight > FOLD_PX + 48);
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const folded = long && !open;
  return (
    <div className={`owner-bubble${folded ? " folded" : ""}`}>
      <div
        ref={ref}
        className="bubble markdown"
        style={folded ? { maxHeight: FOLD_PX } : undefined}
      >
        {children}
      </div>
      {long && (
        <button className="show-more" onClick={() => setOpen(!open)}>
          {open ? "Show less" : "Show more"}
        </button>
      )}
    </div>
  );
}

// RoutineLine is a routine run's trigger: one small line, which also
// stands for a quiet run's reply.
function RoutineLine({ m }: { m: Message }) {
  return (
    <div
      data-seq={m.seq}
      className={`routine-line small${m.quiet ? " muted" : ""}`}
      title={m.body}
    >
      <Icon name="clock" size={13} /> {m.author_name}
      {m.quiet && " · nothing new"} ·{" "}
      <time dateTime={m.created_at}>{clock(m.created_at)}</time>
    </div>
  );
}

// QuietRuns stands for several quiet runs of one routine in a row: one
// line with the time span and a count, which opens into the runs.
function QuietRuns({ runs }: { runs: Message[] }) {
  const [open, setOpen] = useState(false);
  const first = runs[0]!;
  const last = runs[runs.length - 1]!;
  if (open) {
    return (
      <div className="routine-runs">
        {runs.map((r) => (
          <RoutineLine key={r.id} m={r} />
        ))}
        <button
          className="routine-line small muted routine-fold"
          onClick={() => setOpen(false)}
          aria-expanded="true"
        >
          Fold {runs.length} runs
        </button>
      </div>
    );
  }
  return (
    <button
      data-seq={last.seq}
      className="routine-line small muted routine-fold"
      onClick={() => setOpen(true)}
      aria-expanded="false"
      title={runs.map((r) => clock(r.created_at)).join(", ")}
    >
      <Icon name="clock" size={13} /> {first.author_name} · nothing new ·{" "}
      <time dateTime={first.created_at}>{clock(first.created_at)}</time>–
      <time dateTime={last.created_at}>{clock(last.created_at)}</time>
      <span className="routine-count">×{runs.length}</span>
    </button>
  );
}

export function MessageView({
  message: m,
  runs,
  tool,
  agent,
  cont,
  onOpenFile,
  onOpenMail,
  openMail,
}: {
  message: Message;
  /** Quiet runs of one routine in a row, folded into this trigger's line. */
  runs?: Message[];
  tool?: string;
  /** The author, when it is a known agent. */
  agent?: Agent;
  /** Continues the previous message's author: no avatar or name. */
  cont?: boolean;
  onOpenFile: (path: string) => void;
  onOpenMail: (card: Card, id: string) => void;
  /** The card and message open in the preview pane. */
  openMail?: { cardId: string; id: string };
}) {
  const isOwner = m.author_kind === "owner";
  if (m.routine_id && m.author_kind === "system") {
    return runs && runs.length > 1 ? (
      <QuietRuns runs={runs} />
    ) : (
      <RoutineLine m={m} />
    );
  }
  if (m.routine_id && m.quiet) return null; // folded into the trigger line
  const who = agent ?? {
    id: m.agent_id ?? m.author_name,
    color: "",
    name: m.author_name,
  };
  const color = agentColor(who);
  const done = m.status !== "streaming";

  const markdown = m.body && (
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
  );
  const body =
    markdown &&
    (isOwner ? (
      <OwnerBubble>{markdown}</OwnerBubble>
    ) : (
      <div className="bubble markdown">{markdown}</div>
    ));

  const time = (
    <time
      className="meta"
      dateTime={m.created_at}
      title={new Date(m.created_at).toLocaleString()}
    >
      {clock(m.created_at)}
    </time>
  );

  // Agent messages show the time in the header; a follow-up without one
  // shows it first in the footer, before the hover-only buttons.
  const foot = (
    <div className="msg-foot">
      {!isOwner && cont && time}
      {isOwner && m.source === "slack" && (
        <span className="msg-flag">via Slack</span>
      )}
      {m.memory === false && (
        <span className="msg-flag" title="The librarian skips this message">
          <Icon name="bookOff" size={12} />
          Not remembered
        </span>
      )}
      <span className="msg-tools">
        {done && m.body && (
          <button
            onClick={() => void navigator.clipboard?.writeText(m.body)}
            aria-label="Copy message"
          >
            <Icon name="copy" size={13} />
            Copy
          </button>
        )}
        {done && (
          <button
            className="memory-toggle"
            onClick={() => void api.setMessageMemory(m.id, m.memory === false)}
            title={
              m.memory === false
                ? "Let the librarian remember this message"
                : "Keep this message out of the wiki"
            }
          >
            <Icon name={m.memory === false ? "book" : "bookOff"} size={13} />
            {m.memory === false ? "Remember" : "Forget"}
          </button>
        )}
      </span>
      {isOwner && time}
    </div>
  );

  // The owner's attachments come first, like a photo sent with a caption.
  const files = m.files.length > 0 && (
    <div className="file-chips">
      {m.files.map((f) =>
        isOwner && imageFile.test(f) ? (
          <button
            key={f}
            className="chip image-chip"
            onClick={() => onOpenFile(f)}
            title={`Open ${f}`}
          >
            <img src={fileUrl(m.room_id, f)} alt={f} loading="lazy" />
          </button>
        ) : (
          <button
            key={f}
            className="chip"
            onClick={() => onOpenFile(f)}
            title={`Open ${f}`}
          >
            <Icon name="file" />
            <span>{f}</span>
          </button>
        ),
      )}
    </div>
  );

  const extras = (
    <>
      {m.status === "streaming" && (
        <div className="activity">
          <span className="dots" style={{ color }} aria-hidden="true">
            <span />
            <span />
            <span />
          </span>
          {tool ? (
            <span className="tool-line">
              <span>{tool}</span>
              <Icon name="chevronRight" size={13} />
            </span>
          ) : (
            <span>{m.body ? "Writing…" : "Thinking…"}</span>
          )}
          {m.turn_id && (
            <button
              className="stop-btn"
              onClick={() => void api.cancelTurn(m.turn_id!)}
            >
              <Icon name="stop" size={12} />
              Stop
            </button>
          )}
        </div>
      )}
      {!isOwner && files}
      {m.cards?.map((c) =>
        c.kind === "choice" ? (
          <ChoiceCard key={c.id} card={c} messageId={m.id} />
        ) : c.kind === "approval" ? (
          <ApprovalCard key={c.id} card={c} messageId={m.id} />
        ) : (
          <MailCard
            key={c.id}
            card={c}
            openId={openMail?.cardId === c.id ? openMail.id : undefined}
            onOpen={(id) => onOpenMail(c, id)}
          />
        ),
      )}
      {m.status === "failed" && (
        <p className="error small" style={{ margin: 0 }}>
          {m.error || "The reply failed."}
        </p>
      )}
      {m.status === "cancelled" && (
        <p className="meta" style={{ margin: 0 }}>
          Stopped.
        </p>
      )}
    </>
  );

  if (isOwner) {
    return (
      <article
        data-seq={m.seq}
        data-author={m.author_name}
        className={`message from-owner status-${m.status}${cont ? " cont" : ""}`}
      >
        <div className="msg-col">
          {files}
          {body}
          {extras}
          {foot}
        </div>
      </article>
    );
  }
  return (
    <article
      data-seq={m.seq}
      data-author={m.author_name}
      data-agent={m.agent_id ?? undefined}
      className={`message from-agent status-${m.status}${cont ? " cont" : ""}`}
    >
      <div className="msg-col">
        {!cont && (
          <div className="msg-head">
            <AgentAvatar agent={who} size={20} />
            <span
              className="author"
              style={{ color: `color-mix(in srgb, ${color} 72%, var(--fg))` }}
            >
              {m.author_name}
            </span>
            <span className="meta">
              {agent && (
                <>
                  {agent.provider}
                  {agent.model && ` · ${agent.model}`}
                  {" · "}
                </>
              )}
              {time}
            </span>
          </div>
        )}
        {body}
        {extras}
        {foot}
      </div>
    </article>
  );
}

import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import {
  agentModelLabel,
  api,
  errorMessage,
  fileUrl,
  type Agent,
  type Card,
  type Message,
  type Routine,
} from "../api";
import { routinesUrl } from "../pages/RoutinesPage";
import { navigate } from "../router";
import { clock } from "../time";
import { AgentAvatar, agentColor } from "./Avatar";
import { Icon } from "./Icon";
import { ApprovalCard } from "./ApprovalCard";
import { ChoiceCard } from "./ChoiceCard";
import { MailCard } from "./MailCard";
import { MapCard, mapPlaces } from "./MapCard";
import { RoutineMade } from "./RoutineCard";
import { TodoCard } from "./TodoCard";
import { isKnownSystem, SystemMessage } from "./SystemMessage";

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
/**
 * Copies text and says so for a moment: the clipboard gives no sign of its
 * own, so without it a click looks like nothing happened.
 */
export function CopyButton({
  text,
  label,
  className,
  iconOnly,
}: {
  text: () => string;
  label: string;
  className?: string;
  iconOnly?: boolean;
}) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const t = setTimeout(() => setCopied(false), 1500);
    return () => clearTimeout(t);
  }, [copied]);
  return (
    <button
      type="button"
      className={className}
      aria-label={copied ? "Copied" : label}
      title={iconOnly ? (copied ? "Copied" : label) : undefined}
      onClick={() => {
        const done = navigator.clipboard?.writeText(text());
        if (done) void done.then(() => setCopied(true)).catch(() => {});
      }}
    >
      <Icon name={copied ? "check" : "copy"} size={13} />
      {!iconOnly && (copied ? "Copied" : "Copy")}
    </button>
  );
}

/**
 * The failed replies that can be tried again: each agent's newest reply in
 * the list, when it failed. An older failure has been answered or retried
 * since, and a routine runs its own failed run again.
 */
export function retryableIds(messages: Message[]): Set<string> {
  const newest = new Map<string, Message>();
  for (const m of messages)
    if (m.author_kind === "agent" && m.agent_id && !m.quiet)
      newest.set(m.agent_id, m);
  const ids = new Set<string>();
  for (const m of newest.values())
    if (m.status === "failed" && !m.routine_id) ids.add(m.id);
  return ids;
}

/** A failed reply's error, with a way to run the turn again. */
function FailedLine({ m, retryable }: { m: Message; retryable?: boolean }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function retry() {
    setBusy(true);
    setError("");
    try {
      // On success the server hides or replaces this reply through events.
      await api.retryMessage(m.id);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="failed-line">
      <p className="error small">{m.error || "The reply failed."}</p>
      {retryable && (
        <button
          className="retry-btn"
          onClick={() => void retry()}
          disabled={busy}
        >
          <Icon name="refresh" size={12} />
          {busy ? "Trying…" : "Try again"}
        </button>
      )}
      {error && (
        <p className="error small" role="alert">
          {error}
        </p>
      )}
    </div>
  );
}

/** A fenced code block with a button that copies just the code. */
function CodeBlock({ children }: { children?: ReactNode }) {
  const ref = useRef<HTMLPreElement>(null);
  return (
    <div className="code-block">
      <pre ref={ref}>{children}</pre>
      <CopyButton
        className="code-copy"
        label="Copy code"
        iconOnly
        text={() => (ref.current?.textContent ?? "").replace(/\n$/, "")}
      />
    </div>
  );
}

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

// ReminderCard is an agent's reply to a one-off routine: the routine's
// name on top, the reply under it.
function ReminderCard({
  routine,
  roomId,
  children,
}: {
  routine: Routine;
  roomId: string;
  children: ReactNode;
}) {
  const url = routinesUrl(roomId);
  const open = (e: React.MouseEvent) => {
    e.preventDefault();
    navigate(url);
  };
  return (
    <div className="reminder-card">
      <div className="reminder-head">
        <span className="reminder-icon" aria-hidden>
          <Icon name="bell" size={13} />
        </span>
        <span className="reminder-kicker">Reminder</span>
        <a className="reminder-name" href={url} onClick={open}>
          {routine.name}
        </a>
      </div>
      {children && <div className="bubble markdown">{children}</div>}
    </div>
  );
}

// RoutineLine is a routine run's trigger: one small line. Quiet runs
// (nothing new) are not shown at all; see routineRuns.ts.
function RoutineLine({ m }: { m: Message }) {
  return (
    <div data-seq={m.seq} className="routine-line small" title={m.body}>
      <Icon name="clock" size={13} /> {m.author_name} ·{" "}
      <time dateTime={m.created_at}>{clock(m.created_at)}</time>
    </div>
  );
}

export function MessageView({
  message: m,
  tool,
  agent,
  cont: follows,
  onOpenFile,
  onOpenMail,
  openMail,
  reminder,
  retryable,
}: {
  message: Message;
  tool?: string;
  /** The author, when it is a known agent. */
  agent?: Agent;
  /** Continues the previous message's author: no avatar or name. */
  cont?: boolean;
  onOpenFile: (path: string) => void;
  onOpenMail: (card: Card, id: string) => void;
  /** The card and message open in the preview pane. */
  openMail?: { cardId: string; id: string };
  /** The one-off routine this reply ran for: the reply shows as a card. */
  reminder?: Routine;
  /** A failed reply that can be tried again (see retryableIds). */
  retryable?: boolean;
}) {
  const isOwner = m.author_kind === "owner";
  // A reminder keeps its header, even right after the same agent.
  const cont = follows && !reminder;
  if (m.quiet) return null; // a quiet run or a passed reply never shows
  if (m.routine_id && m.author_kind === "system") return <RoutineLine m={m} />;
  const made =
    m.author_kind === "system"
      ? m.cards?.find((c) => c.kind === "routine")
      : undefined;
  if (made) return <RoutineMade m={m} card={made} />;
  if (isKnownSystem(m)) return <SystemMessage m={m} />;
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
        pre: CodeBlock,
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
  const body = reminder ? (
    <ReminderCard routine={reminder} roomId={m.room_id}>
      {markdown}
    </ReminderCard>
  ) : (
    markdown &&
    (isOwner ? (
      <OwnerBubble>{markdown}</OwnerBubble>
    ) : (
      <div className="bubble markdown">{markdown}</div>
    ))
  );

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
      {/* A routine's reply is left out of memory unless the routine says
          otherwise, so only a message the owner excluded gets the flag. */}
      {m.memory === false && !m.routine_id && (
        <span className="msg-flag" title="The librarian skips this message">
          <Icon name="bookOff" size={12} />
          Not remembered
        </span>
      )}
      <span className="msg-tools">
        {done && m.body && (
          <CopyButton text={() => m.body} label="Copy message" />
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

  // Places the agent linked on Google Maps, once the reply is done.
  const places = !isOwner && done && m.body ? mapPlaces(m.body) : [];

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
        ) : c.kind === "todo" ? (
          <TodoCard key={c.id} card={c} />
        ) : c.kind === "routine" ? null : (
          <MailCard
            key={c.id}
            card={c}
            openId={openMail?.cardId === c.id ? openMail.id : undefined}
            onOpen={(id) => onOpenMail(c, id)}
          />
        ),
      )}
      {places.map((p) => (
        <MapCard key={p.query} place={p} />
      ))}
      {m.status === "failed" && <FailedLine m={m} retryable={retryable} />}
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
              title={
                agent
                  ? [agent.provider, agentModelLabel(agent)]
                      .filter(Boolean)
                      .join(" · ")
                  : undefined
              }
            >
              {m.author_name}
            </span>
            <span className="meta">{time}</span>
          </div>
        )}
        {body}
        {extras}
        {foot}
      </div>
    </article>
  );
}

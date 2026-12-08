import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { readDraft, saveDraft } from "../drafts";
import { usePaneActive } from "../pane";
import { AgentAvatar } from "./Avatar";
import { Icon } from "./Icon";
import { errorMessage, type Agent } from "../api";
import { formatComments, type QuoteComment } from "./SelectionComment";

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

/** The @mentions that ask every agent in the room to reply. */
const allNames = ["all", "everyone", "所有人"];

/**
 * Whether body @mentions one of the agents, or everyone with @all, matched
 * like the server does: at each "@" the longest agent name that follows,
 * ignoring case.
 */
export function mentionsAny(body: string, agents: Agent[]): boolean {
  const names = [...agents.map((a) => a.name.toLowerCase()), ...allNames]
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

/**
 * compose builds the message to send: the comments as quotes, then the
 * text. In a room, a message that @mentions no one is addressed to the
 * agents whose messages it comments on.
 */
export function compose(
  text: string,
  comments: QuoteComment[],
  agents: Agent[],
  dm?: boolean,
): string {
  const parts = [formatComments(comments), text.trim()].filter(Boolean);
  let body = parts.join("\n\n");
  if (!body || dm || mentionsAny(body, agents)) return body;
  const names = [
    ...new Set(
      comments
        .map((c) => agents.find((a) => a.id === c.agentId)?.name)
        .filter((n): n is string => !!n),
    ),
  ];
  if (names.length) body = `${names.map((n) => `@${n}`).join(" ")}\n\n${body}`;
  return body;
}

/**
 * attachmentPath is where a file sent with a message goes in the room
 * files: uploads/<name>, numbered (photo-2.png) past the paths taken.
 */
export function attachmentPath(name: string, taken: Set<string>): string {
  const clean =
    name
      .replace(/[\\/\u0000-\u001f]+/g, "_")
      .trim()
      .replace(/^\.+/, "")
      .slice(-80)
      .replace(/^\.+/, "") || "file";
  const dot = clean.lastIndexOf(".");
  const [base, ext] =
    dot > 0 ? [clean.slice(0, dot), clean.slice(dot)] : [clean, ""];
  let p = `uploads/${clean}`;
  for (let i = 2; taken.has(p); i++) p = `uploads/${base}-${i}${ext}`;
  return p;
}

/** A file picked to send with the next message. */
interface Staged {
  id: number;
  file: File;
  /** An object URL for an image's thumbnail. */
  preview?: string;
}

let stagedSeq = 0;

function formatSize(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${Math.round(n / 1024)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

/**
 * Whether a paste should attach its files rather than insert its text.
 * Finder and file managers put the copied files' names (or paths) in the
 * text, so that text still means "these files". Office apps put a picture
 * of the copied text next to it; that text is not a file name, so it wins.
 */
export function pasteAttaches(names: string[], text: string): boolean {
  if (!names.length) return false;
  const t = text.trim();
  return t === "" || names.every((n) => t.includes(n));
}

const maxFiles = 20;
const maxFileSize = 50 * 1024 * 1024;

const mac =
  typeof navigator !== "undefined" &&
  /Mac|iPhone|iPad/.test(navigator.platform);
const queueKey = mac ? "⌘Enter" : "Ctrl+Enter";

/**
 * Whether a key press outside any field should start a message: a single
 * printable character with no shortcut modifier, while nothing that takes
 * text itself (a field, a dialog, a menu) has the focus. A clicked link or
 * button keeps the focus but does nothing with a letter, so it does not
 * count: opening a conversation and typing must just work.
 */
export function startsTyping(e: KeyboardEvent): boolean {
  if (e.defaultPrevented || e.isComposing) return false;
  if (e.metaKey || e.ctrlKey || e.altKey) return false;
  if (e.key.length !== 1 || e.key === " ") return false;
  const t = e.target;
  if (!(t instanceof Element)) return true;
  if (
    t.closest(
      'input, textarea, select, [contenteditable=""], [contenteditable="true"], [role="dialog"], [role="menu"], [role="listbox"]',
    )
  )
    return false;
  return !document.querySelector('[role="dialog"], [aria-modal="true"]');
}

export function Composer({
  agents,
  onSend,
  busy,
  canAttach = true,
  dm,
  roomName,
  comments = [],
  onRemoveComment,
  onSent,
  dropZone,
  draftKey,
  notice,
  grabsTyping,
}: {
  agents: Agent[];
  /**
   * Sends the message with the files picked for it. interrupt asks to stop
   * the replies in progress of the agents it wakes instead of queueing it
   * behind them.
   */
  onSend: (body: string, interrupt: boolean, files: File[]) => Promise<void>;
  /** An agent is replying in the room right now. */
  busy?: boolean;
  /** Files can be sent with a message. */
  canAttach?: boolean;
  /** In a DM the agent answers every message, so no mentions are needed. */
  dm?: boolean;
  roomName: string;
  /** Comments on selected passages, sent before the text. */
  comments?: QuoteComment[];
  onRemoveComment?: (id: string) => void;
  /** Called after a send succeeds. */
  onSent?: () => void;
  /**
   * The element that takes dropped files for this composer, such as the
   * whole conversation column. Defaults to the composer box alone.
   */
  dropZone?: React.RefObject<HTMLElement | null>;
  /** Keeps unsent text under this key, such as the room's id. */
  draftKey?: string;
  /** A standing warning under the box, such as "the agent is offline". */
  notice?: string;
  /** Typing anywhere on the page, outside a field, lands in this box. */
  grabsTyping?: boolean;
}) {
  const [text, setText] = useState(() => (draftKey ? readDraft(draftKey) : ""));
  const [caret, setCaret] = useState(0);
  const [active, setActive] = useState(0);
  const [error, setError] = useState("");
  const [sending, setSending] = useState(false);
  const [staged, setStaged] = useState<Staged[]>([]);
  const ref = useRef<HTMLTextAreaElement>(null);
  const fileInput = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (draftKey) saveDraft(draftKey, text);
  }, [draftKey, text]);

  // Start typing anywhere and it goes to the message, as in any chat app.
  // Focusing during keydown lets the same keystroke land in the box.
  const paneActive = usePaneActive();
  useEffect(() => {
    if (!grabsTyping || !paneActive) return;
    const onKey = (e: KeyboardEvent) => {
      if (startsTyping(e)) ref.current?.focus();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [grabsTyping, paneActive]);

  // Grow with the text up to the CSS max-height, then scroll.
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${el.scrollHeight}px`;
  }, [text]);

  // Free the thumbnails when the composer goes away.
  const stagedRef = useRef(staged);
  stagedRef.current = staged;
  useEffect(
    () => () =>
      stagedRef.current.forEach(
        (s) => s.preview && URL.revokeObjectURL(s.preview),
      ),
    [],
  );

  function stage(list: FileList | File[] | null) {
    const picked = Array.from(list ?? []);
    if (fileInput.current) fileInput.current.value = "";
    if (!picked.length || !canAttach) return;
    const tooBig = picked.filter((f) => f.size > maxFileSize);
    const ok = picked.filter((f) => f.size <= maxFileSize);
    const room = Math.max(0, maxFiles - staged.length);
    const added = ok.slice(0, room).map((file) => ({
      id: ++stagedSeq,
      file,
      preview: file.type.startsWith("image/")
        ? URL.createObjectURL(file)
        : undefined,
    }));
    setStaged((s) => [...s, ...added]);
    setError(
      tooBig.length
        ? `${tooBig.map((f) => f.name).join(", ")}: files are limited to 50 MB.`
        : ok.length > room
          ? `Send at most ${maxFiles} files at once.`
          : "",
    );
    ref.current?.focus();
  }

  function unstage(id: number) {
    setStaged((s) => {
      const gone = s.find((x) => x.id === id);
      if (gone?.preview) URL.revokeObjectURL(gone.preview);
      return s.filter((x) => x.id !== id);
    });
  }

  function onPaste(e: React.ClipboardEvent<HTMLTextAreaElement>) {
    const pasted = Array.from(e.clipboardData.files);
    if (
      !canAttach ||
      !pasteAttaches(
        pasted.map((f) => f.name),
        e.clipboardData.getData("text/plain"),
      )
    )
      return;
    e.preventDefault();
    stage(pasted);
  }

  const [dragging, setDragging] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  // The listeners are attached once; they read the latest stage and canAttach.
  const dropState = useRef({ stage, canAttach });
  dropState.current = { stage, canAttach };
  useEffect(() => {
    const zone = dropZone?.current ?? box.current;
    if (!zone) return;
    const hasFiles = (e: DragEvent) =>
      dropState.current.canAttach && !!e.dataTransfer?.types.includes("Files");
    const over = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      e.preventDefault();
      e.dataTransfer!.dropEffect = "copy";
      setDragging(true);
    };
    const leave = (e: DragEvent) => {
      if (!zone.contains(e.relatedTarget as Node | null)) setDragging(false);
    };
    const drop = (e: DragEvent) => {
      setDragging(false);
      if (!hasFiles(e)) return;
      e.preventDefault();
      dropState.current.stage(e.dataTransfer!.files);
    };
    // A drag that ends anywhere else (or is cancelled) clears the highlight.
    const end = () => setDragging(false);
    zone.addEventListener("dragover", over);
    zone.addEventListener("dragleave", leave);
    zone.addEventListener("drop", drop);
    window.addEventListener("drop", end);
    window.addEventListener("dragend", end);
    return () => {
      zone.removeEventListener("dragover", over);
      zone.removeEventListener("dragleave", leave);
      zone.removeEventListener("drop", drop);
      window.removeEventListener("drop", end);
      window.removeEventListener("dragend", end);
    };
  }, [dropZone]);

  const query = dm ? null : mentionQuery(text, caret);
  const body = compose(text, comments, agents, dm);
  const canSend = body !== "" || staged.length > 0;
  const unaddressed =
    !dm && agents.length > 0 && canSend && !mentionsAny(body, agents);
  // Suggestions for the @mention at the caret: "all" (every agent must
  // reply) when the room has more than one agent, then matching agents.
  const suggestions = useMemo((): (Agent | null)[] => {
    if (query === null) return [];
    const q = query.toLowerCase();
    const matching = agents.filter((a) => a.name.toLowerCase().startsWith(q));
    return agents.length > 1 && "all".startsWith(q)
      ? [null, ...matching]
      : matching;
  }, [agents, query]);

  function pick(agent: Agent | null) {
    const start = caret - (query?.length ?? 0) - 1;
    const before = `${text.slice(0, start)}@${agent ? agent.name : "all"} `;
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
    if (!canSend || sending) return;
    setSending(true);
    setError("");
    try {
      await onSend(
        body,
        interrupt && !!busy,
        staged.map((s) => s.file),
      );
      setText("");
      setCaret(0);
      staged.forEach((s) => s.preview && URL.revokeObjectURL(s.preview));
      setStaged([]);
      onSent?.();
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
            <li
              key={a?.id ?? "@all"}
              role="option"
              aria-selected={i === active}
            >
              <button
                type="button"
                onMouseDown={(e) => {
                  e.preventDefault();
                  pick(a);
                }}
              >
                {a ? (
                  <AgentAvatar agent={a} size={26} />
                ) : (
                  <span className="mention-all" aria-hidden="true">
                    @
                  </span>
                )}
                <span>@{a ? a.name : "all"}</span>
                <span className="meta">
                  {a ? a.provider : "every agent replies"}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
      {comments.length > 0 && (
        <ul className="comment-tray" aria-label="Comments to send">
          {comments.map((c) => (
            <li key={c.id} className="comment-chip">
              <div className="comment-chip-text">
                <span className="comment-chip-quote" title={c.quote}>
                  {c.quote}
                </span>
                <span className="comment-chip-body">{c.comment}</span>
              </div>
              <button
                type="button"
                className="comment-chip-x"
                aria-label="Remove comment"
                title="Remove"
                onClick={() => onRemoveComment?.(c.id)}
              >
                <Icon name="x" size={13} />
              </button>
            </li>
          ))}
        </ul>
      )}
      <div
        ref={box}
        className={dragging ? "composer-box dropping" : "composer-box"}
      >
        {staged.length > 0 && (
          <ul className="attach-tray" aria-label="Files to send">
            {staged.map((s) => (
              <li
                key={s.id}
                className={`attach-chip${s.preview ? " image" : ""}`}
                title={s.file.name}
              >
                {s.preview ? (
                  <img src={s.preview} alt={s.file.name} />
                ) : (
                  <>
                    <span className="attach-icon">
                      <Icon name="file" size={16} />
                    </span>
                    <span className="attach-text">
                      <span className="attach-name">{s.file.name}</span>
                      <span className="attach-size">
                        {formatSize(s.file.size)}
                      </span>
                    </span>
                  </>
                )}
                <button
                  type="button"
                  className="attach-x"
                  aria-label={`Remove ${s.file.name}`}
                  title="Remove"
                  onClick={() => unstage(s.id)}
                  disabled={sending}
                >
                  <Icon name="x" size={12} />
                </button>
              </li>
            ))}
          </ul>
        )}
        <button
          type="button"
          className="icon-btn"
          aria-label="Attach files"
          title="Attach files or images"
          onClick={() => fileInput.current?.click()}
          disabled={!canAttach || sending}
        >
          <Icon name="plus" />
        </button>
        <input
          ref={fileInput}
          type="file"
          multiple
          hidden
          onChange={(e) => stage(e.target.files)}
        />
        <textarea
          ref={ref}
          rows={1}
          aria-label={`Message ${roomName}`}
          placeholder={
            comments.length
              ? "Add a message, or send the comments"
              : `Message ${roomName}`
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
          onPaste={onPaste}
        />
        <button
          type="button"
          className="send"
          onClick={() => void submit(true)}
          disabled={sending || !canSend}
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
        className={`composer-note${error ? " error" : notice && !unaddressed ? " warn" : ""}`}
        aria-live="polite"
      >
        {error
          ? error
          : unaddressed
            ? "No @mention: agents reply only if it concerns them. @all asks everyone."
            : sending && staged.length
              ? `Uploading ${staged.length === 1 ? "1 file" : `${staged.length} files`}…`
              : notice
                ? notice
                : canSend
                  ? busy
                    ? `Enter to interrupt the reply and send, ${queueKey} to queue`
                    : "Enter to send, Shift+Enter for a new line"
                  : !dm && agents.length
                    ? `@${agents[0].name} to ask an agent`
                    : ""}
      </div>
    </div>
  );
}

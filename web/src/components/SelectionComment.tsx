import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type RefObject,
} from "react";
import { Icon } from "./Icon";

/** A comment on a passage the owner selected in a message. */
export type QuoteComment = {
  id: string;
  quote: string;
  comment: string;
  /** The author of the quoted message. */
  author: string;
  /** The quoted message's agent, when an agent wrote it. */
  agentId?: string;
};

/**
 * formatComments renders comments as Markdown quotes, each followed by its
 * comment, to go before the rest of the message.
 */
export function formatComments(comments: QuoteComment[]): string {
  return comments
    .map((c) => {
      const quote = c.quote
        .trim()
        .split("\n")
        .map((l) => `> ${l}`.trimEnd())
        .join("\n");
      return `${quote}\n\n${c.comment.trim()}`;
    })
    .join("\n\n");
}

// The longest quote kept; a longer selection is cut with an ellipsis.
const MAX_QUOTE = 2000;

type Picked = {
  range: Range;
  quote: string;
  author: string;
  agentId?: string;
};

// pickSelection returns the selected text when it lies inside one
// message's body within root, or null.
function pickSelection(root: HTMLElement): Picked | null {
  const sel = window.getSelection();
  if (!sel || sel.isCollapsed || sel.rangeCount === 0) return null;
  const range = sel.getRangeAt(0);
  const el = (n: Node) => (n instanceof Element ? n : n.parentElement);
  const start = el(range.startContainer)?.closest(".message .bubble");
  const end = el(range.endContainer)?.closest(".message .bubble");
  if (!start || start !== end || !root.contains(start)) return null;
  let quote = sel
    .toString()
    .replace(/\n{3,}/g, "\n\n")
    .trim();
  if (!quote) return null;
  if (quote.length > MAX_QUOTE) quote = `${quote.slice(0, MAX_QUOTE)}…`;
  const article = start.closest<HTMLElement>("article.message");
  return {
    range: range.cloneRange(),
    quote,
    author: article?.dataset.author ?? "",
    agentId: article?.dataset.agent || undefined,
  };
}

// highlight marks the draft's passage while the selection itself is gone
// (the comment box has focus). Browsers without the Highlight API skip it.
function highlight(range: Range | null) {
  const reg = (
    globalThis as {
      CSS?: { highlights?: Map<string, unknown> };
      Highlight?: new (r: Range) => unknown;
    }
  ).CSS?.highlights;
  const H = (globalThis as { Highlight?: new (r: Range) => unknown }).Highlight;
  if (!reg || !H) return;
  if (range) reg.set("comment-draft", new H(range));
  else reg.delete("comment-draft");
}

/**
 * SelectionComment shows a small menu over text selected in a message,
 * then a box to comment on it; Enter adds the comment to the composer.
 */
export function SelectionComment({
  root,
  onAdd,
}: {
  /** The scrolling message list. */
  root: RefObject<HTMLElement | null>;
  onAdd: (c: Omit<QuoteComment, "id">) => void;
}) {
  const [picked, setPicked] = useState<Picked | null>(null);
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState("");
  const [pos, setPos] = useState<{
    top: number;
    left: number;
    below: boolean;
  }>();
  const pop = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLTextAreaElement>(null);

  function close() {
    setPicked(null);
    setEditing(false);
    setText("");
    highlight(null);
  }

  // Watch for selections made in the list, by mouse or keyboard.
  useEffect(() => {
    const el = root.current;
    if (!el) return;
    const check = () =>
      // Let the click that ends a selection settle first.
      setTimeout(() => {
        if (editing) return;
        setPicked(pickSelection(el));
      }, 0);
    const onKey = (e: KeyboardEvent) => {
      if (e.shiftKey || e.key === "Shift") check();
    };
    el.addEventListener("mouseup", check);
    el.addEventListener("keyup", onKey);
    return () => {
      el.removeEventListener("mouseup", check);
      el.removeEventListener("keyup", onKey);
    };
  }, [root, editing]);

  // Drop the menu when the selection goes away (a click elsewhere).
  useEffect(() => {
    if (!picked || editing) return;
    const onChange = () => {
      const sel = window.getSelection();
      if (!sel || sel.isCollapsed) setPicked(null);
    };
    document.addEventListener("selectionchange", onChange);
    return () => document.removeEventListener("selectionchange", onChange);
  }, [picked, editing]);

  // Close the comment box on a click outside it.
  useEffect(() => {
    if (!editing) return;
    const onDown = (e: MouseEvent) => {
      if (!pop.current?.contains(e.target as Node)) close();
    };
    document.addEventListener("mousedown", onDown);
    return () => document.removeEventListener("mousedown", onDown);
  }, [editing]);

  // Place the menu above the selection (below it near the top), and keep
  // it there while the list scrolls.
  useLayoutEffect(() => {
    if (!picked) return;
    const place = () => {
      const r = picked.range.getBoundingClientRect();
      const w = pop.current?.offsetWidth ?? 0;
      const h = pop.current?.offsetHeight ?? 0;
      const list = root.current?.getBoundingClientRect();
      const below = r.top - h - 8 < (list?.top ?? 0);
      const left = Math.min(
        Math.max(r.left + r.width / 2 - w / 2, 8),
        window.innerWidth - w - 8,
      );
      setPos({ top: below ? r.bottom + 8 : r.top - h - 8, left, below });
    };
    place();
    const el = root.current;
    el?.addEventListener("scroll", place);
    window.addEventListener("resize", place);
    return () => {
      el?.removeEventListener("scroll", place);
      window.removeEventListener("resize", place);
    };
  }, [picked, editing, root]);

  if (!picked) return null;

  function startComment() {
    setEditing(true);
    highlight(picked!.range);
    window.getSelection()?.removeAllRanges();
    requestAnimationFrame(() => input.current?.focus());
  }

  function add() {
    const comment = text.trim();
    if (!comment || !picked) return;
    onAdd({
      quote: picked.quote,
      comment,
      author: picked.author,
      agentId: picked.agentId,
    });
    close();
  }

  return (
    <div
      ref={pop}
      className={`sel-pop${editing ? " editing" : ""}`}
      style={{
        top: pos?.top ?? -9999,
        left: pos?.left ?? -9999,
      }}
      role={editing ? "dialog" : "toolbar"}
      aria-label={editing ? "Comment on the selection" : "Selection"}
      onMouseDown={(e) => {
        // Keep the selection when the menu is clicked.
        if (!editing) e.preventDefault();
      }}
    >
      {editing ? (
        <>
          <textarea
            ref={input}
            rows={2}
            value={text}
            placeholder="Add a comment…"
            aria-label="Comment"
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return;
              if (e.key === "Escape") {
                e.preventDefault();
                close();
              } else if (e.key === "Enter" && !e.shiftKey) {
                e.preventDefault();
                add();
              }
            }}
          />
          <div className="sel-pop-foot">
            <span className="meta">
              Enter to add · Shift+Enter for a new line
            </span>
            <button
              type="button"
              className="sel-add"
              onClick={add}
              disabled={!text.trim()}
              aria-label="Add comment"
            >
              <Icon name="arrowUp" size={14} />
            </button>
          </div>
        </>
      ) : (
        <>
          <button type="button" onClick={startComment}>
            <Icon name="message" size={14} />
            Comment
          </button>
          <button
            type="button"
            onClick={() => {
              void navigator.clipboard?.writeText(picked.quote);
              window.getSelection()?.removeAllRanges();
              close();
            }}
          >
            <Icon name="copy" size={14} />
            Copy
          </button>
        </>
      )}
    </div>
  );
}

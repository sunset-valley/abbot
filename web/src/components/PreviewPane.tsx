import { useEffect, useState, type ReactNode } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { errorMessage, fileUrl, type Card } from "../api";
import { Icon } from "./Icon";
import { useResizablePane } from "./ResizablePane";

// The preview pane docks on the right of a room and shows one thing at a
// time: a room file or an email from a mail card. While it is open it takes
// the room panel's place.

/** What the preview pane shows. */
export type PreviewTarget =
  { kind: "file"; path: string } | { kind: "mail"; card: Card; id: string };

/** The pane's frame: a title, actions, a close button and the content. */
export function PreviewPane({
  title,
  label,
  actions,
  onClose,
  children,
}: {
  title: ReactNode;
  /** The accessible name, when title is not plain text. */
  label: string;
  actions?: ReactNode;
  onClose: () => void;
  children: ReactNode;
}) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  const pane = useResizablePane({
    storageKey: "bot.preview.ratio",
    minPx: 360,
    label: "Resize preview",
  });

  return (
    <aside
      ref={pane.paneRef}
      className={pane.dragging ? "preview-pane resizing" : "preview-pane"}
      aria-label={label}
      style={pane.style}
    >
      {pane.handle}
      <header className="preview-head">
        <strong className="preview-title" title={label}>
          {title}
        </strong>
        <div className="actions">
          {actions}
          <button
            className="icon-btn"
            onClick={onClose}
            aria-label="Close preview"
            title="Close"
          >
            <Icon name="x" />
          </button>
        </div>
      </header>
      <div className="preview-body scroll">{children}</div>
    </aside>
  );
}

const imageExt = /\.(png|jpe?g|gif|webp|svg|avif)$/i;
const textExt =
  /\.(md|markdown|txt|json|csv|tsv|ya?ml|toml|xml|html?|css|js|ts|tsx|jsx|go|py|rs|sh|sql|log)$/i;

/** A room file in the preview pane. */
export function FilePreview({
  roomId,
  path,
  onClose,
}: {
  roomId: string;
  path: string;
  onClose: () => void;
}) {
  const [text, setText] = useState<string | null>(null);
  const [error, setError] = useState("");
  const isImage = imageExt.test(path);
  const isText = textExt.test(path);

  useEffect(() => {
    setText(null);
    setError("");
    if (!isText) return;
    let cancelled = false;
    fetch(fileUrl(roomId, path), { credentials: "same-origin" })
      .then(async (res) => {
        if (!res.ok)
          throw new Error(
            res.status === 404 ? "The file no longer exists." : res.statusText,
          );
        return res.text();
      })
      .then((t) => !cancelled && setText(t))
      .catch((err: unknown) => !cancelled && setError(errorMessage(err)));
    return () => {
      cancelled = true;
    };
  }, [roomId, path, isText]);

  return (
    <PreviewPane
      title={path}
      label={path}
      onClose={onClose}
      actions={
        <a
          className="icon-btn preview-action"
          href={fileUrl(roomId, path, true)}
          aria-label="Download"
          title="Download"
        >
          <Icon name="download" size={15} />
        </a>
      }
    >
      {error && <p className="error">{error}</p>}
      {isImage && <img src={fileUrl(roomId, path)} alt={path} />}
      {isText && text !== null && /\.(md|markdown)$/i.test(path) && (
        <div className="markdown">
          <Markdown remarkPlugins={[remarkGfm]}>{text}</Markdown>
        </div>
      )}
      {isText && text !== null && !/\.(md|markdown)$/i.test(path) && (
        <pre>{text}</pre>
      )}
      {!isImage && !isText && (
        <p className="muted">
          No preview for this file type. Download it to open.
        </p>
      )}
    </PreviewPane>
  );
}

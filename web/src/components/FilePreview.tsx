import { useEffect, useState } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { errorMessage, fileUrl } from "../api";

const imageExt = /\.(png|jpe?g|gif|webp|svg|avif)$/i;
const textExt =
  /\.(md|markdown|txt|json|csv|tsv|ya?ml|toml|xml|html?|css|js|ts|tsx|jsx|go|py|rs|sh|sql|log)$/i;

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

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  return (
    <div className="preview-backdrop" onClick={onClose}>
      <div
        className="preview"
        role="dialog"
        aria-label={path}
        onClick={(e) => e.stopPropagation()}
      >
        <header className="preview-head">
          <strong title={path}>{path}</strong>
          <div className="actions">
            <a className="small" href={fileUrl(roomId, path, true)}>
              Download
            </a>
            <button
              className="link"
              onClick={onClose}
              aria-label="Close preview"
            >
              Close
            </button>
          </div>
        </header>
        <div className="preview-body">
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
        </div>
      </div>
    </div>
  );
}

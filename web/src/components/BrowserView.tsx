import { useEffect, useState } from "react";
import { api, ApiError, errorMessage, type Agent } from "../api";

const refreshMs = 2000;

/**
 * A live view of the agent Chrome on an agent's computer: its most recently
 * used web page, refreshed every few seconds. Agents of one computer share
 * that Chrome, so the page may be another agent's.
 */
export function BrowserView({
  agent,
  onClose,
}: {
  agent: Agent;
  onClose: () => void;
}) {
  const [src, setSrc] = useState("");
  const [note, setNote] = useState("Loading…");

  useEffect(() => {
    let stopped = false;
    let current = "";
    let timer = 0;
    async function tick() {
      try {
        const url = await api.agentScreenshot(agent.id);
        if (stopped) {
          URL.revokeObjectURL(url);
          return;
        }
        if (current) URL.revokeObjectURL(current);
        current = url;
        setSrc(url);
        setNote("");
      } catch (err) {
        if (stopped) return;
        setNote(
          err instanceof ApiError && err.code === "NO_WINDOW"
            ? "No web page is open in the agent browser."
            : errorMessage(err),
        );
      }
      if (!stopped) timer = window.setTimeout(() => void tick(), refreshMs);
    }
    void tick();
    return () => {
      stopped = true;
      window.clearTimeout(timer);
      if (current) URL.revokeObjectURL(current);
    };
  }, [agent.id, agent.name]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  return (
    <div className="preview-backdrop" onClick={onClose}>
      <div
        className="preview browser-view"
        role="dialog"
        aria-label={`Browser on ${agent.name}'s computer`}
        onClick={(e) => e.stopPropagation()}
      >
        <header className="preview-head">
          <strong>Agent browser · {agent.name}&rsquo;s computer</strong>
          <div className="actions">
            <span className="muted small">Live · every 2 s</span>
            <button
              className="link"
              onClick={onClose}
              aria-label="Close browser view"
            >
              Close
            </button>
          </div>
        </header>
        <div className="preview-body">
          {note && <p className="muted">{note}</p>}
          {src && (
            <img src={src} alt="Most recently used page in the agent browser" />
          )}
        </div>
      </div>
    </div>
  );
}

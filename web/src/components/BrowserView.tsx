import { useEffect, useState } from "react";
import { api, ApiError, errorMessage, type Agent } from "../api";

const refreshMs = 2000;

/** A live view of an agent's browser window, refreshed every few seconds. */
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
            ? `${agent.name} has not opened the browser yet.`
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
        aria-label={`${agent.name}'s browser`}
        onClick={(e) => e.stopPropagation()}
      >
        <header className="preview-head">
          <strong>{agent.name}&rsquo;s browser</strong>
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
          {src && <img src={src} alt={`${agent.name}'s browser window`} />}
        </div>
      </div>
    </div>
  );
}

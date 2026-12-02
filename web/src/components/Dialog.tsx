import { useEffect, useRef, useState } from "react";

// In-page replacements for window.confirm, window.prompt and window.alert.
// Some browsers (the desktop app's among them) never show the native ones
// and answer "cancel", which silently stops the action.

interface Request {
  kind: "confirm" | "prompt" | "alert";
  message: string;
  value: string;
  danger: boolean;
  /** The confirm button's text; "Delete" for danger, else "OK". */
  confirmLabel?: string;
  resolve: (v: string | null) => void;
}

let show: ((r: Request) => void) | null = null;

function ask(
  kind: Request["kind"],
  message: string,
  value = "",
  danger = false,
  confirmLabel?: string,
): Promise<string | null> {
  return new Promise((resolve) => {
    if (!show) {
      resolve(null);
      return;
    }
    show({ kind, message, value, danger, confirmLabel, resolve });
  });
}

/** Asks yes or no; resolves true for yes. */
export async function confirmDialog(
  message: string,
  opts: { danger?: boolean; confirmLabel?: string } = {},
): Promise<boolean> {
  return (
    (await ask(
      "confirm",
      message,
      "",
      opts.danger ?? false,
      opts.confirmLabel,
    )) !== null
  );
}

/** Asks for text; resolves null when cancelled. */
export function promptDialog(
  message: string,
  value = "",
): Promise<string | null> {
  return ask("prompt", message, value);
}

/** Shows a message until dismissed. */
export async function alertDialog(message: string): Promise<void> {
  await ask("alert", message);
}

/** Renders the open dialog; mount once at the app root. */
export function DialogHost() {
  const [req, setReq] = useState<Request | null>(null);
  const [text, setText] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const ok = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    show = (r) => {
      setText(r.value);
      setReq(r);
    };
    return () => {
      show = null;
    };
  }, []);

  useEffect(() => {
    if (!req) return;
    if (req.kind === "prompt") input.current?.select();
    else ok.current?.focus();
  }, [req]);

  if (!req) return null;
  const close = (v: string | null) => {
    req.resolve(v);
    setReq(null);
  };
  return (
    <div
      className="dialog-scrim"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) close(null);
      }}
    >
      <form
        className="dialog"
        role="dialog"
        aria-modal="true"
        aria-label={req.message}
        onSubmit={(e) => {
          e.preventDefault();
          close(req.kind === "prompt" ? text : "ok");
        }}
        onKeyDown={(e) => {
          if (e.key === "Escape") close(null);
        }}
      >
        <p>{req.message}</p>
        {req.kind === "prompt" && (
          <input
            ref={input}
            value={text}
            onChange={(e) => setText(e.target.value)}
            aria-label={req.message}
          />
        )}
        <div className="dialog-actions">
          {req.kind !== "alert" && (
            <button type="button" className="link" onClick={() => close(null)}>
              Cancel
            </button>
          )}
          <button
            ref={ok}
            type="submit"
            className={req.danger ? "danger-button" : ""}
          >
            {req.kind === "alert"
              ? "OK"
              : (req.confirmLabel ?? (req.danger ? "Delete" : "OK"))}
          </button>
        </div>
      </form>
    </div>
  );
}

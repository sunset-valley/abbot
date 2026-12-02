import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import Markdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import {
  api,
  ApiError,
  errorMessage,
  type Card,
  type MailBody,
  type MailItem,
} from "../api";
import { subscribe } from "../events";
import { Icon } from "./Icon";
import { PreviewPane } from "./PreviewPane";

// An email from a mail card, in the preview pane. Mail is written by
// outside senders: headers are plain text, a text body is Markdown with raw
// HTML off, and an HTML body (already sanitized by the server) is shown in
// a sandboxed frame with scripts off and remote images blocked until the
// owner asks for them.

/** The document an HTML email is shown in. */
export function mailFrameDoc(html: string, showImages: boolean): string {
  const img = showImages ? "data: https: http:" : "data:";
  const csp = `default-src 'none'; style-src 'unsafe-inline'; font-src data:; img-src ${img}`;
  return (
    `<!doctype html><html><head><meta charset="utf-8">` +
    `<meta http-equiv="Content-Security-Policy" content="${csp}">` +
    `<meta name="referrer" content="no-referrer"><base target="_blank">` +
    // Height stays the content's: mail laid out with height="100%" would
    // otherwise grow with the frame it is measured in.
    `<style>:root{color-scheme:light}html,body{margin:0;background:#fff;color:#1c1c1c;height:auto!important;min-height:0!important}` +
    `body{padding:16px;font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;overflow-wrap:anywhere}` +
    `img{max-width:100%;height:auto}table{max-width:100%}</style></head>` +
    `<body>${html}</body></html>`
  );
}

/** "Ann" from "Ann <ann@example.com>", or the address. */
export function senderName(from: string): string {
  const m = /^\s*"?([^"<]*?)"?\s*<([^>]+)>\s*$/.exec(from);
  if (m) return m[1].trim() || m[2];
  return from.trim() || "(unknown sender)";
}

/** Opens a message in Gmail, signed in as the account. */
export function gmailLink(account: string, id: string): string {
  return `https://mail.google.com/mail/?authuser=${encodeURIComponent(account)}#all/${encodeURIComponent(id)}`;
}

export const newTab: Components["a"] = ({ href, children }) => (
  <a href={href} target="_blank" rel="noreferrer noopener">
    {children}
  </a>
);

function MailFrame({
  html,
  showImages,
}: {
  html: string;
  showImages: boolean;
}) {
  const ref = useRef<HTMLIFrameElement>(null);
  const [height, setHeight] = useState(160);
  const doc = useMemo(() => mailFrameDoc(html, showImages), [html, showImages]);
  useEffect(() => {
    const frame = ref.current;
    if (!frame) return;
    let ro: ResizeObserver | undefined;
    // Same-origin (scripts stay off), so the page can read the height. The
    // body is measured, not the root, whose height is at least the frame's.
    //
    // Mail laid out wider than the frame (a fixed 600px newsletter in a
    // narrow pane) is scaled down to fit, the way mail apps do, rather than
    // cut off at the side.
    const fit = () => {
      const doc = frame.contentDocument;
      const body = doc?.body;
      if (!doc || !body) return;
      body.style.transform = "";
      const avail = frame.clientWidth;
      // The overflow leaves out the body's right padding; add it back so
      // the scaled mail keeps both margins.
      const pad = parseFloat(getComputedStyle(body).paddingRight) || 0;
      const scrolled = doc.documentElement.scrollWidth;
      const wide = scrolled > avail + 1 ? scrolled + pad : scrolled;
      if (avail > 0 && wide > avail + 1) {
        body.style.transformOrigin = "0 0";
        body.style.transform = `scale(${avail / wide})`;
        doc.documentElement.style.overflowX = "hidden";
      } else {
        doc.documentElement.style.overflowX = "";
      }
      // The box is measured after scaling, so the frame is as tall as the
      // mail looks.
      setHeight(Math.max(Math.ceil(body.getBoundingClientRect().height), 60));
    };
    // The frame is as tall as its mail, so it never scrolls vertically, yet
    // a wheel over it lands in the frame's document first and the browser
    // chains it out unreliably: a quick swipe scrolls the page, not the
    // pane. The pane scrolls itself instead.
    const onWheel = (e: WheelEvent) => {
      if (e.ctrlKey || Math.abs(e.deltaY) <= Math.abs(e.deltaX)) return;
      const scroller = frame.closest<HTMLElement>(".scroll");
      if (!scroller) return;
      e.preventDefault();
      const unit =
        e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? scroller.clientHeight : 1;
      scroller.scrollTop += e.deltaY * unit;
    };
    let frameDoc: Document | null = null;
    const onLoad = () => {
      fit();
      frameDoc?.removeEventListener("wheel", onWheel);
      frameDoc = frame.contentDocument;
      frameDoc?.addEventListener("wheel", onWheel, { passive: false });
      const body = frame.contentDocument?.body;
      if (body && typeof ResizeObserver !== "undefined") {
        ro?.disconnect();
        ro = new ResizeObserver(fit);
        ro.observe(body);
        // A narrower pane (the discussion opening or being dragged) refits.
        ro.observe(frame);
      }
    };
    frame.addEventListener("load", onLoad);
    return () => {
      frame.removeEventListener("load", onLoad);
      frameDoc?.removeEventListener("wheel", onWheel);
      ro?.disconnect();
    };
  }, [doc]);
  return (
    <iframe
      ref={ref}
      className="mail-frame"
      title="Email"
      sandbox="allow-same-origin allow-popups allow-popups-to-escape-sandbox"
      srcDoc={doc}
      style={{ height }}
    />
  );
}

function bytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${Math.round(n / 1024)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

function MailBodyView({ body }: { body: MailBody }) {
  const [showImages, setShowImages] = useState(false);
  return (
    <>
      {body.remote_images && !showImages && (
        <div className="mail-images-note">
          <span>
            Remote images are blocked; senders use them to see that and where
            mail was opened.
          </span>
          <button className="ghost" onClick={() => setShowImages(true)}>
            <Icon name="image" size={14} />
            Show images
          </button>
        </div>
      )}
      {body.html ? (
        <MailFrame html={body.html} showImages={showImages} />
      ) : body.text ? (
        <div className="mail-text markdown">
          <Markdown
            remarkPlugins={[remarkGfm]}
            disallowedElements={showImages ? [] : ["img"]}
            components={{ a: newTab }}
          >
            {body.text}
          </Markdown>
        </div>
      ) : (
        <p className="meta">This email has no text.</p>
      )}
      {body.attachments.length > 0 && (
        <div className="mail-attachments small">
          {body.attachments.map((a, i) => (
            <span key={i} className="mail-attachment" title={a.mime_type}>
              <Icon name="file" size={13} />
              {a.filename} · {bytes(a.size)}
            </span>
          ))}
        </div>
      )}
    </>
  );
}

/**
 * An email from a card in the preview pane, with read and star actions,
 * and any more actions the caller adds (the mail app's archive and trash).
 */
export function MailPreview({
  card,
  id,
  onClose,
  actions,
}: {
  card: Card;
  id: string;
  onClose: () => void;
  actions?: ReactNode;
}) {
  const item = card.items.find((i) => i.id === id);
  const [body, setBody] = useState<MailBody | null>(null);
  const [live, setLive] = useState<MailItem | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const conn = card.connection_id;

  const loadState = useCallback(() => {
    api.mailState(conn, [id]).then(
      (s) => setLive(s.messages[id] ?? null),
      () => setLive(null),
    );
  }, [conn, id]);

  useEffect(() => {
    setBody(null);
    setError("");
    let cancelled = false;
    const state = api.mailState(conn, [id]);
    state.then(
      (s) => !cancelled && setLive(s.messages[id] ?? null),
      () => !cancelled && setLive(null),
    );
    api.mailBody(conn, id).then(
      (b) => {
        if (cancelled) return;
        setBody(b);
        // Opening an email reads it, as in Gmail. Only once its body shows,
        // so a failed load leaves it unread.
        state
          .then((s) =>
            s.messages[id]?.unread
              ? api.mailModify(conn, [id], { remove: ["UNREAD"] })
              : null,
          )
          .then(
            (s) => s && !cancelled && setLive(s.messages[id] ?? null),
            () => {},
          );
      },
      (e: unknown) =>
        !cancelled &&
        setError(
          e instanceof ApiError && e.status === 404
            ? "Gmail no longer has this email, or the connection was removed."
            : errorMessage(e),
        ),
    );
    const off = subscribe((e) => {
      if (
        e.type === "gmail.changed" &&
        e.data.connection_id === conn &&
        e.data.ids.includes(id)
      )
        loadState();
    });
    return () => {
      cancelled = true;
      off();
    };
  }, [conn, id, loadState]);

  const change = async (diff: { add?: string[]; remove?: string[] }) => {
    setBusy(true);
    setError("");
    try {
      const s = await api.mailModify(conn, [id], diff);
      setLive(s.messages[id] ?? null);
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const subject = body?.subject || item?.subject || "(no subject)";
  const when = body?.received_at || item?.received_at;
  const known = !!live?.cached;
  return (
    <PreviewPane
      title={subject}
      label={subject}
      onClose={onClose}
      actions={
        <>
          {actions}
          {known && (
            <button
              className="icon-btn preview-action"
              disabled={busy}
              onClick={() =>
                void change(
                  live.unread ? { remove: ["UNREAD"] } : { add: ["UNREAD"] },
                )
              }
              aria-label={live.unread ? "Mark read" : "Mark unread"}
              title={live.unread ? "Mark read" : "Mark unread"}
            >
              <Icon name={live.unread ? "check" : "mail"} size={15} />
            </button>
          )}
          {known && (
            <button
              className={`icon-btn preview-action mail-star${live.starred ? " on" : ""}`}
              disabled={busy}
              onClick={() =>
                void change(
                  live.starred ? { remove: ["STARRED"] } : { add: ["STARRED"] },
                )
              }
              aria-label={live.starred ? "Unstar" : "Star"}
              title={live.starred ? "Unstar" : "Star"}
            >
              <Icon name={live.starred ? "starFilled" : "star"} size={15} />
            </button>
          )}
          <a
            className="icon-btn preview-action"
            href={gmailLink(card.account, id)}
            target="_blank"
            rel="noreferrer noopener"
            aria-label="Open in Gmail"
            title="Open in Gmail"
          >
            <Icon name="external" size={15} />
          </a>
        </>
      }
    >
      <dl className="mail-headers small">
        <dt>From</dt>
        <dd>{body?.from || item?.from}</dd>
        {body?.to && (
          <>
            <dt>To</dt>
            <dd>{body.to}</dd>
          </>
        )}
        {body?.cc && (
          <>
            <dt>Cc</dt>
            <dd>{body.cc}</dd>
          </>
        )}
        {when && (
          <>
            <dt>Date</dt>
            <dd>{new Date(when).toLocaleString()}</dd>
          </>
        )}
        <dt>Account</dt>
        <dd>{card.account}</dd>
      </dl>
      {error && <p className="error small">{error}</p>}
      {body ? (
        <MailBodyView body={body} />
      ) : (
        !error && <p className="meta small">Loading…</p>
      )}
    </PreviewPane>
  );
}

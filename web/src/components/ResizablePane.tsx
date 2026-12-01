import {
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
  type ReactNode,
} from "react";

// A pane docked on the right of the room that the owner can widen by
// dragging its left edge. The width is kept as a share of the room, so it
// follows the window, and remembered in this browser.

/** The chat always keeps at least this much room. */
const CHAT_MIN_PX = 360;

function clampRatio(r: number, total: number, minPx: number): number {
  const lo = total > 0 ? Math.min(minPx / total, 0.5) : 0.15;
  const hi = total > 0 ? Math.max(1 - CHAT_MIN_PX / total, 0.5) : 0.8;
  return Math.min(hi, Math.max(lo, r));
}

/** The saved share, or null to use the pane's default width from CSS. */
export function readRatio(key: string): number | null {
  try {
    const r = Number(localStorage.getItem(key));
    if (r > 0 && r < 1) return r;
  } catch {
    // Fall through to the default.
  }
  return null;
}

function saveRatio(key: string, r: number | null) {
  try {
    if (r === null) localStorage.removeItem(key);
    else localStorage.setItem(key, r.toFixed(4));
  } catch {
    // The width just won't stick.
  }
}

export function useResizablePane({
  storageKey,
  minPx,
  label,
}: {
  storageKey: string;
  /** The narrowest the pane gets. */
  minPx: number;
  /** The handle's accessible name. */
  label: string;
}) {
  const paneRef = useRef<HTMLElement>(null);
  const [ratio, setRatio] = useState(() => readRatio(storageKey));
  const [dragging, setDragging] = useState(false);

  function room(): DOMRect | undefined {
    return paneRef.current?.parentElement?.getBoundingClientRect();
  }

  /** The share the pane takes now, whether saved or the CSS default. */
  function current(): number {
    if (ratio !== null) return ratio;
    const total = room()?.width ?? 0;
    const w = paneRef.current?.getBoundingClientRect().width ?? 0;
    return total > 0 ? w / total : 0.4;
  }

  function ratioAt(clientX: number): number {
    const box = room();
    if (!box || box.width === 0) return current();
    return clampRatio((box.right - clientX) / box.width, box.width, minPx);
  }

  function commit(r: number) {
    setRatio(r);
    saveRatio(storageKey, r);
  }

  function onPointerDown(e: ReactPointerEvent<HTMLDivElement>) {
    if (e.button !== 0) return;
    e.preventDefault();
    e.currentTarget.setPointerCapture(e.pointerId);
    setDragging(true);
  }

  function onPointerMove(e: ReactPointerEvent<HTMLDivElement>) {
    if (dragging) setRatio(ratioAt(e.clientX));
  }

  function onPointerUp(e: ReactPointerEvent<HTMLDivElement>) {
    if (!dragging) return;
    setDragging(false);
    commit(ratioAt(e.clientX));
  }

  function onKeyDown(e: ReactKeyboardEvent<HTMLDivElement>) {
    // The handle sits on the pane's left edge: left widens it.
    const step =
      e.key === "ArrowLeft" ? 0.02 : e.key === "ArrowRight" ? -0.02 : 0;
    if (!step) return;
    e.preventDefault();
    commit(clampRatio(current() + step, room()?.width ?? 0, minPx));
  }

  function reset() {
    setRatio(null);
    saveRatio(storageKey, null);
  }

  const style: CSSProperties | undefined =
    ratio === null
      ? undefined
      : ({ "--pane-width": `${(ratio * 100).toFixed(2)}%` } as CSSProperties);

  const handle: ReactNode = (
    <div
      className="pane-resizer"
      role="separator"
      aria-orientation="vertical"
      aria-label={label}
      aria-valuenow={ratio === null ? undefined : Math.round(ratio * 100)}
      aria-valuemin={0}
      aria-valuemax={100}
      tabIndex={0}
      title="Drag to resize · double-click to reset"
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={onPointerUp}
      onPointerCancel={onPointerUp}
      onDoubleClick={reset}
      onKeyDown={onKeyDown}
    />
  );

  return { paneRef, style, dragging, handle };
}

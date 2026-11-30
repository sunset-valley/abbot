import type { Agent } from "../api";

/** The colors agents can take; an agent without one gets one by its id. */
export const AGENT_COLORS = [
  "#3ec5a8",
  "#f5a03c",
  "#6a6bf5",
  "#9b5cf6",
  "#3b82f6",
  "#f2622a",
  "#d9508a",
];

type Colored = Pick<Agent, "id" | "color">;

export function agentColor(a: Colored): string {
  if (/^#[0-9a-f]{6}$/i.test(a.color ?? "")) return a.color.toLowerCase();
  let h = 0;
  for (const ch of a.id) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  return AGENT_COLORS[h % AGENT_COLORS.length];
}

function channels(hex: string): [number, number, number] {
  const n = parseInt(hex.slice(1), 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function luminance([r, g, b]: [number, number, number]): number {
  const lin = (c: number) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

/** Dark or white text, whichever reads better on the color. */
export function inkOn(hex: string): string {
  return luminance(channels(hex)) > 0.36 ? "#14110a" : "#ffffff";
}

/**
 * The color darkened until white text on it passes 4.5:1, for the owner's
 * bubbles and send button in a DM.
 */
export function bubbleColor(hex: string): string {
  let [r, g, b] = channels(hex);
  for (let i = 0; i < 20 && 1.05 / (luminance([r, g, b]) + 0.05) < 4.5; i++) {
    r *= 0.92;
    g *= 0.92;
    b *= 0.92;
  }
  const h = (c: number) => Math.round(c).toString(16).padStart(2, "0");
  return `#${h(r)}${h(g)}${h(b)}`;
}

export function AgentAvatar({
  agent,
  size = 32,
  online,
  dim,
}: {
  agent: Pick<Agent, "id" | "color" | "name">;
  size?: number;
  /** Draws a presence dot when set. */
  online?: boolean;
  dim?: boolean;
}) {
  const bg = agentColor(agent);
  return (
    <span
      className={`avatar${dim ? " dim" : ""}`}
      style={{
        width: size,
        height: size,
        background: bg,
        color: inkOn(bg),
        fontSize: Math.round(size * 0.42),
      }}
      aria-hidden="true"
    >
      {agent.name.slice(0, 1).toUpperCase()}
      {online !== undefined && (
        <span className={`presence ${online ? "online" : "offline"}`} />
      )}
    </span>
  );
}

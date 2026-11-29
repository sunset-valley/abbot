import { cn } from "./cn";

const hues = [152, 28, 210, 330, 95, 260, 12, 185];

function hueFor(id: string) {
  let hash = 0;
  for (const char of id) hash = (hash * 31 + char.charCodeAt(0)) | 0;
  return hues[Math.abs(hash) % hues.length]!;
}

function initials(name: string) {
  const parts = name.trim().split(/\s+/u).filter(Boolean);
  const letters =
    parts.length > 1
      ? [...parts[0]!].slice(0, 1).join("") +
        [...parts[1]!].slice(0, 1).join("")
      : [...(parts[0] ?? "?")].slice(0, 2).join("");
  return letters.toUpperCase();
}

/** Initials on a stable tint. Agents get a squarer shape than Humans. */
export function Avatar({
  id,
  name,
  kind = "human",
  size = 32,
  className,
}: {
  id: string;
  name: string;
  kind?: "human" | "agent";
  size?: number;
  className?: string;
}) {
  const hue = hueFor(id);
  return (
    <span
      aria-hidden
      className={cn(
        "inline-grid shrink-0 place-items-center font-semibold select-none",
        kind === "agent" ? "rounded-[30%]" : "rounded-full",
        className,
      )}
      style={{
        width: size,
        height: size,
        fontSize: Math.round(size * 0.38),
        background: `oklch(0.9 0.05 ${hue})`,
        color: `oklch(0.38 0.08 ${hue})`,
      }}
    >
      {initials(name)}
    </span>
  );
}

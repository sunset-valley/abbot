import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import {
  api,
  type AgentUsage,
  type TurnRecord,
  type UsageSummary,
  type UsageTotals,
} from "../api";
import { subscribe } from "../events";
import { useData } from "../data";
import { AgentAvatar, agentColor } from "../components/Avatar";
import { shortTime } from "../time";

/** The window the page sums over; 0 is all time. */
const RANGES = [
  { days: 7, label: "7 days" },
  { days: 30, label: "30 days" },
  { days: 90, label: "90 days" },
  { days: 0, label: "All time" },
];
const RANGE_KEY = "usage.range";

/** Token kinds, stacked bottom to top, in the context panel's colors. */
const KINDS: { key: keyof UsageTotals; label: string; color: string }[] = [
  {
    key: "cache_read_tokens",
    label: "From cache",
    color: "var(--tok-cache-read)",
  },
  {
    key: "cache_write_tokens",
    label: "Cached now",
    color: "var(--tok-cache-write)",
  },
  { key: "input_tokens", label: "New input", color: "var(--tok-input)" },
  { key: "output_tokens", label: "Reply", color: "var(--tok-output)" },
  { key: "thinking_tokens", label: "Thinking", color: "var(--tok-thinking)" },
];

export function tokens(n: number) {
  const short = (v: number, unit: string) =>
    `${v.toFixed(1).replace(/\.0$/, "")}${unit}`;
  return n >= 1_000_000
    ? short(n / 1_000_000, "M")
    : n >= 1000
      ? short(n / 1000, "k")
      : String(n);
}

const allTokens = (t: UsageTotals) =>
  KINDS.reduce((n, k) => n + (t[k.key] as number), 0);

export const modelName = (m: string) => m || "Default model";

/** The part after the provider ("openai/gpt-5" → "gpt-5"). */
const shortModel = (m: string) => (m ? m.slice(m.indexOf("/") + 1) : m);

const money = (n: number) =>
  n >= 100
    ? `$${n.toFixed(0)}`
    : n >= 1
      ? `$${n.toFixed(2)}`
      : `$${n.toFixed(3)}`;

const pct = (n: number) =>
  n >= 0.995 ? "100%" : n > 0 && n < 0.01 ? "<1%" : `${Math.round(n * 100)}%`;

function loadRange(): number {
  try {
    const n = Number(localStorage.getItem(RANGE_KEY));
    if (RANGES.some((r) => r.days === n)) return n;
  } catch {
    /* storage unavailable */
  }
  return 30;
}

export function UsagePage() {
  const { agents, rooms } = useData();
  const [days, setDays] = useState(loadRange);
  const [summary, setSummary] = useState<UsageSummary | null>(null);
  const [usage, setUsage] = useState<AgentUsage[]>([]);
  const [turns, setTurns] = useState<TurnRecord[]>([]);

  const load = useCallback(() => {
    api.usageSummary(days || undefined).then(setSummary, () => undefined);
    api.usage(days || undefined).then(setUsage, () => undefined);
    api.turns().then(setTurns, () => undefined);
  }, [days]);
  useEffect(() => {
    load();
    return subscribe((e) => {
      if (e.type === "message.updated" && e.data.author_kind === "agent")
        load();
    });
  }, [load]);

  const pick = (n: number) => {
    setDays(n);
    try {
      localStorage.setItem(RANGE_KEY, String(n));
    } catch {
      /* storage unavailable */
    }
  };

  const agent = (id: string) => agents.find((a) => a.id === id);
  const name = (id: string) => agent(id)?.name ?? "removed agent";
  const room = (id: string) => rooms.find((r) => r.id === id)?.name ?? "";
  const t = summary?.totals;
  const empty = summary != null && t?.turns === 0;

  return (
    <>
      <div className="page-head">
        <div>
          <h1>Usage</h1>
          <p>Turns, tokens and models your agents used.</p>
        </div>
        <div className="seg usage-range" role="tablist">
          {RANGES.map((r) => (
            <button
              key={r.days}
              role="tab"
              aria-selected={days === r.days}
              onClick={() => pick(r.days)}
            >
              {r.label}
            </button>
          ))}
        </div>
      </div>

      {empty && (
        <p className="muted">
          No turns {days ? `in the last ${days} days` : "yet"}.
        </p>
      )}

      {t && !empty && summary && (
        <>
          <div className="usage-stats">
            <Stat
              label="Turns"
              value={t.turns.toLocaleString()}
              sub={
                t.failed > 0
                  ? `${t.failed} failed · ${pct(1 - t.failed / t.turns)} ok`
                  : "none failed"
              }
            />
            <Stat
              label="Tokens"
              value={tokens(allTokens(t))}
              sub={`${tokens(t.output_tokens + t.thinking_tokens)} written`}
            />
            <Stat
              label="Cache hits"
              value={pct(
                t.cache_read_tokens /
                  Math.max(
                    1,
                    t.cache_read_tokens + t.cache_write_tokens + t.input_tokens,
                  ),
              )}
              sub={`${tokens(t.cache_read_tokens)} read from cache`}
            />
            {t.cost > 0 ? (
              <Stat
                label="Cost"
                value={money(t.cost)}
                sub={`${money(t.cost / t.turns)} a turn`}
              />
            ) : (
              <Stat
                label="Models"
                value={String(summary.models.length)}
                sub={
                  summary.models[0]
                    ? `mostly ${shortModel(modelName(summary.models[0].model))}`
                    : ""
                }
              />
            )}
          </div>

          <section className="settings-section">
            <h3>Tokens per day</h3>
            <div className="usage-card">
              <DailyChart summary={summary} days={days} />
            </div>
          </section>

          <section className="settings-section">
            <h3>Models</h3>
            <div className="group">
              {summary.models.map((m) => (
                <ShareRow
                  key={m.model}
                  share={m.turns / t.turns}
                  color="var(--fg-2)"
                  lead={
                    <span className="usage-model-mark">
                      {modelInitial(m.model)}
                    </span>
                  }
                  title={
                    <span className="mono-name">{modelName(m.model)}</span>
                  }
                  titleText={modelName(m.model)}
                  sub={rowSub(m, m.last_at)}
                  meta={meta(m)}
                />
              ))}
            </div>
          </section>

          {usage.length > 0 && (
            <section className="settings-section">
              <h3>Agents</h3>
              <div className="group">
                {[...usage]
                  .sort((a, b) => b.turns - a.turns)
                  .map((u) => {
                    const a = agent(u.agent_id);
                    return (
                      <ShareRow
                        key={u.agent_id}
                        share={u.turns / t.turns}
                        color={a ? agentColor(a) : "var(--fg-3)"}
                        lead={
                          a ? (
                            <AgentAvatar agent={a} size={28} />
                          ) : (
                            <span className="usage-model-mark">?</span>
                          )
                        }
                        title={name(u.agent_id)}
                        titleText={name(u.agent_id)}
                        sub={rowSub(u, u.last_at)}
                        meta={meta(u)}
                      />
                    );
                  })}
              </div>
            </section>
          )}
        </>
      )}

      {turns.length > 0 && (
        <section className="settings-section">
          <h3>Recent activity</h3>
          <div className="group activity-log scroll">
            {turns.map((t) => (
              <div className="group-row" key={t.id} style={{ minHeight: 0 }}>
                <span className="row-text">
                  <span className="small">
                    <strong style={{ fontWeight: 500 }}>
                      {name(t.agent_id)}
                    </strong>{" "}
                    in {room(t.room_id)} · {t.status}
                    {t.model && ` · ${shortModel(t.model)}`}
                    {t.usage?.input_tokens != null &&
                      ` · ${tokens(t.usage.input_tokens)} in · ${tokens(t.usage.output_tokens ?? 0)} out`}
                  </span>
                  {t.tools.length > 0 && (
                    <span className="row-sub trunc">
                      used {t.tools.join(", ")}
                    </span>
                  )}
                </span>
                <span
                  className="meta"
                  title={new Date(t.created_at).toLocaleString()}
                >
                  {shortTime(t.created_at)}
                </span>
              </div>
            ))}
          </div>
        </section>
      )}
    </>
  );
}

function modelInitial(m: string) {
  const s = shortModel(m);
  return (s.match(/[a-z0-9]/i)?.[0] ?? "·").toUpperCase();
}

function rowSub(
  u: { turns: number; failed: number },
  last: string | null,
): string {
  return [
    `${u.turns.toLocaleString()} turn${u.turns === 1 ? "" : "s"}`,
    u.failed > 0 && `${u.failed} failed`,
    last && `last ${shortTime(last)}`,
  ]
    .filter(Boolean)
    .join(" · ");
}

function meta(u: {
  input_tokens: number;
  output_tokens: number;
  cost?: number;
}) {
  return (
    <>
      {tokens(u.input_tokens)} in · {tokens(u.output_tokens)} out
      {u.cost ? (
        <>
          <br />
          {money(u.cost)}
        </>
      ) : null}
    </>
  );
}

function Stat({
  label,
  value,
  sub,
}: {
  label: string;
  value: string;
  sub: string;
}) {
  return (
    <div className="usage-stat">
      <span className="usage-stat-label">{label}</span>
      <span className="usage-stat-value num">{value}</span>
      <span className="usage-stat-sub">{sub}</span>
    </div>
  );
}

/** A list row with its share of all turns drawn as a bar under the text. */
function ShareRow({
  share,
  color,
  lead,
  title,
  titleText,
  sub,
  meta,
}: {
  share: number;
  color: string;
  lead: React.ReactNode;
  title: React.ReactNode;
  titleText: string;
  sub: string;
  meta: React.ReactNode;
}) {
  return (
    <div className="group-row usage-share-row">
      {lead}
      <span className="row-text">
        <span className="row-title trunc" title={titleText}>
          {title}
        </span>
        <span className="usage-share" title={`${pct(share)} of turns`}>
          <span className="usage-share-track">
            <span
              className="usage-share-bar"
              style={{
                width: `${Math.max(share * 100, 1.5)}%`,
                background: color,
              }}
            />
          </span>
          <span className="usage-share-pct num">{pct(share)}</span>
        </span>
        <span className="row-sub">{sub}</span>
      </span>
      <span className="meta num">{meta}</span>
    </div>
  );
}

// ---- Daily chart ----

type Bucket = {
  key: string;
  label: string;
  long: string;
  t: UsageTotals | null;
};

const ZERO: UsageTotals = {
  turns: 0,
  failed: 0,
  input_tokens: 0,
  output_tokens: 0,
  cache_read_tokens: 0,
  cache_write_tokens: 0,
  thinking_tokens: 0,
  cost: 0,
};

function dayKey(d: Date) {
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

function parseDay(key: string) {
  const [y, m, d] = key.split("-").map(Number);
  return new Date(y, m - 1, d);
}

function addTotals(a: UsageTotals, b: UsageTotals): UsageTotals {
  const out = { ...a };
  for (const k of Object.keys(ZERO) as (keyof UsageTotals)[])
    out[k] = a[k] + b[k];
  return out;
}

/** Every day in the window, empty ones too; weeks once it is long. */
function buckets(summary: UsageSummary, days: number): Bucket[] {
  const byDay = new Map(summary.days.map((d) => [d.day, d as UsageTotals]));
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  const start = new Date(today);
  if (days) start.setDate(start.getDate() - (days - 1));
  else if (summary.days[0]) {
    const first = parseDay(summary.days[0].day);
    start.setTime(Math.min(first.getTime(), today.getTime() - 6 * 86_400_000));
  }
  const span = Math.round((today.getTime() - start.getTime()) / 86_400_000) + 1;
  const weekly = span > 120;
  const out: Bucket[] = [];
  const fmt = (d: Date) =>
    d.toLocaleDateString([], { month: "short", day: "numeric" });
  for (const d = new Date(start); d <= today; d.setDate(d.getDate() + 1)) {
    const key = dayKey(d);
    const t = byDay.get(key) ?? null;
    if (weekly && out.length && d.getDay() !== 1) {
      const last = out[out.length - 1];
      if (t) last.t = addTotals(last.t ?? ZERO, t);
      continue;
    }
    out.push({
      key,
      label: fmt(d),
      long: weekly
        ? `Week of ${fmt(d)}`
        : d.toLocaleDateString([], {
            weekday: "short",
            month: "short",
            day: "numeric",
          }),
      t: t ? { ...t } : null,
    });
  }
  return out;
}

/** Round numbers for the y axis: 0 and three steps up to at least max. */
function niceTicks(max: number): number[] {
  if (max <= 0) return [0];
  const raw = max / 3;
  const mag = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * mag).find((s) => s >= raw)!;
  return [0, step, step * 2, step * 3];
}

/** A rectangle with only its top corners rounded. */
function topRounded(x: number, y: number, w: number, h: number, r: number) {
  r = Math.min(r, w / 2, h);
  return `M${x},${y + h}V${y + r}Q${x},${y} ${x + r},${y}H${x + w - r}Q${x + w},${y} ${x + w},${y + r}V${y + h}Z`;
}

function DailyChart({
  summary,
  days,
}: {
  summary: UsageSummary;
  days: number;
}) {
  const wrap = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(640);
  const [hover, setHover] = useState<number | null>(null);
  useLayoutEffect(() => {
    const el = wrap.current;
    if (!el) return;
    setWidth(el.clientWidth);
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const data = buckets(summary, days);
  const ticks = niceTicks(
    Math.max(0, ...data.map((b) => (b.t ? allTokens(b.t) : 0))),
  );
  const top = ticks[ticks.length - 1] || 1;
  const H = 200;
  const pad = { l: 44, r: 4, t: 8, b: 24 };
  const plotW = Math.max(40, width - pad.l - pad.r);
  const plotH = H - pad.t - pad.b;
  const slot = plotW / data.length;
  const barW = Math.max(2, Math.min(28, slot * 0.68));
  const y = (v: number) => pad.t + plotH - (v / top) * plotH;
  const labelEvery = Math.ceil(
    data.length / Math.max(2, Math.floor(plotW / 64)),
  );
  const h = hover != null ? data[hover] : null;

  return (
    <div className="usage-chart" ref={wrap} onMouseLeave={() => setHover(null)}>
      <svg
        width={width}
        height={H}
        role="img"
        aria-label="Tokens per day, by kind"
      >
        {ticks.map((v) => (
          <g key={v}>
            <line
              x1={pad.l}
              x2={width - pad.r}
              y1={y(v)}
              y2={y(v)}
              className={v === 0 ? "usage-axis" : "usage-grid"}
            />
            <text
              x={pad.l - 8}
              y={y(v) + 4}
              textAnchor="end"
              className="usage-tick"
            >
              {tokens(v)}
            </text>
          </g>
        ))}
        {data.map((b, i) => {
          const x = pad.l + i * slot + (slot - barW) / 2;
          let acc = 0;
          const segs = b.t
            ? KINDS.map((k) => ({ k, v: b.t![k.key] as number })).filter(
                (s) => s.v > 0,
              )
            : [];
          return (
            <g key={b.key} opacity={hover == null || hover === i ? 1 : 0.45}>
              {segs.map((s, j) => {
                const y0 = y(acc);
                acc += s.v;
                const y1 = y(acc);
                // A 2px surface gap between stacked segments.
                const hgt = Math.max(0, y0 - y1 - (j > 0 ? 2 : 0));
                if (hgt < 0.5) return null;
                return j === segs.length - 1 ? (
                  <path
                    key={s.k.key}
                    d={topRounded(x, y1, barW, hgt, 4)}
                    fill={s.k.color}
                  />
                ) : (
                  <rect
                    key={s.k.key}
                    x={x}
                    y={y1}
                    width={barW}
                    height={hgt}
                    fill={s.k.color}
                  />
                );
              })}
              {b.t && b.t.turns > 0 && segs.length === 0 && (
                <circle
                  cx={x + barW / 2}
                  cy={y(0) - 3}
                  r={2}
                  fill="var(--fg-3)"
                />
              )}
              {i % labelEvery === 0 && (
                <text
                  x={x + barW / 2}
                  y={H - 6}
                  textAnchor="middle"
                  className="usage-tick"
                >
                  {b.label}
                </text>
              )}
              <rect
                x={pad.l + i * slot}
                y={pad.t}
                width={slot}
                height={plotH}
                fill="transparent"
                onMouseEnter={() => setHover(i)}
                onTouchStart={() => setHover(i)}
              />
            </g>
          );
        })}
      </svg>
      {h && hover != null && (
        <div
          className="usage-tip"
          style={{
            // Beside the bar, flipping to its left near the right edge.
            ...(pad.l + (hover + 1) * slot + 184 <= width
              ? { left: pad.l + (hover + 1) * slot + 4 }
              : { right: width - pad.l - hover * slot + 4 }),
          }}
        >
          <div className="usage-tip-head">{h.long}</div>
          {h.t ? (
            <>
              {[...KINDS].reverse().map((k) =>
                (h.t![k.key] as number) > 0 ? (
                  <div className="usage-tip-row" key={k.key}>
                    <span
                      className="usage-swatch"
                      style={{ background: k.color }}
                    />
                    <span>{k.label}</span>
                    <span className="num">{tokens(h.t![k.key] as number)}</span>
                  </div>
                ) : null,
              )}
              <div className="usage-tip-row usage-tip-foot">
                <span />
                <span>
                  {h.t.turns} turn{h.t.turns === 1 ? "" : "s"}
                </span>
                <span className="num">{tokens(allTokens(h.t))}</span>
              </div>
            </>
          ) : (
            <div className="usage-tip-row usage-tip-foot">
              <span />
              <span>No turns</span>
              <span />
            </div>
          )}
        </div>
      )}
      <div className="usage-legend">
        {KINDS.map((k) => (
          <span key={k.key}>
            <span className="usage-swatch" style={{ background: k.color }} />
            {k.label}
          </span>
        ))}
      </div>
    </div>
  );
}

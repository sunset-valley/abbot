import { useEffect, useMemo, useRef, useState } from "react";
import { api, wikiApi, type SearchResults } from "../api";
import { useData } from "../data";
import { navigate } from "../router";
import { useTodos } from "../todos";
import { plainLine, shortTime } from "../time";
import { AgentAvatar } from "./Avatar";
import { Icon, type IconName } from "./Icon";

interface Item {
  key: string;
  section: string;
  title: React.ReactNode;
  sub?: React.ReactNode;
  icon: React.ReactNode;
  meta?: string;
  run: () => void;
}

/** Marks where q occurs in text. */
function Hl({ text, q }: { text: string; q: string }) {
  const i = q ? text.toLowerCase().indexOf(q.toLowerCase()) : -1;
  if (i < 0) return <>{text}</>;
  return (
    <>
      {text.slice(0, i)}
      <mark>{text.slice(i, i + q.length)}</mark>
      {text.slice(i + q.length)}
    </>
  );
}

function around(body: string, q: string): string {
  const text = plainLine(body);
  const i = text.toLowerCase().indexOf(q.toLowerCase());
  const start = Math.max(0, i - 40);
  return (start > 0 ? "…" : "") + text.slice(start, start + 140);
}

function tile(name: IconName) {
  return (
    <span className="tile">
      <Icon name={name} />
    </span>
  );
}

/** ⌘K: jump to a conversation, or search messages, files and the wiki. */
const mac =
  typeof navigator !== "undefined" &&
  /Mac|iPhone|iPad/.test(navigator.platform);

export function Palette({ onClose }: { onClose: () => void }) {
  const { rooms, agents } = useData();
  const [q, setQ] = useState("");
  const [active, setActive] = useState(0);
  const [results, setResults] = useState<SearchResults | null>(null);
  const [wiki, setWiki] = useState<{ path: string; snippet: string }[]>([]);
  const list = useRef<HTMLUListElement>(null);
  const query = q.trim();

  useEffect(() => {
    if (!query) {
      setResults(null);
      setWiki([]);
      return;
    }
    let cancelled = false;
    const t = window.setTimeout(() => {
      api.search(query).then(
        (r) => !cancelled && setResults(r),
        () => !cancelled && setResults(null),
      );
      wikiApi.search(query).then(
        (r) => !cancelled && setWiki(r),
        () => !cancelled && setWiki([]),
      );
    }, 180);
    return () => {
      cancelled = true;
      window.clearTimeout(t);
    };
  }, [query]);

  const go = (path: string) => () => {
    onClose();
    navigate(path);
  };

  const { todos } = useTodos();
  const items = useMemo(() => {
    const out: Item[] = [];
    const ql = query.toLowerCase();
    const recent = (r: (typeof rooms)[number]) =>
      r.last_message?.created_at ?? r.created_at;
    const sorted = [...rooms].sort((a, b) =>
      recent(b).localeCompare(recent(a)),
    );
    for (const r of sorted) {
      const agent =
        r.kind === "dm" ? agents.find((a) => a.id === r.agent_id) : undefined;
      if (ql && !r.name.toLowerCase().includes(ql)) continue;
      out.push({
        key: `room:${r.id}`,
        section: "Conversations",
        title: <Hl text={r.name} q={query} />,
        sub: r.last_message
          ? plainLine(r.last_message.body)
          : r.kind === "dm"
            ? "Direct message"
            : "Room",
        icon: agent ? (
          <AgentAvatar agent={agent} size={32} />
        ) : (
          tile(r.archived ? "archive" : "hash")
        ),
        meta: r.last_message ? shortTime(r.last_message.created_at) : undefined,
        run: go(`/rooms/${r.id}`),
      });
    }
    // Without a query, list only the most recent conversations.
    if (!ql) out.splice(6);
    // Open to-dos whose title or detail match.
    if (ql) {
      const hits = todos.filter(
        (t) =>
          t.status === "open" &&
          (t.title.toLowerCase().includes(ql) ||
            t.detail.toLowerCase().includes(ql)),
      );
      for (const t of hits.slice(0, 4)) {
        out.push({
          key: `todo:${t.id}`,
          section: "To-dos",
          title: <Hl text={t.title} q={query} />,
          sub: t.detail ? (
            <Hl text={around(t.detail, query)} q={query} />
          ) : undefined,
          icon: tile("circle"),
          meta: shortTime(t.created_at),
          run: go("/todos"),
        });
      }
    }
    for (const w of wiki.slice(0, 4)) {
      out.push({
        key: `wiki:${w.path}`,
        section: "Wiki",
        title: <Hl text={w.path} q={query} />,
        sub: w.snippet,
        icon: tile("book"),
        run: go(`/wiki/${w.path.split("/").map(encodeURIComponent).join("/")}`),
      });
    }
    for (const m of results?.messages.slice(0, 6) ?? []) {
      const agent = agents.find((a) => a.id === m.agent_id);
      out.push({
        key: `msg:${m.id}`,
        section: "Messages",
        title: (
          <>
            {m.author_kind === "owner" ? "You" : m.author_name}{" "}
            <span className="meta">in {m.room_name}</span>
          </>
        ),
        sub: <Hl text={around(m.body, query)} q={query} />,
        icon: agent ? <AgentAvatar agent={agent} size={32} /> : tile("message"),
        meta: shortTime(m.created_at),
        run: go(`/rooms/${m.room_id}?m=${m.seq}`),
      });
    }
    for (const f of results?.files.slice(0, 4) ?? []) {
      out.push({
        key: `file:${f.room_id}:${f.path}`,
        section: "Files",
        title: (
          <span className="mono">
            <Hl text={f.path} q={query} />
          </span>
        ),
        sub: f.room_name,
        icon: tile("file"),
        run: go(`/rooms/${f.room_id}?file=${encodeURIComponent(f.path)}`),
      });
    }
    if (query) {
      out.push({
        key: "all",
        section: "Commands",
        title: `See all results for "${query}"`,
        icon: tile("search"),
        run: go(`/search?q=${encodeURIComponent(query)}`),
      });
    }
    const open = todos.filter((t) => t.status === "open").length;
    out.push(
      {
        key: "todos",
        section: "Commands",
        title: open ? `To-dos (${open} open)` : "To-dos",
        icon: tile("listTodo"),
        run: go("/todos"),
      },
      {
        key: "settings",
        section: "Commands",
        title: "Computers & agents",
        icon: tile("monitor"),
        run: go("/settings"),
      },
      {
        key: "wiki",
        section: "Commands",
        title: "Memory & wiki",
        icon: tile("book"),
        run: go("/wiki"),
      },
    );
    if (query) {
      return out.filter(
        (i) =>
          i.section !== "Commands" ||
          i.key === "all" ||
          String(i.title).toLowerCase().includes(query.toLowerCase()),
      );
    }
    return out;
  }, [rooms, agents, results, wiki, query, todos]);

  useEffect(() => setActive(0), [query]);
  useEffect(() => {
    list.current
      ?.querySelector('[aria-selected="true"]')
      ?.scrollIntoView({ block: "nearest" });
  }, [active]);

  function onKeyDown(e: React.KeyboardEvent) {
    if (e.nativeEvent.isComposing) return;
    if (e.key === "Escape") {
      e.preventDefault();
      onClose();
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const step = e.key === "ArrowDown" ? 1 : -1;
      setActive((i) => (i + step + items.length) % Math.max(items.length, 1));
    } else if (e.key === "Enter") {
      e.preventDefault();
      items[active]?.run();
    }
  }

  let lastSection = "";
  return (
    <div className="palette-scrim" onMouseDown={onClose}>
      <div
        className="palette"
        role="dialog"
        aria-label="Search and commands"
        onMouseDown={(e) => e.stopPropagation()}
      >
        <label className="palette-input">
          <Icon name="search" size={18} />
          <input
            autoFocus
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={onKeyDown}
            placeholder="Search conversations, messages, files and the wiki"
            aria-label="Search"
            role="combobox"
            aria-expanded="true"
            aria-controls="palette-list"
          />
          <kbd>esc</kbd>
        </label>
        <ul
          className="palette-list scroll"
          id="palette-list"
          role="listbox"
          ref={list}
        >
          {items.length === 0 && (
            <li className="palette-empty">Nothing matches.</li>
          )}
          {items.map((it, i) => {
            const head = it.section !== lastSection;
            lastSection = it.section;
            return (
              <li key={it.key} role="presentation">
                {head && <div className="palette-section">{it.section}</div>}
                <div
                  className="palette-item"
                  role="option"
                  aria-selected={i === active}
                  onMouseMove={() => setActive(i)}
                  onClick={it.run}
                >
                  {it.icon}
                  <span className="row-text">
                    <span className="row-title trunc">{it.title}</span>
                    {it.sub && <span className="row-sub trunc">{it.sub}</span>}
                  </span>
                  {it.meta && <span className="meta">{it.meta}</span>}
                </div>
              </li>
            );
          })}
        </ul>
        <div className="palette-foot">
          <span>
            <kbd>↑</kbd>
            <kbd>↓</kbd> move
          </span>
          <span>
            <kbd>↵</kbd> open
          </span>
          <span style={{ flex: 1 }} />
          <span title="Alt+Shift+↑/↓: the next conversation with something new">
            <kbd>{mac ? "⌥" : "Alt"}</kbd>
            <kbd>↑</kbd>
            <kbd>↓</kbd> conversations
          </span>
          <span>
            <kbd>⌘</kbd>
            <kbd>K</kbd>
          </span>
        </div>
      </div>
    </div>
  );
}

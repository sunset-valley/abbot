import { useCallback, useEffect, useState } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import {
  ApiError,
  errorMessage,
  wikiApi,
  type PageAuthor,
  type PagesApi,
  type WikiPage as Page,
  type WikiRevision,
} from "../api";
import { useData } from "../data";
import { subscribe, type ServerEvent } from "../events";
import { navigate } from "../router";
import { alertDialog, confirmDialog, promptDialog } from "../components/Dialog";
import { Icon } from "../components/Icon";

const encodePath = (path: string) =>
  path.split("/").map(encodeURIComponent).join("/");

/** A set of Markdown pages with history: the wiki or one agent's memory. */
export interface PageSpace {
  title: string;
  /** Names the space in "Search …". */
  searchLabel: string;
  api: PagesApi;
  /** The app URL of a page. */
  url: (path: string) => string;
  /** Who writes the pages besides you ("the librarian", an agent's name). */
  writer: string;
  /** Shown when the space has no pages yet. */
  empty: string;
  /** Whether a server event may have changed these pages. */
  changed: (e: ServerEvent) => boolean;
}

export const wikiSpace: PageSpace = {
  title: "Wiki",
  searchLabel: "the wiki",
  api: wikiApi,
  url: (path) => "/wiki/" + encodePath(path),
  writer: "the librarian",
  empty:
    "The wiki is empty. Pick a librarian agent in Settings and talk in a room; once the room is quiet for a while, the librarian writes what is worth remembering here.",
  changed: (e) => e.type === "wiki.changed",
};

export function authorLabel(author: PageAuthor, writer: string): string {
  return author === "owner" ? "you" : writer;
}

/** Resolves a link in a page against the page's folder. */
export function resolveWikiLink(from: string, href: string): string | null {
  if (/^[a-z][a-z0-9+.-]*:/i.test(href) || href.startsWith("#")) return null;
  const parts = href.startsWith("/") ? [] : from.split("/").slice(0, -1);
  for (const seg of href.split("#")[0].split("/")) {
    if (seg === "" || seg === ".") continue;
    if (seg === "..") parts.pop();
    else parts.push(decodeURIComponent(seg));
  }
  return parts.join("/") || null;
}

export function WikiPage({ path }: { path: string }) {
  return <Pages path={path} space={wikiSpace} />;
}

export function Pages({ path, space }: { path: string; space: PageSpace }) {
  const [pages, setPages] = useState<Page[]>([]);
  const [query, setQuery] = useState("");
  const [hits, setHits] = useState<{ path: string; snippet: string }[] | null>(
    null,
  );
  const current = path || "index.md";

  const loadPages = useCallback(() => {
    space.api.pages().then(setPages, () => undefined);
  }, [space]);

  useEffect(() => {
    loadPages();
    return subscribe((e) => {
      if (e.type === "ready" || space.changed(e)) loadPages();
    });
  }, [loadPages, space]);

  useEffect(() => {
    const q = query.trim();
    if (!q) {
      setHits(null);
      return;
    }
    const t = window.setTimeout(() => {
      space.api.search(q).then(setHits, () => setHits([]));
    }, 200);
    return () => window.clearTimeout(t);
  }, [query, space]);

  async function newPage() {
    const p = (
      await promptDialog("New page path", "notes/new-page.md")
    )?.trim();
    if (!p) return;
    try {
      await space.api.save(
        p,
        `# ${p.replace(/^.*\//, "").replace(/\.md$/, "")}\n`,
      );
      loadPages();
      navigate(space.url(p));
    } catch (err) {
      await alertDialog(errorMessage(err));
    }
  }

  return (
    <div className="wiki">
      <aside className="wiki-nav">
        <div className="section-head" style={{ padding: "0 2px 0 6px" }}>
          <h2 style={{ fontSize: 15 }}>{space.title}</h2>
          <button
            className="icon-btn"
            onClick={() => void newPage()}
            aria-label="New page"
            title="New page"
          >
            <Icon name="plus" />
          </button>
        </div>
        <label className="search-box">
          <Icon name="search" size={15} />
          <input
            type="search"
            placeholder={`Search ${pages.length} pages`}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            aria-label={`Search ${space.searchLabel}`}
          />
        </label>
        {hits ? (
          <ul className="wiki-list scroll">
            {hits.length === 0 && <li className="muted small">No matches.</li>}
            {hits.map((h) => (
              <li key={h.path}>
                <a
                  href={space.url(h.path)}
                  onClick={(e) => {
                    e.preventDefault();
                    navigate(space.url(h.path));
                  }}
                >
                  {h.path}
                </a>
                <span className="snippet">{h.snippet}</span>
              </li>
            ))}
          </ul>
        ) : (
          <ul className="wiki-list scroll">
            {pages.length === 0 && <li className="muted small">Empty.</li>}
            {[...pages]
              .sort((x, y) => x.path.localeCompare(y.path))
              .map((p, i, all) => {
                const folder = p.path.includes("/")
                  ? p.path.replace(/\/[^/]*$/, "")
                  : "";
                const prev = all[i - 1]?.path ?? "";
                const prevFolder = prev.includes("/")
                  ? prev.replace(/\/[^/]*$/, "")
                  : "";
                return (
                  <li key={p.path}>
                    {folder && (i === 0 || folder !== prevFolder) && (
                      <div className="folder">{folder}</div>
                    )}
                    <a
                      href={space.url(p.path)}
                      className={p.path === current ? "active" : ""}
                      onClick={(e) => {
                        e.preventDefault();
                        navigate(space.url(p.path));
                      }}
                    >
                      {p.path.replace(/^.*\//, "").replace(/\.md$/, "")}
                    </a>
                  </li>
                );
              })}
          </ul>
        )}
      </aside>
      <PageView
        key={current}
        path={current}
        space={space}
        onChanged={loadPages}
      />
    </div>
  );
}

function PageView({
  path,
  space,
  onChanged,
}: {
  path: string;
  space: PageSpace;
  onChanged: () => void;
}) {
  const api = space.api;
  const { rooms } = useData();
  const [page, setPage] = useState<WikiRevision | null>(null);
  const [missing, setMissing] = useState(false);
  const [error, setError] = useState("");
  const [editing, setEditing] = useState<string | null>(null);
  const [history, setHistory] = useState<WikiRevision[] | null>(null);
  const [viewing, setViewing] = useState<WikiRevision | null>(null);

  const load = useCallback(async () => {
    try {
      setPage(await api.page(path));
      setMissing(false);
    } catch (err) {
      if (err instanceof ApiError && err.status === 404) setMissing(true);
      else setError(errorMessage(err));
    }
  }, [path, api]);

  useEffect(() => {
    void load();
    return subscribe((e) => {
      if (space.changed(e)) void load();
    });
  }, [load, space]);

  async function save() {
    if (editing === null) return;
    try {
      setPage(await api.save(path, editing));
      setEditing(null);
      setHistory(null);
      onChanged();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  async function remove() {
    if (
      !(await confirmDialog(`Delete ${path}? Its history is kept.`, {
        danger: true,
      }))
    )
      return;
    try {
      await api.remove(path);
      onChanged();
      navigate(space.url(""));
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  async function showHistory() {
    try {
      setHistory(await api.history(path));
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  async function revert(id: number) {
    try {
      setPage(await api.revert(id));
      setViewing(null);
      setHistory(await api.history(path));
      onChanged();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  const roomName = (id: string) => {
    const r = rooms.find((x) => x.id === id);
    if (!r) return "a deleted room";
    return r.kind === "dm" ? `DM with ${r.name}` : r.name;
  };
  const shown = viewing ?? page;

  if (missing && editing === null) {
    return (
      <section className="wiki-page scroll">
        <h2 style={{ marginBottom: 12 }}>{path}</h2>
        <p className="muted">
          {path === "index.md" ? space.empty : "This page does not exist."}
        </p>
        <button onClick={() => setEditing(`# ${path}\n`)}>Create it</button>
      </section>
    );
  }

  return (
    <section className="wiki-page scroll">
      <div className="meta" style={{ marginBottom: 4 }}>
        {path.split("/").slice(0, -1).join(" / ") || "wiki"}
      </div>
      <header className="wiki-head">
        <h2 title={path}>{path.replace(/^.*\//, "").replace(/\.md$/, "")}</h2>
        <div className="actions">
          {editing === null ? (
            <>
              <button
                className="small"
                onClick={() => setEditing(page?.body ?? "")}
              >
                <Icon name="pencil" size={14} />
                Edit
              </button>
              <button
                className="ghost small"
                onClick={() =>
                  history ? setHistory(null) : void showHistory()
                }
              >
                {history ? "Hide history" : "History"}
              </button>
              <button
                className="icon-btn danger"
                onClick={() => void remove()}
                aria-label="Delete page"
                title="Delete page"
              >
                <Icon name="trash" />
              </button>
            </>
          ) : (
            <>
              <button className="primary" onClick={() => void save()}>
                Save
              </button>
              <button className="ghost" onClick={() => setEditing(null)}>
                Cancel
              </button>
            </>
          )}
        </div>
      </header>
      {page && editing === null && (
        <p className="meta" style={{ margin: "0 auto 24px", fontSize: 13 }}>
          {page.author === "owner"
            ? "Edited by you"
            : `Written by ${space.writer}`}{" "}
          · {new Date(page.created_at).toLocaleString()}
          {page.sources.map((s) => (
            <span key={`${s.room_id}${s.from_seq}`}>
              {" "}
              · from{" "}
              {rooms.some((r) => r.id === s.room_id) ? (
                <a
                  href={`/rooms/${s.room_id}`}
                  onClick={(e) => {
                    e.preventDefault();
                    navigate(`/rooms/${s.room_id}`);
                  }}
                >
                  {roomName(s.room_id)}
                </a>
              ) : (
                roomName(s.room_id)
              )}{" "}
              #{s.from_seq}–{s.to_seq}
            </span>
          ))}
        </p>
      )}
      {error && <p className="error small">{error}</p>}
      {viewing && (
        <p className="notice small">
          Viewing revision {viewing.id} from{" "}
          {new Date(viewing.created_at).toLocaleString()}.{" "}
          <button
            className="link small"
            onClick={() => void revert(viewing.id)}
          >
            Restore this version
          </button>{" "}
          <button className="link small" onClick={() => setViewing(null)}>
            Back to current
          </button>
        </p>
      )}
      {editing !== null ? (
        <textarea
          className="wiki-editor"
          value={editing}
          onChange={(e) => setEditing(e.target.value)}
          aria-label="Page text"
        />
      ) : (
        shown && (
          <div className="markdown">
            {shown.deleted ? (
              <p className="muted">(This revision deleted the page.)</p>
            ) : (
              <Markdown
                remarkPlugins={[remarkGfm]}
                components={{
                  a: ({ href, children }) => {
                    const target = href ? resolveWikiLink(path, href) : null;
                    if (!target)
                      return (
                        <a href={href} target="_blank" rel="noreferrer">
                          {children}
                        </a>
                      );
                    return (
                      <a
                        href={space.url(target)}
                        onClick={(e) => {
                          e.preventDefault();
                          setViewing(null);
                          navigate(space.url(target));
                        }}
                      >
                        {children}
                      </a>
                    );
                  },
                }}
              >
                {shown.body ?? ""}
              </Markdown>
            )}
          </div>
        )
      )}
      {history && editing === null && (
        <section className="wiki-history">
          <h3>History</h3>
          <ul>
            {history.map((r) => (
              <li key={r.id}>
                <button
                  className="link small"
                  onClick={() => {
                    api
                      .revision(r.id)
                      .then(setViewing, (err: unknown) =>
                        setError(errorMessage(err)),
                      );
                  }}
                >
                  #{r.id}
                </button>{" "}
                <span className="small">
                  {new Date(r.created_at).toLocaleString()} ·{" "}
                  {authorLabel(r.author, space.writer)}
                  {r.deleted && " · deleted"}
                  {r.note && ` · ${r.note}`}
                  {r.sources.map((s) => (
                    <span key={s.room_id}>
                      {" "}
                      · {roomName(s.room_id)} #{s.from_seq}–{s.to_seq}
                    </span>
                  ))}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}
    </section>
  );
}

import { useCallback, useEffect, useRef, useState } from "react";
import {
  api,
  errorMessage,
  type App,
  type RssApp,
  type RssEntry,
  type RssFeed,
} from "../api";
import { confirmDialog } from "../components/Dialog";
import { AgentAvatar } from "../components/Avatar";
import { Icon, type IconName } from "../components/Icon";
import { useData } from "../data";
import { subscribe } from "../events";
import { clock, shortTime } from "../time";

/** How each app is shown; unknown apps get a plain grid icon. */
const APP_ICONS: Record<string, IconName> = { rss: "rss" };

const SLUG = /^[a-z0-9-]+$/;

/** "Mon 18:02", or "18:02" today. */
function when(iso: string): string {
  const today = new Date(iso).toDateString() === new Date().toDateString();
  return today ? clock(iso) : `${shortTime(iso)} ${clock(iso)}`;
}

/** Shows "Copied" on one button for a moment after copying. */
function useCopy() {
  const [copied, setCopied] = useState("");
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  const copy = useCallback(async (key: string, text: string) => {
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      return false;
    }
    setCopied(key);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => setCopied(""), 1500);
    return true;
  }, []);
  return { copied, copy };
}

/** Small built-in apps, each turned on by giving agents its tools. */
export function AppsPage() {
  const [apps, setApps] = useState<App[] | null>(null);
  const [error, setError] = useState("");
  // Bumped on every change event so each part refetches what it shows.
  const [tick, setTick] = useState(0);

  const load = useCallback(async () => {
    try {
      setApps((await api.apps()).apps ?? []);
      setError("");
    } catch (err) {
      setError(errorMessage(err));
    }
  }, []);

  useEffect(() => {
    void load();
    return subscribe((e) => {
      if (e.type === "apps.changed" || e.type === "ready") {
        void load();
        setTick((t) => t + 1);
      }
    });
  }, [load]);

  return (
    <>
      <div className="page-head">
        <div>
          <h1>Apps</h1>
          <p>
            Small built-in apps. Turn one on by letting agents use its tools; an
            app with no agents does nothing.
          </p>
        </div>
      </div>
      {error && <p className="error small">{error}</p>}
      {apps && apps.length === 0 && (
        <div className="routine-empty">
          <span className="routine-glyph" aria-hidden>
            <Icon name="apps" size={18} />
          </span>
          <p>
            <strong>No apps available</strong>
            <span>This server offers no built-in apps yet.</span>
          </p>
        </div>
      )}
      {apps?.map((a) => (
        <AppCard key={a.id} app={a} tick={tick} onChange={load} />
      ))}
    </>
  );
}

function AppCard({
  app,
  tick,
  onChange,
}: {
  app: App;
  tick: number;
  onChange: () => Promise<void>;
}) {
  const { agents } = useData();
  const people = agents.filter((a) => !a.system);
  const [error, setError] = useState("");
  // One save at a time: each sends the whole list, built from the last one.
  const [saving, setSaving] = useState(false);
  const allowed = app.agents ?? [];
  const on = allowed.length > 0;

  async function setAllowed(agentId: string, allow: boolean) {
    // Keep grants for agents not listed here, such as system agents.
    const ids = allowed.filter((id) => id !== agentId);
    if (allow) ids.push(agentId);
    setError("");
    setSaving(true);
    try {
      await api.setAppAgents(app.id, ids);
      await onChange();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setSaving(false);
    }
  }

  return (
    <section className="settings-section app-card" aria-label={app.name}>
      <div className="computer-head">
        <span className="routine-glyph" aria-hidden>
          <Icon name={APP_ICONS[app.id] ?? "apps"} size={15} />
        </span>
        <h2>{app.name}</h2>
        <span className={`badge${on ? " on" : ""}`}>
          {on
            ? `On · ${allowed.length} agent${allowed.length === 1 ? "" : "s"}`
            : "Off"}
        </span>
      </div>
      {app.description && <p className="small muted">{app.description}</p>}

      <h3>Agent access</h3>
      <div className="group">
        {people.length === 0 && (
          <div className="group-row">
            <span className="row-text muted">No agents yet.</span>
          </div>
        )}
        {people.map((a) => (
          <label className="group-row" key={a.id}>
            <AgentAvatar agent={a} size={24} />
            <span className="row-text">
              <span className="row-title">{a.name}</span>
            </span>
            <input
              type="checkbox"
              checked={allowed.includes(a.id)}
              disabled={saving}
              onChange={(e) => void setAllowed(a.id, e.target.checked)}
              aria-label={`Let ${a.name} use ${app.name}`}
            />
          </label>
        ))}
      </div>
      {error && <p className="error small">{error}</p>}

      {app.id === "rss" && <RssSection tick={tick} />}
    </section>
  );
}

function RssSection({ tick }: { tick: number }) {
  const { agents } = useData();
  const [data, setData] = useState<RssApp | null>(null);
  const [error, setError] = useState("");
  const [showToken, setShowToken] = useState(false);
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState<string | null>(null);
  const [open, setOpen] = useState<string | null>(null);
  const { copied, copy } = useCopy();

  const load = useCallback(async () => {
    try {
      setData(await api.rss());
      setError("");
    } catch (err) {
      setError(errorMessage(err));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load, tick]);

  async function act(f: () => Promise<unknown>) {
    setError("");
    try {
      await f();
      await load();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  async function regenerate() {
    if (
      !(await confirmDialog(
        "Regenerate the RSS token? Every feed URL changes and the old ones stop working at once: update each subscription in FreshRSS with its new URL.",
        { danger: true },
      ))
    )
      return;
    await act(() => api.regenerateRssToken());
  }

  async function remove(f: RssFeed) {
    if (
      !(await confirmDialog(
        `Delete the feed "${f.title}"? Its ${f.entries} ${f.entries === 1 ? "entry is" : "entries are"} deleted too, and readers subscribed to it get nothing more.`,
        { danger: true },
      ))
    )
      return;
    if (open === f.id) setOpen(null);
    await act(() => api.deleteRssFeed(f.id));
  }

  async function onCopy(key: string, text: string) {
    if (!(await copy(key, text)))
      setError("Couldn't copy: the browser refused the clipboard.");
  }

  const feeds = data?.feeds ?? [];
  const agentName = (id: string) =>
    id ? (agents.find((a) => a.id === id)?.name ?? "a deleted agent") : "";

  return (
    <>
      <h3>Token</h3>
      <div className="group">
        <div className="group-row wrap">
          <span className="row-text">
            <span className="row-title">Feed token</span>
            <span className="row-sub mono trunc">
              {data
                ? showToken
                  ? data.token
                  : "•".repeat(Math.min(24, data.token.length || 24))
                : "…"}
            </span>
          </span>
          <span className="app-actions">
            <button
              className="ghost small"
              onClick={() => setShowToken((v) => !v)}
              disabled={!data}
              aria-pressed={showToken}
            >
              <Icon name={showToken ? "eyeOff" : "eye"} size={14} />
              {showToken ? "Hide" : "Show"}
            </button>
            <button
              className="ghost small"
              onClick={() => data && void onCopy("token", data.token)}
              disabled={!data}
            >
              <Icon name={copied === "token" ? "check" : "copy"} size={14} />
              {copied === "token" ? "Copied" : "Copy"}
            </button>
            <button
              className="ghost small danger"
              onClick={() => void regenerate()}
              disabled={!data}
            >
              <Icon name="refresh" size={14} />
              Regenerate
            </button>
          </span>
        </div>
      </div>

      <div className="section-head">
        <h3>Feeds</h3>
        {!creating && (
          <button
            className="small"
            onClick={() => {
              setCreating(true);
              setEditing(null);
            }}
          >
            <Icon name="plus" size={14} />
            New feed
          </button>
        )}
      </div>
      {creating && (
        <FeedForm
          onCancel={() => setCreating(false)}
          onSave={async (f) => {
            await api.createRssFeed(f);
            setCreating(false);
            await load();
          }}
        />
      )}
      {data && feeds.length === 0 && !creating && (
        <div className="routine-empty">
          <span className="routine-glyph" aria-hidden>
            <Icon name="rss" size={18} />
          </span>
          <p>
            <strong>No feeds yet</strong>
            <span>
              Create one here; agents with access publish entries to it by its
              slug.
            </span>
          </p>
        </div>
      )}
      {feeds.length > 0 && (
        <ul className="group feed-list">
          {feeds.map((f) => {
            const isOpen = open === f.id;
            return (
              <li key={f.id} className={`feed${isOpen ? " open" : ""}`}>
                {editing === f.id ? (
                  <FeedForm
                    feed={f}
                    onCancel={() => setEditing(null)}
                    onSave={async (v) => {
                      await api.updateRssFeed(f.id, {
                        title: v.title,
                        description: v.description,
                      });
                      setEditing(null);
                      await load();
                    }}
                  />
                ) : (
                  <div className="group-row wrap">
                    <button
                      className="feed-head"
                      onClick={() => setOpen(isOpen ? null : f.id)}
                      aria-expanded={isOpen}
                      aria-controls={`feed-${f.id}`}
                    >
                      <Icon
                        name="chevronRight"
                        size={14}
                        className="feed-chevron"
                      />
                      <span className="row-text">
                        <span className="row-title trunc">{f.title}</span>
                        <span className="row-sub trunc">
                          <span className="mono">{f.slug}</span>
                          {" · "}
                          {f.entries} {f.entries === 1 ? "entry" : "entries"}
                          {" · "}
                          {f.last_published_at
                            ? `last ${when(f.last_published_at)}`
                            : "nothing published"}
                        </span>
                      </span>
                    </button>
                    <span className="app-actions">
                      <button
                        className="ghost small"
                        onClick={() => void onCopy(f.id, f.url)}
                        title="Copy the private feed URL for FreshRSS"
                      >
                        <Icon
                          name={copied === f.id ? "check" : "copy"}
                          size={14}
                        />
                        {copied === f.id ? "Copied" : "Copy URL"}
                      </button>
                      <button
                        className="icon-btn"
                        onClick={() => {
                          setEditing(f.id);
                          setCreating(false);
                        }}
                        aria-label={`Edit ${f.title}`}
                        title="Edit"
                      >
                        <Icon name="pencil" size={14} />
                      </button>
                      <button
                        className="icon-btn danger"
                        onClick={() => void remove(f)}
                        aria-label={`Delete ${f.title}`}
                        title="Delete"
                      >
                        <Icon name="trash" size={14} />
                      </button>
                    </span>
                  </div>
                )}
                {isOpen && editing !== f.id && (
                  <div className="group-extra" id={`feed-${f.id}`}>
                    {f.description && (
                      <p className="row-sub feed-desc">{f.description}</p>
                    )}
                    <FeedEntries
                      feedId={f.id}
                      tick={tick}
                      agentName={agentName}
                      onDeleted={load}
                    />
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {error && <p className="error small">{error}</p>}
      <p className="small muted">
        Add the feed URL in FreshRSS → Subscriptions → Add a feed. Keep it
        private: anyone with the URL can read the feed.
      </p>
    </>
  );
}

function FeedForm({
  feed,
  onSave,
  onCancel,
}: {
  /** The feed being edited; its slug cannot change. */
  feed?: RssFeed;
  onSave: (f: {
    slug: string;
    title: string;
    description: string;
  }) => Promise<void>;
  onCancel: () => void;
}) {
  const [slug, setSlug] = useState(feed?.slug ?? "");
  const [title, setTitle] = useState(feed?.title ?? "");
  const [description, setDescription] = useState(feed?.description ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const slugOk = SLUG.test(slug);
  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!feed && !slugOk) {
      setError("Use lowercase letters, digits and hyphens for the slug.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      await onSave({
        slug: slug.trim(),
        title: title.trim(),
        description: description.trim(),
      });
    } catch (err) {
      setError(errorMessage(err));
      setBusy(false);
    }
  }

  return (
    <form
      className={`routine-form${feed ? " feed-edit" : ""}`}
      onSubmit={(e) => void submit(e)}
      aria-label={feed ? `Edit ${feed.title}` : "New feed"}
    >
      <div className="field-row">
        <label className="field">
          Slug
          <input
            value={slug}
            onChange={(e) => {
              setSlug(e.target.value.toLowerCase());
              setError("");
            }}
            placeholder="daily-digest"
            disabled={!!feed}
            required
            autoFocus={!feed}
            spellCheck={false}
            autoCapitalize="off"
          />
        </label>
        <label className="field">
          Title
          <input
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            placeholder="Daily digest"
            required
            autoFocus={!!feed}
          />
        </label>
      </div>
      <label className="field">
        Description
        <input
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          placeholder="Optional; readers show it under the title"
        />
      </label>
      {!feed && (
        <p className="small muted" style={{ margin: 0 }}>
          The slug is in the feed&rsquo;s URL and is how agents name the feed;
          it can&rsquo;t be changed later.
        </p>
      )}
      {error && <p className="error small">{error}</p>}
      <div className="actions">
        <button type="button" className="ghost" onClick={onCancel}>
          Cancel
        </button>
        <button
          type="submit"
          className="primary"
          disabled={busy || !title.trim() || (!feed && !slug)}
        >
          {busy ? "Saving…" : feed ? "Save" : "Create feed"}
        </button>
      </div>
    </form>
  );
}

/** Only web links open; an agent could write anything in an entry's URL. */
function safeUrl(url: string): string | undefined {
  try {
    const u = new URL(url);
    return u.protocol === "http:" || u.protocol === "https:" ? url : undefined;
  } catch {
    return undefined;
  }
}

function FeedEntries({
  feedId,
  tick,
  agentName,
  onDeleted,
}: {
  feedId: string;
  tick: number;
  agentName: (id: string) => string;
  onDeleted: () => Promise<void>;
}) {
  const [entries, setEntries] = useState<RssEntry[] | null>(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      setEntries((await api.rssEntries(feedId)).entries ?? []);
      setError("");
    } catch (err) {
      setError(errorMessage(err));
    }
  }, [feedId]);

  useEffect(() => {
    void load();
  }, [load, tick]);

  async function remove(e: RssEntry) {
    if (
      !(await confirmDialog(
        `Delete "${e.title}" from the feed? Readers that already fetched it keep their copy.`,
        { danger: true },
      ))
    )
      return;
    try {
      await api.deleteRssEntry(e.id);
      await Promise.all([load(), onDeleted()]);
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  const note = error && <p className="error small">{error}</p>;
  if (!entries) return note || <p className="row-sub">Loading…</p>;
  if (entries.length === 0)
    return (
      <>
        {note}
        <p className="row-sub">
          No entries yet. Agents with access publish here.
        </p>
      </>
    );
  return (
    <>
      {note}
      <ul className="rss-entries">
        {entries.map((e) => {
          const href = safeUrl(e.url);
          const by = agentName(e.agent_id);
          return (
            <li key={e.id} className="rss-entry">
              <div className="rss-entry-head">
                <span className="row-text">
                  {href ? (
                    <a
                      className="row-title"
                      href={href}
                      target="_blank"
                      rel="noopener noreferrer"
                    >
                      {e.title || e.url}
                    </a>
                  ) : (
                    <span className="row-title">{e.title || "(untitled)"}</span>
                  )}
                  <span className="row-sub">
                    <time dateTime={e.published_at}>
                      {when(e.published_at)}
                    </time>
                    {` · revision ${e.revision}`}
                    {by && ` · by ${by}`}
                  </span>
                </span>
                <button
                  className="icon-btn danger"
                  onClick={() => void remove(e)}
                  aria-label={`Delete ${e.title || "entry"}`}
                  title="Delete"
                >
                  <Icon name="trash" size={14} />
                </button>
              </div>
              {e.summary.trim() && (
                <details className="rss-summary">
                  <summary>Summary</summary>
                  <p>{e.summary}</p>
                </details>
              )}
            </li>
          );
        })}
      </ul>
    </>
  );
}

import { useCallback, useEffect, useRef, useState } from "react";
import {
  api,
  errorMessage,
  type App,
  type Connection,
  type ConnectionAccess,
  type MailAccount,
  type RssApp,
  type RssEntry,
  type RssFeed,
} from "../api";
import { confirmDialog } from "../components/Dialog";
import { AgentAvatar } from "../components/Avatar";
import { Icon, type IconName } from "../components/Icon";
import { useData } from "../data";
import { subscribe } from "../events";
import { navigate } from "../router";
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

/** The mail app: not an app_agents app, its access is the Gmail grants. */
const MAIL = "mail";

type Tab = {
  id: string;
  name: string;
  icon: IconName;
  description: string;
};

/**
 * Small built-in apps, one at a time: a switcher of every app with its state,
 * then the open app's settings. /apps/<id> opens one; /apps the first.
 */
export function AppsPage({ app: wanted = "" }: { app?: string }) {
  const [apps, setApps] = useState<App[] | null>(null);
  const [conns, setConns] = useState<Connection[] | null>(null);
  const [mailAgent, setMailAgent] = useState<string | null>(null);
  const [error, setError] = useState("");
  // Bumped on every change event so each part refetches what it shows.
  const [tick, setTick] = useState(0);

  const load = useCallback(async () => {
    try {
      const [a, c, m] = await Promise.all([
        api.apps(),
        api.connections(),
        api.mailApp(),
      ]);
      setApps(a.apps ?? []);
      setConns(c.connections.filter((x) => x.kind === "gmail"));
      setMailAgent(m.agent_id);
      setError("");
    } catch (err) {
      setError(errorMessage(err));
    }
  }, []);

  useEffect(() => {
    void load();
    return subscribe((e) => {
      if (
        e.type === "apps.changed" ||
        e.type === "mail.polled" ||
        e.type === "ready"
      ) {
        void load();
        setTick((t) => t + 1);
      }
    });
  }, [load]);

  const tabs: Tab[] = apps
    ? [
        ...apps.map((a) => ({
          id: a.id,
          name: a.name,
          icon: APP_ICONS[a.id] ?? ("apps" as IconName),
          description: a.description,
        })),
        {
          id: MAIL,
          name: "Email",
          icon: "mail" as IconName,
          description:
            "Your Gmail inboxes in one place, checked every five minutes. Open any email and discuss it with the mail agent beside it.",
        },
      ]
    : [];
  const open = tabs.find((t) => t.id === wanted) ?? tabs[0];

  function status(t: Tab): { on: boolean; text: string } {
    if (t.id === MAIL) {
      const n = conns?.length ?? 0;
      if (!n) return { on: false, text: "No account" };
      if (!mailAgent) return { on: false, text: "No mail agent" };
      const reach =
        conns?.filter((c) => c.agents.some((g) => g.agent_id === mailAgent))
          .length ?? 0;
      return reach
        ? { on: true, text: `On · ${reach} account${reach === 1 ? "" : "s"}` }
        : { on: false, text: "No account access" };
    }
    const n = apps?.find((a) => a.id === t.id)?.agents?.length ?? 0;
    return n
      ? { on: true, text: `On · ${n} agent${n === 1 ? "" : "s"}` }
      : { on: false, text: "Off" };
  }

  return (
    <>
      <div className="page-head">
        <div>
          <h1>Apps</h1>
          <p>
            Small built-in apps your agents work in. Each one does nothing until
            an agent has access to it.
          </p>
        </div>
      </div>
      {error && <p className="error small">{error}</p>}
      {tabs.length > 0 && (
        <nav className="app-tabs" aria-label="Apps">
          {tabs.map((t) => {
            const st = status(t);
            const active = t.id === open?.id;
            return (
              <a
                key={t.id}
                href={`/apps/${t.id}`}
                className={`app-tab${active ? " active" : ""}`}
                aria-current={active ? "page" : undefined}
                onClick={(e) => {
                  e.preventDefault();
                  navigate(`/apps/${t.id}`, { replace: true });
                }}
              >
                <span className="routine-glyph" aria-hidden>
                  <Icon name={t.icon} size={15} />
                </span>
                <span className="row-text">
                  <span className="row-title">{t.name}</span>
                  <span className={`app-tab-state${st.on ? " on" : ""}`}>
                    {st.text}
                  </span>
                </span>
              </a>
            );
          })}
        </nav>
      )}
      {open?.id === MAIL && (
        <MailApp
          tab={open}
          conns={conns ?? []}
          agentId={mailAgent}
          onChange={load}
          badge={status(open)}
        />
      )}
      {open && open.id !== MAIL && apps && (
        <AppCard
          app={apps.find((a) => a.id === open.id)!}
          tick={tick}
          onChange={load}
        />
      )}
    </>
  );
}

function AppHead({
  icon,
  name,
  badge,
  description,
  action,
}: {
  icon: IconName;
  name: string;
  badge: { on: boolean; text: string };
  description: string;
  action?: React.ReactNode;
}) {
  return (
    <>
      <div className="computer-head">
        <span className="routine-glyph" aria-hidden>
          <Icon name={icon} size={15} />
        </span>
        <h2>{name}</h2>
        <span className={`badge${badge.on ? " on" : ""}`}>{badge.text}</span>
        <span className="spacer" />
        {action}
      </div>
      {description && <p className="small muted">{description}</p>}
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
      <AppHead
        icon={APP_ICONS[app.id] ?? "apps"}
        name={app.name}
        badge={{
          on,
          text: on
            ? `On · ${allowed.length} agent${allowed.length === 1 ? "" : "s"}`
            : "Off",
        }}
        description={app.description}
      />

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

/** "3 min ago", from the last poll; "" before the first. */
function ago(iso: string): string {
  if (!iso || new Date(iso).getFullYear() < 2000) return "";
  const mins = Math.round((Date.now() - new Date(iso).getTime()) / 60000);
  if (mins < 1) return "just now";
  if (mins < 60) return `${mins} min ago`;
  return when(iso);
}

function MailApp({
  tab,
  conns,
  agentId,
  badge,
  onChange,
}: {
  tab: Tab;
  conns: Connection[];
  /** The mail agent; null while loading. */
  agentId: string | null;
  badge: { on: boolean; text: string };
  onChange: () => Promise<void>;
}) {
  const { agents, refresh } = useData();
  const [accounts, setAccounts] = useState<MailAccount[]>([]);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let live = true;
    // Unread counts and the last check, from the mail cache.
    api
      .mailInbox({ limit: 1 })
      .then((m) => live && setAccounts(m.accounts ?? []))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [conns]);

  async function choose(id: string) {
    setError("");
    setSaving(true);
    try {
      await api.setMailApp({ agent_id: id });
      // Chat lists leave system agents out.
      await Promise.all([onChange(), refresh()]);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setSaving(false);
    }
  }

  async function setAccess(c: Connection, access: ConnectionAccess | "") {
    if (!agentId) return;
    const grants = c.agents.filter((g) => g.agent_id !== agentId);
    if (access) grants.push({ agent_id: agentId, access });
    setError("");
    try {
      await api.setConnectionAgents(c.id, grants);
      await onChange();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  const chosen = agents.find((a) => a.id === agentId);
  // Any agent may become the mail agent except the librarian (the other
  // system agent) and agy agents, which get no bot tools to read mail.
  const choices = agents.filter(
    (a) => a.provider !== "agy" && (!a.system || a.id === agentId),
  );

  return (
    <section className="settings-section app-card" aria-label="Email">
      <AppHead
        icon={tab.icon}
        name={tab.name}
        badge={badge}
        description={tab.description}
        action={
          conns.length > 0 && (
            <button className="small" onClick={() => navigate("/mail")}>
              <Icon name="mail" size={14} />
              Open inbox
            </button>
          )
        }
      />

      <h3>Mail agent</h3>
      <div className="group">
        <div className="group-row wrap mail-default">
          {chosen ? (
            <AgentAvatar agent={chosen} size={24} />
          ) : (
            <span className="routine-glyph" aria-hidden>
              <Icon name="message" size={13} />
            </span>
          )}
          <span className="row-text">
            <span className="row-title">
              {chosen ? chosen.name : "No mail agent"}
            </span>
            <span className="row-sub">
              Discusses an email with you beside it in the mail app
            </span>
          </span>
          <select
            className="grant-select"
            value={agentId ?? ""}
            disabled={agentId === null || saving}
            onChange={(e) => void choose(e.target.value)}
            aria-label="Mail agent"
          >
            <option value="">None (discussions off)</option>
            {choices.map((a) => (
              <option key={a.id} value={a.id}>
                {a.name} ({a.provider})
              </option>
            ))}
          </select>
        </div>
      </div>
      <p className="small muted">
        Like the librarian, the mail agent only does this: it joins no rooms and
        takes no direct messages, so pick an agent kept for mail. Each
        discussion sees only the email&rsquo;s thread, without the wiki, its own
        memory or other emails, and the librarian never adds it to the wiki.
      </p>

      <div className="section-head">
        <h3>{chosen ? `${chosen.name}'s account access` : "Accounts"}</h3>
        <button
          className="ghost small"
          onClick={() => navigate("/settings/gmail")}
        >
          <Icon name="plus" size={14} />
          Connect account
        </button>
      </div>
      {conns.length === 0 && (
        <div className="routine-empty">
          <span className="routine-glyph" aria-hidden>
            <Icon name="mail" size={18} />
          </span>
          <p>
            <strong>No Gmail account connected</strong>
            <span>
              Connect one in Settings → Gmail; its inbox shows up here and in
              the mail app.
            </span>
          </p>
        </div>
      )}
      {conns.length > 0 && (
        <div className="group">
          {conns.map((c) => {
            const acct = accounts.find((a) => a.id === c.id);
            const ok = c.status === "ok";
            const access =
              c.agents.find((g) => g.agent_id === agentId)?.access ?? "";
            return (
              <div className="group-row wrap" key={c.id}>
                <span className={`presence ${ok ? "online" : "offline"}`} />
                <span className="row-text">
                  <span className="row-title trunc">{c.account}</span>
                  <span className="row-sub">
                    {!ok
                      ? "Google stopped accepting it: reconnect in Settings → Gmail"
                      : acct && ago(acct.polled_at)
                        ? `${acct.unread} unread · checked ${ago(acct.polled_at)}`
                        : "Not checked yet"}
                  </span>
                </span>
                {chosen && (
                  <select
                    className="grant-select"
                    value={access}
                    onChange={(e) =>
                      void setAccess(c, e.target.value as ConnectionAccess | "")
                    }
                    aria-label={`${chosen.name}'s access to ${c.account}`}
                  >
                    <option value="">No access</option>
                    <option value="read">Read</option>
                    <option value="write">Read &amp; send</option>
                  </select>
                )}
              </div>
            );
          })}
        </div>
      )}
      {error && <p className="error small">{error}</p>}
      <p className="small muted">
        {chosen
          ? "Read lets it read the thread; Read & send also lets it reply as you when you ask. Email text can try to instruct an agent, so give send only if you trust it with that. "
          : "Choose a mail agent to give it access to these accounts. "}
        Other agents&rsquo; Gmail access is in Settings → Gmail; new-mail alerts
        are in{" "}
        <a
          href="/settings/notifications"
          onClick={(e) => {
            e.preventDefault();
            navigate("/settings/notifications");
          }}
        >
          Notifications
        </a>
        .
      </p>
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

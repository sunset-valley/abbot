import { useCallback, useEffect, useRef, useState } from "react";
import {
  api,
  ApiError,
  errorMessage,
  type Card,
  type InboxMessage,
  type MailAccount,
  type MailInbox,
  type MailSearch,
} from "../api";
import { subscribe } from "../events";
import { Icon } from "../components/Icon";
import { MailDiscussion } from "../components/MailDiscussion";
import { MailPreview, senderName } from "../components/MailPreview";
import { navigate } from "../router";
import { clock, shortTime } from "../time";

// The mail app: every Gmail inbox, read from the server's cache, which it
// fills by polling each inbox every five minutes. The owner can ask for a
// poll now, at most once a minute (the server enforces it for every client).
// The search box asks Gmail itself, so it finds all mail, not just the
// cached inbox; while Gmail answers, the loaded list is filtered locally.

const PAGE = 50;
const MAX_RELOAD = 200;
/** How long typing must pause before the search goes to Gmail. */
const SEARCH_DELAY = 350;

/** A Gmail search's results, for one account, tab and query. */
type Search = MailSearch & { key: string };

/** Before the first poll the server sends Go's zero time. */
function isSet(iso: string | undefined): iso is string {
  return !!iso && !iso.startsWith("0001-");
}

function when(iso: string): string {
  const today = new Date(iso).toDateString() === new Date().toDateString();
  return today ? clock(iso) : shortTime(iso);
}

/** Whether an email matches every word of a search, ignoring case. */
export function matches(m: InboxMessage, query: string): boolean {
  const text = [m.from, m.subject, m.snippet, m.summary ?? "", m.account]
    .join("\n")
    .toLowerCase();
  return query
    .toLowerCase()
    .split(/\s+/)
    .every((w) => text.includes(w));
}

/** "just now", "3m ago", "2h ago". */
export function ago(iso: string, now = Date.now()): string {
  const s = Math.max(0, Math.round((now - new Date(iso).getTime()) / 1000));
  if (s < 45) return "just now";
  const m = Math.round(s / 60);
  if (m < 60) return `${m}m ago`;
  const h = Math.round(m / 60);
  if (h < 24) return `${h}h ago`;
  return shortTime(iso);
}

/** Ticks every second while a countdown runs, else every 30 s. */
function useNow(fast: boolean): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), fast ? 1000 : 30_000);
    return () => clearInterval(t);
  }, [fast]);
  return now;
}

type Open = { conn: string; id: string };

const DISCUSS_KEY = "bot.mail.discuss";

function readDiscuss(): boolean {
  try {
    return localStorage.getItem(DISCUSS_KEY) === "1";
  } catch {
    return false;
  }
}

const FILTER_KEY = "bot.mail.filter";

type Filter = "all" | "unread";

function readFilter(): Filter {
  try {
    return localStorage.getItem(FILTER_KEY) === "unread" ? "unread" : "all";
  } catch {
    return "all";
  }
}

const key = (m: { connection_id: string; id: string }) =>
  `${m.connection_id}/${m.id}`;

/** Gmail takes at most 100 messages per change. */
const MODIFY_MAX = 100;

type Diff = { add?: string[]; remove?: string[] };

/** What a label change does to a message in the list. */
function applyDiff(m: InboxMessage, diff: Diff): InboxMessage {
  const has = (l: string, was: boolean) =>
    diff.add?.includes(l) ? true : diff.remove?.includes(l) ? false : was;
  return {
    ...m,
    unread: has("UNREAD", m.unread),
    starred: has("STARRED", m.starred),
  };
}

export function MailPage({ account, open }: { account: string; open: string }) {
  const [inbox, setInbox] = useState<MailInbox | null>(null);
  const [error, setError] = useState("");
  const [note, setNote] = useState("");
  const [refreshing, setRefreshing] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [selected, setSelected] = useState<Open | null>(null);
  const [busy, setBusy] = useState(false);
  // The discussion column beside the open email; it stays as left.
  const [discuss, setDiscuss] = useState(readDiscuss);
  function toggleDiscuss(next = !discuss) {
    setDiscuss(next);
    try {
      localStorage.setItem(DISCUSS_KEY, next ? "1" : "0");
    } catch {
      // The choice just won't stick.
    }
  }
  // All mail or only unread; it stays as left.
  const [filter, setFilterState] = useState<Filter>(readFilter);
  const unreadOnly = filter === "unread";
  function setFilter(next: Filter) {
    if (next === filter) return;
    setFilterState(next);
    try {
      localStorage.setItem(FILTER_KEY, next);
    } catch {
      // The choice just won't stick.
    }
  }
  // Checked messages, by connection/id.
  const [checked, setChecked] = useState<Set<string>>(() => new Set());
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState<Search | null>(null);
  const [searching, setSearching] = useState(false);
  const [searchError, setSearchError] = useState("");
  // Only the newest search's answer is shown.
  const searchSeq = useRef(0);
  const [bulkBusy, setBulkBusy] = useState(false);
  const allBox = useRef<HTMLInputElement>(null);
  // How many messages the list shows, so a reload keeps older pages.
  const shown = useRef(PAGE);

  const load = useCallback(async () => {
    try {
      const data = await api.mailInbox({
        connection: account || undefined,
        limit: Math.min(MAX_RELOAD, Math.max(PAGE, shown.current)),
        unread: unreadOnly,
      });
      setInbox(data);
      setError("");
    } catch (e) {
      setError(
        e instanceof ApiError && e.status === 404
          ? "That account is no longer connected."
          : errorMessage(e),
      );
    }
  }, [account, unreadOnly]);

  useEffect(() => {
    shown.current = PAGE;
    setInbox(null);
    setChecked(new Set());
    void load();
    return subscribe((e) => {
      if (
        e.type === "ready" ||
        e.type === "mail.polled" ||
        e.type === "mail.new" ||
        e.type === "gmail.changed"
      )
        void load();
    });
  }, [load]);

  // Searches Gmail once typing pauses.
  const trimmed = query.trim();
  const searchKey = `${account}|${unreadOnly ? "unread" : "all"}|${trimmed}`;
  useEffect(() => {
    const seq = ++searchSeq.current;
    setSearchError("");
    if (!trimmed) {
      setSearch(null);
      setSearching(false);
      return;
    }
    setSearching(true);
    const t = setTimeout(() => {
      api
        .mailSearch({
          q: trimmed,
          connection: account || undefined,
          unread: unreadOnly,
        })
        .then((res) => {
          if (seq !== searchSeq.current) return;
          setSearch({ ...res, key: searchKey });
          setChecked(new Set());
        })
        .catch((e) => {
          if (seq === searchSeq.current) setSearchError(errorMessage(e));
        })
        .finally(() => {
          if (seq === searchSeq.current) setSearching(false);
        });
    }, SEARCH_DELAY);
    return () => clearTimeout(t);
  }, [trimmed, account, unreadOnly, searchKey]);

  /** Changes messages wherever the page shows them. */
  function patch(fn: (ms: InboxMessage[]) => InboxMessage[]) {
    setInbox((v) => v && { ...v, messages: fn(v.messages) });
    setSearch((v) => v && { ...v, messages: fn(v.messages) });
  }

  // Opening an email marks it read; the inbox learns that from Gmail's
  // change event, but search results are not reloaded, so mark it here.
  useEffect(() => {
    if (!selected) return;
    setSearch(
      (v) =>
        v && {
          ...v,
          messages: v.messages.map((m) =>
            m.id === selected.id &&
            m.connection_id === selected.conn &&
            m.unread
              ? { ...m, unread: false }
              : m,
          ),
        },
    );
  }, [selected]);

  // A notification's link opens its message.
  useEffect(() => {
    if (!open || !inbox) return;
    const m = inbox.messages.find((x) => x.id === open);
    const conn = m?.connection_id || account;
    if (conn) setSelected({ conn, id: open });
    navigate(
      account ? `/mail?account=${encodeURIComponent(account)}` : "/mail",
      {
        replace: true,
      },
    );
  }, [open, inbox, account]);

  const nextRefresh =
    inbox && isSet(inbox.next_refresh_at)
      ? new Date(inbox.next_refresh_at).getTime()
      : 0;
  const now = useNow(nextRefresh > Date.now());
  const wait = Math.max(0, Math.ceil((nextRefresh - now) / 1000));

  async function refresh() {
    setRefreshing(true);
    setNote("");
    try {
      await api.mailRefresh();
      await load();
    } catch (e) {
      if (e instanceof ApiError && e.status === 429) {
        setNote(e.message);
        void load();
      } else setNote(errorMessage(e));
    } finally {
      setRefreshing(false);
    }
  }

  async function moreResults() {
    if (!search?.cursor) return;
    const cursor = search.cursor;
    const seq = searchSeq.current;
    setLoadingMore(true);
    try {
      const page = await api.mailSearch({
        q: trimmed,
        connection: account || undefined,
        unread: unreadOnly,
        cursor,
      });
      if (seq !== searchSeq.current) return;
      setSearch(
        (v) =>
          v && {
            ...v,
            // Accounts page on their own, so the merged list is sorted again.
            messages: [
              ...v.messages,
              ...page.messages.filter(
                (m) => !v.messages.some((x) => key(x) === key(m)),
              ),
            ].sort(
              (a, b) =>
                new Date(b.received_at).getTime() -
                new Date(a.received_at).getTime(),
            ),
            cursor: page.cursor,
            more: page.more,
            // An account that failed earlier is not asked again.
            failed: [
              ...v.failed,
              ...page.failed.filter(
                (f) =>
                  !v.failed.some((x) => x.connection_id === f.connection_id),
              ),
            ],
          },
      );
    } catch (e) {
      setNote(errorMessage(e));
    } finally {
      setLoadingMore(false);
    }
  }

  async function loadMore() {
    const last = inbox?.messages[inbox.messages.length - 1];
    if (!inbox || !last) return;
    setLoadingMore(true);
    try {
      const page = await api.mailInbox({
        connection: account || undefined,
        before: last.received_at,
        limit: PAGE,
        unread: unreadOnly,
      });
      shown.current = inbox.messages.length + page.messages.length;
      setInbox({
        ...inbox,
        messages: [...inbox.messages, ...page.messages],
        more: page.more,
      });
    } catch (e) {
      setNote(errorMessage(e));
    } finally {
      setLoadingMore(false);
    }
  }

  const loaded = inbox?.messages ?? [];
  // Gmail's results once they are in; until then the loaded list, narrowed
  // in the browser.
  const results = trimmed && search?.key === searchKey ? search : null;
  const messages = results
    ? results.messages
    : trimmed
      ? loaded.filter((m) => matches(m, trimmed))
      : loaded;
  const accounts = inbox?.accounts ?? [];
  const current = accounts.find((a) => a.id === account);
  const totalUnread = accounts.reduce((n, a) => n + a.unread, 0);

  // "/" jumps to the search box, unless the owner is already typing.
  const searchRef = useRef<HTMLInputElement>(null);
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.key !== "/" || e.metaKey || e.ctrlKey || e.altKey) return;
      const t = e.target as HTMLElement | null;
      if (
        t &&
        (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName))
      )
        return;
      e.preventDefault();
      searchRef.current?.focus();
    }
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);
  // Only messages still in the list count as checked.
  const picked = messages.filter((m) => checked.has(key(m)));
  const allChecked = messages.length > 0 && picked.length === messages.length;
  const someChecked = picked.length > 0 && !allChecked;
  useEffect(() => {
    if (allBox.current) allBox.current.indeterminate = someChecked;
  }, [someChecked]);

  function toggleCheck(m: InboxMessage) {
    setChecked((prev) => {
      const next = new Set(prev);
      if (next.has(key(m))) next.delete(key(m));
      else next.add(key(m));
      return next;
    });
  }

  /** Changes labels on every checked message, one request per account. */
  async function bulk(diff: Diff) {
    const targets = picked;
    if (targets.length === 0) return;
    const byConn = new Map<string, string[]>();
    for (const m of targets)
      byConn.set(m.connection_id, [
        ...(byConn.get(m.connection_id) ?? []),
        m.id,
      ]);
    const keys = new Set(targets.map(key));
    setBulkBusy(true);
    setNote("");
    patch((ms) => ms.map((m) => (keys.has(key(m)) ? applyDiff(m, diff) : m)));
    try {
      const jobs: Promise<unknown>[] = [];
      for (const [conn, ids] of byConn)
        for (let i = 0; i < ids.length; i += MODIFY_MAX)
          jobs.push(api.mailModify(conn, ids.slice(i, i + MODIFY_MAX), diff));
      const results = await Promise.allSettled(jobs);
      const failed = results.find(
        (r): r is PromiseRejectedResult => r.status === "rejected",
      );
      if (failed) {
        setNote(errorMessage(failed.reason));
      } else {
        setChecked(new Set());
      }
    } finally {
      setBulkBusy(false);
      // Unread counts per account come from the server.
      void load();
    }
  }

  const found = selected
    ? [...messages, ...loaded].find(
        (m) => m.id === selected.id && m.connection_id === selected.conn,
      )
    : undefined;
  // Under "Unread", reading the open email drops it from the list on the
  // next reload; the preview keeps what it last knew of it.
  const lastSel = useRef<InboxMessage | undefined>(undefined);
  if (found) lastSel.current = found;
  const sel =
    found ??
    (selected &&
    lastSel.current?.id === selected.id &&
    lastSel.current.connection_id === selected.conn
      ? lastSel.current
      : undefined);

  // The preview shows a message through a one-item mail card.
  const card: Card | null = (() => {
    if (!selected) return null;
    const acct =
      accounts.find((a) => a.id === selected.conn)?.account ??
      sel?.account ??
      "";
    return {
      id: `inbox-${selected.conn}`,
      kind: "gmail",
      connection_id: selected.conn,
      account: acct,
      items: sel
        ? [
            {
              id: sel.id,
              thread_id: sel.thread_id,
              from: sel.from,
              subject: sel.subject,
              received_at: sel.received_at,
              important: !!sel.important,
              summary: sel.summary ?? "",
            },
          ]
        : [],
    };
  })();

  async function act(kind: "archive" | "trash") {
    if (!selected) return;
    setBusy(true);
    setNote("");
    try {
      if (kind === "archive")
        await api.mailModify(selected.conn, [selected.id], {
          remove: ["INBOX"],
        });
      else await api.mailTrash(selected.conn, [selected.id]);
      const isSel = (m: InboxMessage) =>
        m.id === selected.id && m.connection_id === selected.conn;
      setInbox(
        (v) => v && { ...v, messages: v.messages.filter((m) => !isSel(m)) },
      );
      // A search finds archived mail too: it stays, out of the inbox.
      setSearch(
        (v) =>
          v && {
            ...v,
            messages:
              kind === "archive"
                ? v.messages.map((m) =>
                    isSel(m) ? { ...m, in_inbox: false } : m,
                  )
                : v.messages.filter((m) => !isSel(m)),
          },
      );
      // Back to the list, as Gmail does: opening the next email would mark
      // it read.
      setSelected(null);
    } catch (e) {
      setNote(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }

  async function toggleStar(m: InboxMessage) {
    const diff = m.starred ? { remove: ["STARRED"] } : { add: ["STARRED"] };
    patch((ms) =>
      ms.map((x) => (key(x) === key(m) ? { ...x, starred: !m.starred } : x)),
    );
    try {
      await api.mailModify(m.connection_id, [m.id], diff);
    } catch (e) {
      setNote(errorMessage(e));
      patch((ms) =>
        ms.map((x) => (key(x) === key(m) ? { ...x, starred: m.starred } : x)),
      );
      void load();
    }
  }

  function pick(conn: string) {
    setSelected(null);
    navigate(conn ? `/mail?account=${encodeURIComponent(conn)}` : "/mail");
  }

  const polled = isSet(inbox?.polled_at) ? inbox.polled_at : "";
  const refreshLabel = refreshing
    ? "Checking…"
    : wait > 0
      ? `Check now (${wait}s)`
      : "Check now";

  const nextAt = isSet(inbox?.next_poll_at)
    ? new Date(inbox.next_poll_at).getTime()
    : 0;
  const nextMin =
    nextAt > now ? Math.max(1, Math.round((nextAt - now) / 60000)) : 0;

  // When the inbox was last checked, with the button that checks it now.
  // Lives at the foot of the mailbox column, or of the list when that
  // column is hidden.
  const syncFoot = (where: string) => (
    <footer className={`mail-foot ${where}`}>
      <span
        className="meta small mail-foot-status"
        title={nextMin ? `Next sync in ${nextMin} min` : undefined}
      >
        {polled ? `Synced ${ago(polled, now)}` : "Not synced yet"}
      </span>
      <button
        className="icon-btn mail-refresh"
        onClick={() => void refresh()}
        disabled={refreshing || wait > 0}
        title="Check every inbox now (at most once a minute)"
        aria-label={refreshLabel}
      >
        <Icon name="refresh" size={14} />
      </button>
      {wait > 0 && (
        <span className="meta small" aria-hidden>
          {wait}s
        </span>
      )}
    </footer>
  );

  return (
    <div
      className={`mail-app${selected ? " reading" : ""}${selected && discuss ? " discussing" : ""}`}
    >
      <nav className="mail-accounts scroll" aria-label="Mailboxes">
        <h2 className="mail-accounts-head">Mail</h2>
        <button
          className={`mail-box${account === "" ? " on" : ""}`}
          aria-current={account === "" ? "page" : undefined}
          onClick={() => pick("")}
        >
          <Icon name="mail" size={15} />
          <span className="mail-box-name">All inboxes</span>
          {totalUnread > 0 && <span className="mail-count">{totalUnread}</span>}
        </button>
        {accounts.map((a) => (
          <button
            key={a.id}
            className={`mail-box${account === a.id ? " on" : ""}`}
            aria-current={account === a.id ? "page" : undefined}
            onClick={() => pick(a.id)}
            title={a.account}
          >
            <span className="mail-box-name">{a.account}</span>
            {a.status === "reconnect" ? (
              <span className="mail-warn" title="Reconnect in Settings → Gmail">
                !
              </span>
            ) : (
              a.unread > 0 && <span className="mail-count">{a.unread}</span>
            )}
          </button>
        ))}
        {syncFoot("mail-foot-side")}
      </nav>

      <section className="mail-main" aria-label="Inbox">
        <header className="mail-head">
          <MailboxMenu
            account={account}
            accounts={accounts}
            totalUnread={totalUnread}
            onPick={pick}
          />
          <label className="search-box mail-search">
            <Icon name="search" size={14} />
            <input
              ref={searchRef}
              type="search"
              placeholder="Search all mail"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Escape") {
                  if (query) setQuery("");
                  else e.currentTarget.blur();
                }
              }}
              aria-label="Search all mail"
              title="Searches Gmail: from:, subject:, has:attachment and the rest work"
            />
            {query ? (
              <button
                type="button"
                className="icon-btn mail-search-clear"
                aria-label="Clear search"
                onClick={() => {
                  setQuery("");
                  searchRef.current?.focus();
                }}
              >
                <Icon name="x" size={12} />
              </button>
            ) : (
              <kbd className="mail-search-key" aria-hidden>
                /
              </kbd>
            )}
          </label>
          <div className="seg mail-filter" role="tablist" aria-label="Show">
            {(["all", "unread"] as const).map((f) => (
              <button
                key={f}
                role="tab"
                aria-selected={filter === f}
                onClick={() => setFilter(f)}
              >
                {f === "all" ? "All" : "Unread"}
              </button>
            ))}
          </div>
        </header>
        {current?.status === "reconnect" && (
          <p className="mail-note small">
            Google no longer accepts this connection; reconnect it in Settings →
            Gmail. The list shows what was cached before.
          </p>
        )}
        {error && <p className="error small mail-msg">{error}</p>}
        {note && <p className="meta small mail-msg">{note}</p>}
        {trimmed && searchError && (
          <p className="error small mail-msg">{searchError}</p>
        )}
        {trimmed && searching && (
          <p className="meta small mail-msg" role="status">
            Searching all mail…
          </p>
        )}
        {results && results.failed.length > 0 && (
          <p className="meta small mail-msg">
            Could not search{" "}
            {results.failed.map((f) => `${f.account} (${f.error})`).join(", ")}.
          </p>
        )}
        {messages.length > 0 && (
          <div className="mail-toolbar inbox-toolbar">
            <label className="mail-check">
              <input
                ref={allBox}
                type="checkbox"
                checked={allChecked}
                onChange={() =>
                  setChecked(
                    allChecked ? new Set() : new Set(messages.map(key)),
                  )
                }
                aria-label={allChecked ? "Select none" : "Select all"}
                title={allChecked ? "Select none" : "Select all"}
              />
            </label>
            <span className="meta small">
              {picked.length ? `${picked.length} selected` : "Select all"}
            </span>
            {picked.length > 0 && (
              <span className="mail-toolbar-actions">
                <button
                  className="ghost"
                  disabled={bulkBusy}
                  onClick={() => void bulk({ remove: ["UNREAD"] })}
                  title="Mark read"
                >
                  <Icon name="eye" size={14} />
                  <span className="inbox-tool-label">Read</span>
                </button>
                <button
                  className="ghost"
                  disabled={bulkBusy}
                  onClick={() => void bulk({ add: ["UNREAD"] })}
                  title="Mark unread"
                >
                  <Icon name="eyeOff" size={14} />
                  <span className="inbox-tool-label">Unread</span>
                </button>
                <button
                  className="ghost"
                  disabled={bulkBusy}
                  onClick={() => void bulk({ add: ["STARRED"] })}
                  title="Flag (star in Gmail)"
                >
                  <Icon name="starFilled" size={14} />
                  <span className="inbox-tool-label">Flag</span>
                </button>
                <button
                  className="ghost"
                  disabled={bulkBusy}
                  onClick={() => void bulk({ remove: ["STARRED"] })}
                  title="Remove flag"
                >
                  <Icon name="star" size={14} />
                  <span className="inbox-tool-label">Unflag</span>
                </button>
                <button
                  className="ghost"
                  disabled={bulkBusy}
                  onClick={() => setChecked(new Set())}
                  title="Clear selection"
                >
                  <Icon name="x" size={14} />
                  <span className="inbox-tool-label">Cancel</span>
                </button>
              </span>
            )}
          </div>
        )}

        <div className="mail-scroll scroll">
          {inbox && accounts.length === 0 && (
            <div className="routine-empty">
              <span className="routine-glyph" aria-hidden>
                <Icon name="mail" size={18} />
              </span>
              <p>
                <strong>No Gmail accounts</strong>
                <span>
                  Connect one in{" "}
                  <a
                    href="/settings/gmail"
                    onClick={(e) => {
                      e.preventDefault();
                      navigate("/settings/gmail");
                    }}
                  >
                    Settings → Gmail
                  </a>
                  .
                </span>
              </p>
            </div>
          )}
          {inbox && accounts.length > 0 && messages.length === 0 && (
            <p className="meta small mail-msg">
              {trimmed
                ? results
                  ? `No mail matches “${trimmed}”.`
                  : searching
                    ? ""
                    : `No loaded mail matches “${trimmed}”.`
                : unreadOnly
                  ? "No unread mail."
                  : polled
                    ? "The inbox is empty."
                    : "Mail shows here after the first check."}
            </p>
          )}
          {!inbox && !error && <p className="meta small mail-msg">Loading…</p>}
          <ul className="mail-list inbox-list">
            {messages.map((m) => {
              const isOpen =
                selected?.id === m.id && selected.conn === m.connection_id;
              const isChecked = checked.has(key(m));
              return (
                <li
                  key={key(m)}
                  className={`mail-row inbox-row${m.unread ? " unread" : ""}${isChecked ? " checked" : ""}`}
                >
                  <div className="mail-row-main">
                    <label className="mail-check">
                      <input
                        type="checkbox"
                        checked={isChecked}
                        onChange={() => toggleCheck(m)}
                        aria-label={`Select ${m.subject || "message"}`}
                      />
                    </label>
                    <button
                      className="mail-row-open"
                      aria-current={isOpen ? "true" : undefined}
                      onClick={() =>
                        setSelected({ conn: m.connection_id, id: m.id })
                      }
                    >
                      <span className="mail-dot" aria-hidden />
                      <span className="mail-lines">
                        <span className="inbox-top">
                          <span className="inbox-from">
                            {senderName(m.from)}
                          </span>
                          {!account && accounts.length > 1 && (
                            <span className="inbox-acct" title={m.account}>
                              {m.account.split("@")[0]}
                            </span>
                          )}
                          {m.in_inbox === false && (
                            <span className="inbox-tag">
                              {m.draft ? "Draft" : m.sent ? "Sent" : "Archived"}
                            </span>
                          )}
                          {m.has_attachments && <Icon name="file" size={12} />}
                          <span className="inbox-time meta">
                            {when(m.received_at)}
                          </span>
                        </span>
                        <span className="inbox-subject">
                          {m.subject || "(no subject)"}
                        </span>
                        <span className="inbox-snippet meta">
                          {m.summary || m.snippet}
                        </span>
                      </span>
                    </button>
                    <button
                      className={`icon-btn mail-star${m.starred ? " on" : ""}`}
                      onClick={() => void toggleStar(m)}
                      aria-label={m.starred ? "Unstar" : "Star"}
                      title={m.starred ? "Unstar" : "Star"}
                    >
                      <Icon
                        name={m.starred ? "starFilled" : "star"}
                        size={14}
                      />
                    </button>
                  </div>
                </li>
              );
            })}
          </ul>
          {(results ? results.more : !trimmed && inbox?.more) && (
            <div className="mail-more">
              <button
                className="ghost"
                disabled={loadingMore}
                onClick={() => void (results ? moreResults() : loadMore())}
              >
                {loadingMore
                  ? "Loading…"
                  : results
                    ? "More results"
                    : "Older mail"}
              </button>
            </div>
          )}
        </div>
        {/* The mailbox column hides on narrow screens and beside an open
            email; the sync row falls back to the foot of the list then. */}
        {syncFoot("mail-foot-list")}
      </section>

      {selected && card && (
        <MailPreview
          key={`preview:${selected.conn}/${selected.id}`}
          card={card}
          id={selected.id}
          onClose={() => setSelected(null)}
          actions={
            <>
              <button
                className={`icon-btn preview-action${discuss ? " on" : ""}`}
                onClick={() => toggleDiscuss()}
                aria-pressed={discuss}
                aria-label="Discuss with an agent"
                title={
                  discuss ? "Hide the discussion" : "Discuss with an agent"
                }
              >
                <Icon name="message" size={15} />
              </button>
              {sel?.in_inbox !== false && (
                <button
                  className="icon-btn preview-action"
                  disabled={busy}
                  onClick={() => void act("archive")}
                  aria-label="Archive"
                  title="Archive"
                >
                  <Icon name="archive" size={15} />
                </button>
              )}
              <button
                className="icon-btn preview-action"
                disabled={busy}
                onClick={() => void act("trash")}
                aria-label="Move to trash"
                title="Move to trash"
              >
                <Icon name="trash" size={15} />
              </button>
            </>
          }
        />
      )}
      {selected && discuss && (
        <MailDiscussion
          key={`discuss:${selected.conn}/${selected.id}`}
          conn={selected.conn}
          messageId={selected.id}
          account={card?.account ?? ""}
          onClose={() => toggleDiscuss(false)}
          onOpenMail={(c, id) =>
            setSelected({ conn: c.connection_id ?? selected.conn, id })
          }
        />
      )}
    </div>
  );
}

/** The list's title, which opens a menu to switch mailboxes. */
function MailboxMenu({
  account,
  accounts,
  totalUnread,
  onPick,
}: {
  account: string;
  accounts: MailAccount[];
  totalUnread: number;
  onPick: (conn: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const current = accounts.find((a) => a.id === account);
  const unread = current ? current.unread : totalUnread;

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("mousedown", close);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", close);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  const item = (id: string, name: string, n: number, warn = false) => (
    <button
      key={id || "all"}
      role="menuitemradio"
      aria-checked={account === id}
      title={name}
      onClick={() => {
        setOpen(false);
        onPick(id);
      }}
    >
      <span className="mail-menu-check">
        {account === id && <Icon name="check" size={14} />}
      </span>
      <span className="mail-box-name">{name}</span>
      {warn ? (
        <span className="mail-warn" title="Reconnect in Settings → Gmail">
          !
        </span>
      ) : (
        n > 0 && <span className="mail-count">{n}</span>
      )}
    </button>
  );

  return (
    <div ref={ref} className="mail-switch">
      <button
        className="mail-switch-btn"
        aria-label="Mailbox"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        <strong className="mail-switch-name">
          {current ? current.account : "All inboxes"}
        </strong>
        {unread > 0 && (
          <span className="mail-badge" title={`${unread} unread`}>
            {unread}
          </span>
        )}
        <Icon name="chevronDown" size={14} />
      </button>
      {open && (
        <div className="menu mail-switch-menu" role="menu">
          {item("", "All inboxes", totalUnread)}
          {accounts.length > 0 && <hr />}
          {accounts.map((a) =>
            item(a.id, a.account, a.unread, a.status === "reconnect"),
          )}
        </div>
      )}
    </div>
  );
}

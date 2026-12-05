import { useCallback, useEffect, useRef, useState } from "react";
import {
  agentEffort,
  api,
  EFFORTS,
  errorMessage,
  type Agent,
  type Computer,
  type SlackStatus,
  type Connection,
  type ConnectionKind,
  type Connections,
  type WikiStatus,
  type ContextSettings,
  type RoutineSettings,
} from "../api";
import {
  notificationsOn,
  notificationsSupported,
  setNotifications,
} from "../notify";
import { subscribe } from "../events";
import { useData } from "../data";
import { navigate } from "../router";
import { confirmDialog, promptDialog } from "../components/Dialog";
import { AGENT_COLORS, AgentAvatar, agentColor } from "../components/Avatar";
import { Icon, type IconName } from "../components/Icon";
import { WikiPage } from "./WikiPage";
import { MemoryPage, memoryUrl } from "./MemoryPage";
import { ROUTINE_SETTINGS_ID, RoutinesPage } from "./RoutinesPage";
import { UsagePage } from "./UsagePage";
import { AppsPage } from "./AppsPage";
import { browserZone, clock, shortTime } from "../time";
import {
  CONNECTION_KINDS,
  ConnectionGrantRows,
} from "../components/AgentConnections";

const SECTIONS: {
  key: string;
  label: string;
  icon: IconName;
  group: string;
  path: string;
}[] = [
  {
    key: "computers",
    label: "Computers & agents",
    icon: "monitor",
    group: "Workspace",
    path: "/settings",
  },
  {
    key: "context",
    label: "Context",
    icon: "pulse",
    group: "Workspace",
    path: "/settings/context",
  },
  {
    key: "memory",
    label: "Memory & wiki",
    icon: "book",
    group: "Workspace",
    path: "/settings/memory",
  },
  {
    key: "routines",
    label: "Routines",
    icon: "clock",
    group: "Workspace",
    path: "/routines",
  },
  {
    key: "apps",
    label: "Apps",
    icon: "apps",
    group: "Workspace",
    path: "/apps",
  },
  {
    key: "usage",
    label: "Usage",
    icon: "chart",
    group: "Workspace",
    path: "/settings/usage",
  },
  {
    key: "gmail",
    label: "Gmail",
    icon: "mail",
    group: "Connections",
    path: "/settings/gmail",
  },
  {
    key: "calendar",
    label: "Calendar",
    icon: "calendar",
    group: "Connections",
    path: "/settings/calendar",
  },
  {
    key: "ezbookkeeping",
    label: "ezBookkeeping",
    icon: "wallet",
    group: "Connections",
    path: "/settings/ezbookkeeping",
  },
  {
    key: "slack",
    label: "Slack",
    icon: "message",
    group: "Connections",
    path: "/settings/slack",
  },
  {
    key: "notifications",
    label: "Notifications",
    icon: "bell",
    group: "Connections",
    path: "/settings/notifications",
  },
  {
    key: "account",
    label: "Account",
    icon: "key",
    group: "Account",
    path: "/settings/account",
  },
];

/** Sections that have their own place on the app rail. */
const RAIL_SECTIONS = new Set(["routines"]);

export function SettingsPage({
  section = "computers",
  wikiPath = "",
  agentId = "",
  roomId = "",
  app = "",
  onSignedOut,
}: {
  section?: string;
  /** The page, for the wiki and for an agent's memory. */
  wikiPath?: string;
  /** The agent, for "agent-memory". */
  agentId?: string;
  /** The conversation routines are filtered to, if any. */
  roomId?: string;
  /** The app open on the apps page; empty for the first. */
  app?: string;
  /** Called after signing out on the account page. */
  onSignedOut?: () => void;
}) {
  const [sheet, setSheet] = useState<Sheet | null>(null);
  // The wiki lives under "Memory & wiki", an agent's memory under its agent.
  const navKey =
    section === "wiki"
      ? "memory"
      : section === "agent-memory"
        ? "computers"
        : section;
  useEffect(() => setSheet(null), [section]);
  // On a phone the nav is one sideways-scrolling row: keep the open
  // section's pill in view.
  const navRef = useRef<HTMLElement>(null);
  useEffect(() => {
    const center = () => {
      const nav = navRef.current;
      const pill = nav?.querySelector<HTMLElement>(".nav-item.active");
      if (!nav || !pill || nav.scrollWidth <= nav.clientWidth) return;
      const n = nav.getBoundingClientRect();
      const p = pill.getBoundingClientRect();
      nav.scrollLeft += p.left - n.left - (n.width - p.width) / 2;
    };
    center();
    // Pill widths change once the web font arrives.
    void document.fonts?.ready.then(center);
  }, [navKey]);
  let lastGroup = "";
  // Routines is a section of the app rail, shown without this nav.
  const standalone = section === "routines";
  return (
    <div className="settings-layout">
      {!standalone && (
        <nav ref={navRef} className="settings-nav scroll" aria-label="Settings">
          {SECTIONS.filter((s) => !RAIL_SECTIONS.has(s.key)).map((s) => {
            const head = s.group !== lastGroup;
            const first = lastGroup === "";
            lastGroup = s.group;
            return (
              <div key={s.key} style={{ display: "contents" }}>
                {head && (
                  <div className={`nav-head${first ? " first" : ""}`}>
                    {s.group}
                  </div>
                )}
                <a
                  href={s.path}
                  className={`nav-item${navKey === s.key ? " active" : ""}`}
                  aria-current={navKey === s.key ? "page" : undefined}
                  onClick={(e) => {
                    e.preventDefault();
                    navigate(s.path);
                  }}
                >
                  <Icon name={s.icon} />
                  {s.label}
                </a>
              </div>
            );
          })}
        </nav>
      )}
      {section === "wiki" || section === "agent-memory" ? (
        <div style={{ flex: 1, minWidth: 0, minHeight: 0 }}>
          {section === "wiki" ? (
            <WikiPage path={wikiPath} />
          ) : (
            <MemoryPage agentId={agentId} path={wikiPath} />
          )}
        </div>
      ) : (
        <div className="settings-main scroll">
          <div className="settings-page">
            {section === "computers" && (
              <ComputersSection sheet={sheet} onSheet={setSheet} />
            )}
            {section === "context" && <ContextSection />}
            {section === "memory" && <MemorySection />}
            {section === "routines" && (
              <>
                <RoutinesPage roomId={roomId} />
                <RoutinesSection />
              </>
            )}
            {section === "apps" && <AppsPage app={app} />}
            {section === "usage" && <UsagePage />}
            {section === "gmail" && <GoogleSection key="gmail" kind="gmail" />}
            {section === "calendar" && <GoogleSection key="gcal" kind="gcal" />}
            {section === "ezbookkeeping" && <EzbkSection />}
            {section === "slack" && <SlackSection />}
            {section === "notifications" && <NotificationsSection />}
            {section === "account" && (
              <AccountSection onSignedOut={onSignedOut} />
            )}
            {!SECTIONS.some((s) => s.key === section) && (
              <p className="muted">No such settings page.</p>
            )}
          </div>
        </div>
      )}
      {section === "computers" && sheet && (
        <AgentSheet sheet={sheet} onClose={() => setSheet(null)} />
      )}
    </div>
  );
}

/** The agent being edited, or a new one on a computer. */
interface Sheet {
  computerId: string;
  agentId?: string;
}

function AgentSheet({ sheet, onClose }: { sheet: Sheet; onClose: () => void }) {
  const { computers, agents } = useData();
  const computer = computers.find((c) => c.id === sheet.computerId);
  const agent = sheet.agentId
    ? agents.find((a) => a.id === sheet.agentId)
    : undefined;
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);
  if (!computer || (sheet.agentId && !agent)) return null;
  return (
    <aside
      className="sheet scroll"
      aria-label={agent ? `Edit ${agent.name}` : "New agent"}
    >
      <div className="sheet-head">
        <span />
        <h2>{agent ? agent.name : `New agent on ${computer.name}`}</h2>
        <button className="icon-btn" onClick={onClose} aria-label="Close">
          <Icon name="x" />
        </button>
      </div>
      <AgentForm
        key={sheet.agentId ?? `new:${sheet.computerId}`}
        computer={computer}
        agent={agent}
        onDone={onClose}
      />
    </aside>
  );
}

/** "18:02" today, else "Mon 18:02" or "Nov 3 18:02". */
function lastSeen(iso: string): string {
  const today = new Date(iso).toDateString() === new Date().toDateString();
  return today ? clock(iso) : `${shortTime(iso)} ${clock(iso)}`;
}

/** Where each provider's CLI is installed from. */
const INSTALL_URLS: Record<string, string> = {
  opencode: "https://opencode.ai/docs/",
  agy: "https://antigravity.google/",
};

/** The agent CLIs the server accepts. */
const PROVIDERS = ["opencode", "agy"];

/** A CLI's version line without terminal color codes. */
function cleanVersion(v: string): string {
  return v.replace(/\u001b?\[[0-9;]*m/g, "").trim();
}

function PageHead({
  title,
  children,
  action,
}: {
  title: string;
  children?: React.ReactNode;
  action?: React.ReactNode;
}) {
  return (
    <div className="page-head">
      <div>
        <h1>{title}</h1>
        {children && <p>{children}</p>}
      </div>
      {action}
    </div>
  );
}

function ComputersSection({
  sheet,
  onSheet,
}: {
  sheet: Sheet | null;
  onSheet: (s: Sheet) => void;
}) {
  const { computers, agents } = useData();
  const [pairing, setPairing] = useState(false);
  return (
    <>
      <PageHead
        title="Computers & agents"
        action={
          <button onClick={() => setPairing((v) => !v)} aria-expanded={pairing}>
            <Icon name="plus" size={14} />
            Pair a computer
          </button>
        }
      >
        Agents run your own CLIs on a paired computer through botd.
      </PageHead>
      {(pairing || computers.length === 0) && <PairComputer />}
      {computers.map((c) => (
        <ComputerCard
          key={c.id}
          computer={c}
          agents={agents.filter((a) => a.computer_id === c.id)}
          sheet={sheet}
          onSheet={onSheet}
        />
      ))}
    </>
  );
}

function NotificationsSection() {
  const [on, setOn] = useState(notificationsOn());
  return (
    <>
      <PageHead title="Notifications" />
      {!notificationsSupported() ? (
        <p className="muted">This browser cannot show notifications.</p>
      ) : (
        <div className="group">
          <label className="group-row check-row">
            <input
              type="checkbox"
              checked={on}
              onChange={(e) => {
                void setNotifications(e.target.checked).then(setOn);
              }}
            />
            <span className="row-text">
              <span className="row-title">Notify me on this device</span>
              <span className="row-sub">
                When an agent finishes a reply while the app is in the
                background, and when new mail arrives in a Gmail inbox. Only
                while the app is open in a tab.
              </span>
            </span>
          </label>
          {Notification.permission === "denied" && (
            <div className="group-extra row-sub">
              Notifications are blocked for this site in the browser settings.
            </div>
          )}
        </div>
      )}
    </>
  );
}

function AccountSection({ onSignedOut }: { onSignedOut?: () => void }) {
  async function signOut() {
    if (
      !(await confirmDialog("Sign out of Bot on this device?", {
        danger: true,
        confirmLabel: "Sign out",
      }))
    )
      return;
    await api.logout();
    onSignedOut?.();
  }
  return (
    <>
      <PageHead title="Account" />
      <div className="group">
        <div className="group-row">
          <span className="row-text">
            <span className="row-title">Owner</span>
            <span className="row-sub">Signed in on this device</span>
          </span>
          <button
            type="button"
            className="danger destructive"
            onClick={() => void signOut()}
          >
            <Icon name="logout" size={14} />
            Sign out…
          </button>
        </div>
      </div>
    </>
  );
}

function ContextSection() {
  const [saved, setSaved] = useState<ContextSettings | null>(null);
  const [defaults, setDefaults] = useState<ContextSettings | null>(null);
  const [messages, setMessages] = useState("");
  const [limit, setLimit] = useState("");
  const [note, setNote] = useState("");

  const show = (c: ContextSettings) => {
    setSaved(c);
    setMessages(String(c.messages));
    setLimit(String(c.token_limit));
  };

  useEffect(() => {
    api.contextSettings().then(
      (r) => {
        setDefaults(r.defaults);
        show(r.settings);
      },
      (err: unknown) => setNote(errorMessage(err)),
    );
  }, []);

  async function save(c: ContextSettings) {
    setNote("");
    try {
      show(await api.saveContextSettings(c));
      setNote("Saved. Applies from each agent's next reply.");
    } catch (err) {
      setNote(errorMessage(err));
    }
  }

  const changed =
    saved !== null &&
    (String(saved.messages) !== messages ||
      String(saved.token_limit) !== limit);
  return (
    <>
      <PageHead title="Context">
        Each agent keeps a session per conversation and gets only new messages
        on later replies. Once one reply&apos;s input reaches the limit, the
        agent starts a new session with just the recent messages.
      </PageHead>
      <form
        className="group"
        onSubmit={(e) => {
          e.preventDefault();
          void save({ messages: Number(messages), token_limit: Number(limit) });
        }}
      >
        <label className="group-row wrap">
          <span className="row-text">
            <span className="row-title">Recent messages</span>
            <span className="row-sub">What a new session starts with</span>
          </span>
          <input
            type="number"
            min={1}
            max={200}
            value={messages}
            onChange={(e) => setMessages(e.target.value)}
            style={{ width: 140 }}
          />
        </label>
        <label className="group-row wrap">
          <span className="row-text">
            <span className="row-title">Context limit</span>
            <span className="row-sub">
              The most one model call may be sent. When a reply reaches it, the
              agent organizes its memory and compacts to a summary plus the last
              10 messages; 0 is never
            </span>
          </span>
          <input
            type="number"
            min={0}
            step={1000}
            value={limit}
            onChange={(e) => setLimit(e.target.value)}
            style={{ width: 140 }}
          />
        </label>
        <div className="group-row actions">
          <button type="submit" className="primary" disabled={!changed}>
            Save
          </button>
          {defaults && (
            <button
              type="button"
              className="ghost"
              onClick={() => void save(defaults)}
            >
              Restore defaults ({defaults.messages} messages,{" "}
              {defaults.token_limit.toLocaleString()} tokens)
            </button>
          )}
        </div>
      </form>
      {note && <p className="small muted">{note}</p>}
    </>
  );
}

function RoutinesSection() {
  const [saved, setSaved] = useState<RoutineSettings | null>(null);
  const [follow, setFollow] = useState(true);
  const [tz, setTz] = useState("");
  const [budget, setBudget] = useState("");
  const [note, setNote] = useState("");
  const here = browserZone();

  const show = (r: RoutineSettings) => {
    setSaved(r);
    setFollow(r.follow_browser);
    setTz(r.timezone);
    setBudget(String(r.budget));
  };
  useEffect(() => {
    api
      .routineSettings()
      .then(show, (err: unknown) => setNote(errorMessage(err)));
  }, []);

  async function save() {
    setNote("");
    try {
      show(
        await api.saveRoutineSettings({
          timezone: follow ? here || tz : tz,
          follow_browser: follow,
          budget: Number(budget),
        }),
      );
      setNote("Saved.");
    } catch (err) {
      setNote(errorMessage(err));
    }
  }

  const changed =
    saved !== null &&
    (saved.follow_browser !== follow ||
      (!follow && saved.timezone !== tz) ||
      String(saved.budget) !== budget);
  return (
    <section className="settings-section" id={ROUTINE_SETTINGS_ID}>
      <h3>Schedule and budget</h3>
      <form
        className="group"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <label className="group-row wrap">
          <span className="row-text">
            <span className="row-title">
              Follow this browser&rsquo;s time zone
            </span>
            <span className="row-sub">
              Updates whenever you open Bot{here ? ` (here: ${here})` : ""}
            </span>
          </span>
          <input
            type="checkbox"
            checked={follow}
            onChange={(e) => {
              setFollow(e.target.checked);
              if (e.target.checked && here) setTz(here);
            }}
          />
        </label>
        <label className="group-row wrap">
          <span className="row-text">
            <span className="row-title">Time zone</span>
            <span className="row-sub">
              The default for new routines; also when &ldquo;today&rdquo; starts
              for the budget
            </span>
          </span>
          <input
            value={follow ? here || tz : tz}
            disabled={follow}
            onChange={(e) => setTz(e.target.value)}
            style={{ width: 200 }}
          />
        </label>
        <label className="group-row wrap">
          <span className="row-text">
            <span className="row-title">Daily token budget</span>
            <span className="row-sub">
              Input plus output; later runs that day are capped. 0 is none
            </span>
          </span>
          <input
            type="number"
            min={0}
            step={100000}
            value={budget}
            onChange={(e) => setBudget(e.target.value)}
            style={{ width: 200 }}
          />
        </label>
        <div className="group-row actions">
          <button type="submit" className="primary" disabled={!changed}>
            Save
          </button>
        </div>
      </form>
      {note && <p className="small muted">{note}</p>}
    </section>
  );
}

function MemorySection() {
  const { agents, rooms, refresh } = useData();
  const [status, setStatus] = useState<WikiStatus | null>(null);
  const [note, setNote] = useState("");

  const load = useCallback(async () => {
    try {
      setStatus(await api.wikiStatus());
    } catch (err) {
      setNote(errorMessage(err));
    }
  }, []);

  useEffect(() => {
    void load();
    return subscribe((e) => {
      if (e.type === "ready" || e.type === "wiki.changed") void load();
    });
  }, [load]);

  async function choose(agentId: string) {
    try {
      setNote("");
      await api.setLibrarian(agentId);
      await Promise.all([load(), refresh()]); // DMs list chat agents only
    } catch (err) {
      setNote(errorMessage(err));
    }
  }

  async function ingest() {
    setNote("");
    try {
      await api.ingestWiki();
      setNote("The librarian is reading.");
      await load();
    } catch (err) {
      setNote(errorMessage(err));
    }
  }

  async function tidy() {
    setNote("");
    try {
      await api.tidyWiki();
      setNote("The librarian is tidying up.");
      await load();
    } catch (err) {
      setNote(errorMessage(err));
    }
  }

  const roomName = (id: string) => rooms.find((r) => r.id === id)?.name ?? id;
  const lastTidy = status?.tidy.last;
  return (
    <>
      <PageHead
        title="Memory"
        action={
          <button onClick={() => navigate("/wiki")}>
            <Icon name="file" size={14} />
            Open the wiki
          </button>
        }
      >
        The librarian turns conversations into the wiki after a room has been
        quiet for a while. Every agent can read the wiki.
      </PageHead>
      <div className="group">
        <div className="group-row wrap">
          <span className="row-text">
            <span className="row-title">Librarian</span>
            <span className="row-sub">The agent that writes the wiki</span>
          </span>
          <select
            value={status?.librarian_agent_id ?? ""}
            onChange={(e) => void choose(e.target.value)}
            aria-label="Librarian agent"
            style={{ width: 240 }}
          >
            <option value="">No librarian (memory off)</option>
            {/* The librarian runs unattended, which agy's terms rule out. */}
            {agents
              .filter((a) => a.provider !== "agy")
              .map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name} ({a.provider})
                </option>
              ))}
          </select>
        </div>
        <div className="group-row wrap">
          <span className="row-text">
            <span className="row-title">Remember now</span>
            <span className="row-sub">
              Read every conversation with new messages
            </span>
          </span>
          <button
            onClick={() => void ingest()}
            disabled={!status?.librarian_agent_id || status.running}
          >
            {status?.running ? "Reading…" : "Remember now"}
          </button>
        </div>
        {status && (
          <div className="group-row wrap">
            <span className="row-text">
              <span className="row-title">Tidy up</span>
              <span className="row-sub">
                {status.tidy.changed} page{status.tidy.changed === 1 ? "" : "s"}{" "}
                changed since the last tidy-up; it starts on its own at{" "}
                {status.tidy.threshold}.
                {lastTidy &&
                  ` Last: ${new Date(lastTidy.created_at).toLocaleString()}, ${lastTidy.status}${
                    lastTidy.summary ? `: ${lastTidy.summary}` : ""
                  }${lastTidy.error ? `: ${lastTidy.error}` : ""}.`}
              </span>
            </span>
            <button
              onClick={() => void tidy()}
              disabled={
                !status.librarian_agent_id ||
                status.running ||
                status.tidy.changed === 0
              }
            >
              Tidy up now
            </button>
          </div>
        )}
      </div>
      {note && <p className="small muted">{note}</p>}
      {status && status.jobs.length > 0 && (
        <section className="settings-section">
          <h3>Recent runs</h3>
          <div className="group">
            {status.jobs.slice(0, 5).map((j) => (
              <div className="group-row" key={j.id} style={{ minHeight: 0 }}>
                <span className="row-text">
                  <span className="small">
                    {j.kind === "tidy"
                      ? "Tidy-up"
                      : `${roomName(j.room_id)} · messages ${j.from_seq}–${j.to_seq}`}
                  </span>
                  {j.error && (
                    <span className="row-sub error trunc">{j.error}</span>
                  )}
                </span>
                <span
                  className={`badge${j.status === "failed" ? " warn" : ""}`}
                >
                  {j.status}
                </span>
                <span className="meta">
                  {new Date(j.created_at).toLocaleString()}
                </span>
              </div>
            ))}
          </div>
        </section>
      )}
    </>
  );
}

/** What OAuth sent back in the URL (?connected= or ?error=), read once. */
function takeOAuthResult(): { connected?: string; error?: string } {
  const q = new URLSearchParams(window.location.search);
  const out = {
    connected: q.get("connected") ?? undefined,
    error: q.get("error") ?? undefined,
  };
  if (out.connected || out.error)
    window.history.replaceState(null, "", window.location.pathname);
  return out;
}

/** What each Google connection page says. */
const GOOGLE_COPY: Record<
  ConnectionKind,
  { intro: string; api: string; usage: string; risk: string }
> = {
  gmail: {
    intro:
      "Let agents read, send and organize your mail. The server keeps the access; agents only get the tools.",
    api: "Gmail API",
    usage:
      "Agents with access get the Gmail tools in every conversation; a routine gets them only when its Connections box is ticked.",
    risk: 'Sending acts as you, and email text can try to instruct an agent: give "send" only to agents you trust with that.',
  },
  gcal: {
    intro:
      "Let agents read your calendar and schedule for you: plan your day, recap what you did, preview tomorrow. The server keeps the access; agents only get the tools.",
    api: "Google Calendar API",
    usage:
      "Agents with access get the calendar tools in every conversation; a routine gets them only when its Connections box is ticked, so a daily recap or a next-day preview is a routine with that box on.",
    risk: "Invitations from other people can try to instruct an agent, and an agent emails guests only when asked to: give editing only to agents you trust with your schedule.",
  },
  ezbk: {
    intro:
      "Let agents look up and record transactions in your ezBookkeeping, through its MCP server. The server keeps the token; agents only get the tools.",
    api: "",
    usage:
      "Agents with access get the ezBookkeeping tools in every conversation; a routine gets them only when its Connections box is ticked.",
    risk: "Every write (adding, changing or deleting a record) waits on a preview card in the conversation: nothing is written until you approve it there.",
  },
};

function GoogleSection({ kind }: { kind: ConnectionKind }) {
  const meta = CONNECTION_KINDS[kind];
  const copy = GOOGLE_COPY[kind];
  const [data, setData] = useState<Connections | null>(null);
  const [result] = useState(takeOAuthResult);
  const [error, setError] = useState(result.error ?? "");

  const load = useCallback(async () => {
    try {
      setData(await api.connections());
    } catch (err) {
      setError(errorMessage(err));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const configured =
    kind === "gcal" ? data?.calendar_configured : data?.google_configured;
  const conns = data?.connections.filter((c) => c.kind === kind) ?? [];
  return (
    <>
      <PageHead
        title={meta.label}
        action={
          configured && (
            <button
              onClick={() => window.location.assign(api.connectUrl(kind))}
            >
              <Icon name="plus" size={14} />
              Connect {meta.label}
            </button>
          )
        }
      >
        {copy.intro}
      </PageHead>
      {result.connected && (
        <p className="small muted">Connected {result.connected}.</p>
      )}
      {error && <p className="error small">{error}</p>}
      {data && !configured && (
        <div className="callout">
          <Icon name={meta.icon} />
          <p>
            Not set up. Create an OAuth client (Web application) in Google Cloud
            with the {copy.api} enabled, add the redirect URI{" "}
            <code>&lt;BOT_PUBLIC_URL&gt;/api/connections/gmail/callback</code>,
            then set BOT_GOOGLE_CLIENT_ID, BOT_GOOGLE_CLIENT_SECRET and
            BOT_PUBLIC_URL on the server. docs/deploy.md has the steps.
          </p>
        </div>
      )}
      {configured && conns.length === 0 && (
        <p className="muted">
          No account connected yet. The redirect URI registered with Google must
          be <code>{data?.redirect_uri}</code>
          {kind === "gcal" &&
            " (the same one as Gmail's), and the Google Calendar API must be enabled in the same project"}
          .
        </p>
      )}
      {conns.map((c) => (
        <ConnectionCard
          key={c.id}
          connection={c}
          onChange={load}
          onError={setError}
        />
      ))}
    </>
  );
}

function ConnectionCard({
  connection: c,
  onChange,
  onError,
  onReconnect,
}: {
  connection: Connection;
  onChange: () => Promise<void>;
  onError: (msg: string) => void;
  /** Replaces the Google consent screen, for connections made with a token. */
  onReconnect?: () => void;
}) {
  const meta = CONNECTION_KINDS[c.kind];
  const copy = GOOGLE_COPY[c.kind];

  async function setAccess(grants: Connection["agents"]) {
    try {
      await api.setConnectionAgents(c.id, grants);
      await onChange();
    } catch (err) {
      onError(errorMessage(err));
    }
  }

  async function disconnect() {
    if (
      !(await confirmDialog(
        c.kind === "ezbk"
          ? `Disconnect ${meta.label} at ${c.account}? Agents lose access to it. The token stays valid in ezBookkeeping until you revoke it there.`
          : `Disconnect ${meta.label} for ${c.account}? Agents lose access to it, and the server asks Google to revoke it unless another connection uses that account.`,
        { danger: true },
      ))
    )
      return;
    try {
      await api.deleteConnection(c.id);
      await onChange();
    } catch (err) {
      onError(errorMessage(err));
    }
  }

  const ok = c.status === "ok";
  return (
    <section className="settings-section">
      <div className="computer-head">
        <span className={`presence ${ok ? "online" : "offline"}`} />
        <h2>{c.account}</h2>
        <span className="meta">
          {ok
            ? "Connected"
            : c.kind === "ezbk"
              ? "The token was refused: enter a new one"
              : "Google stopped accepting it: reconnect"}
        </span>
        <span className="spacer" />
        <button
          className={ok ? "ghost" : "primary"}
          onClick={() =>
            onReconnect
              ? onReconnect()
              : window.location.assign(api.connectUrl(c.kind, c.account))
          }
        >
          <Icon name="refresh" size={14} />
          {onReconnect ? "New token" : "Reconnect"}
        </button>
        <button className="ghost danger" onClick={() => void disconnect()}>
          Disconnect
        </button>
      </div>
      <div className="group">
        <ConnectionGrantRows
          connection={c}
          onChange={(grants) => void setAccess(grants)}
        />
      </div>
      <p className="small muted">
        {copy.usage} {copy.risk}
      </p>
    </section>
  );
}

function EzbkSection() {
  const meta = CONNECTION_KINDS.ezbk;
  const [data, setData] = useState<Connections | null>(null);
  const [error, setError] = useState("");
  const [url, setUrl] = useState("");
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState("");
  const tokenBox = useRef<HTMLInputElement>(null);

  const load = useCallback(async () => {
    try {
      setData(await api.connections());
    } catch (err) {
      setError(errorMessage(err));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function connect(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    setSaved("");
    try {
      const c = await api.connectEzbk(url.trim(), token.trim());
      setToken("");
      setUrl("");
      setSaved(c.account);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  const conns = data?.connections.filter((c) => c.kind === "ezbk") ?? [];
  return (
    <>
      <PageHead title={meta.label}>{GOOGLE_COPY.ezbk.intro}</PageHead>
      <form className="settings-section" onSubmit={(e) => void connect(e)}>
        <h2>{conns.length ? "Connect or update a server" : "Connect"}</h2>
        <label className="field">
          MCP URL
          <input
            type="url"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            placeholder="https://bk.example.com/mcp"
            required
          />
        </label>
        <label className="field">
          Token
          <input
            ref={tokenBox}
            type="password"
            autoComplete="off"
            value={token}
            onChange={(e) => setToken(e.target.value)}
            placeholder="An MCP token from ezBookkeeping's settings"
            required
          />
        </label>
        <p className="small muted">
          The server checks the token with ezBookkeeping before saving it.
          Saving a new token for a connected URL keeps its agents.
        </p>
        {error && <p className="error small">{error}</p>}
        {saved && <p className="small muted">Connected {saved}.</p>}
        <div className="actions">
          <button
            type="submit"
            className="primary"
            disabled={busy || !url.trim() || !token.trim()}
          >
            {busy ? "Checking…" : "Connect"}
          </button>
        </div>
      </form>
      {conns.map((c) => (
        <ConnectionCard
          key={c.id}
          connection={c}
          onChange={load}
          onError={setError}
          onReconnect={() => {
            setUrl(c.account);
            setToken("");
            tokenBox.current?.focus();
          }}
        />
      ))}
    </>
  );
}

function SlackSection() {
  const [status, setStatus] = useState<SlackStatus | null>(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      setStatus(await api.slack());
    } catch (err) {
      setError(errorMessage(err));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function unlink(channel: string) {
    try {
      await api.slackUnlink(channel);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <>
      <PageHead title="Slack">Talk to rooms from a Slack channel.</PageHead>
      {status && !status.enabled && (
        <div className="callout">
          <Icon name="message" />
          <p>
            Not set up. Create a Slack app from slack/manifest.yaml in the
            repository, then set BOT_SLACK_APP_TOKEN, BOT_SLACK_BOT_TOKEN and
            BOT_SLACK_OWNER_ID on the server.
          </p>
        </div>
      )}
      {status?.enabled && (
        <div className="group">
          <div className="group-row">
            <span
              className={`presence ${status.connected ? "online" : "offline"}`}
            />
            <span className="row-text">
              <span className="row-title">
                {status.connected ? "Connected" : "Connecting…"}
              </span>
              <span className="row-sub">
                In a channel or DM with the app, run{" "}
                <code>/bot link &lt;room&gt;</code>.
              </span>
            </span>
          </div>
          {status.links.map((l) => (
            <div className="group-row" key={l.channel_id}>
              <span className="row-text">
                <span className="row-title">{l.room_name || l.room_id}</span>
                <span className="row-sub mono">{l.channel_id}</span>
              </span>
              <button
                className="ghost danger"
                onClick={() => void unlink(l.channel_id)}
              >
                Unlink
              </button>
            </div>
          ))}
        </div>
      )}
      {error && <p className="error small">{error}</p>}
    </>
  );
}

function PairComputer() {
  const [code, setCode] = useState<{ code: string; expires_at: string } | null>(
    null,
  );
  const [error, setError] = useState("");
  const origin = window.location.origin;

  async function create() {
    try {
      setCode(await api.pairingCode());
      setError("");
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <section className="group">
      <div className="inline-form">
        <span className="row-text">
          <span className="row-title">Pair a computer</span>
          <span className="row-sub">
            Generate a code, then run the command on the computer.
          </span>
        </span>
        {code ? (
          <>
            <pre className="command">{`botd pair ${origin} ${code.code}`}</pre>
            <span className="row-sub">
              The code works once and expires at{" "}
              {new Date(code.expires_at).toLocaleTimeString()}. Then start it
              with <code>botd run</code>.
            </span>
          </>
        ) : (
          <div>
            <button className="primary" onClick={() => void create()}>
              Generate pairing code
            </button>
          </div>
        )}
        {error && <p className="error small">{error}</p>}
      </div>
    </section>
  );
}

function ComputerCard({
  computer: c,
  agents,
  sheet,
  onSheet,
}: {
  computer: Computer;
  agents: Agent[];
  sheet: Sheet | null;
  onSheet: (s: Sheet) => void;
}) {
  const { refresh } = useData();
  const creating = sheet?.computerId === c.id && !sheet.agentId;
  const [browserNote, setBrowserNote] = useState("");
  const [menu, setMenu] = useState(false);

  async function openBrowser() {
    setBrowserNote("Opening…");
    try {
      await api.openBrowser(c.id);
      setBrowserNote(
        `A browser window opened on ${c.name}. Sign in to sites there; every agent on this computer shares those sessions.`,
      );
    } catch (err) {
      setBrowserNote(errorMessage(err));
    }
  }

  async function rotate() {
    setMenu(false);
    if (
      !(await confirmDialog(
        `Give ${c.name} a new token? botd there saves it and the old one stops working.`,
      ))
    )
      return;
    setBrowserNote("Rotating…");
    try {
      await api.rotateToken(c.id);
      setBrowserNote("botd saved a new token; the old one no longer works.");
    } catch (err) {
      setBrowserNote(errorMessage(err));
    }
  }

  async function rename() {
    setMenu(false);
    const name = (await promptDialog("Computer name", c.name))?.trim();
    if (!name || name === c.name) return;
    await api.renameComputer(c.id, name);
    await refresh();
  }

  async function remove() {
    setMenu(false);
    if (
      !(await confirmDialog(
        `Remove ${c.name}? Its ${agents.length} agent(s) are deleted and botd there must pair again.`,
        { danger: true },
      ))
    )
      return;
    await api.deleteComputer(c.id);
    await refresh();
  }

  return (
    <section className="settings-section">
      <div className="computer-head">
        <span className={`presence ${c.online ? "online" : "offline"}`} />
        <h2>{c.name}</h2>
        <span className="meta">
          {c.online
            ? "Online"
            : c.last_seen_at
              ? `Offline · last seen ${lastSeen(c.last_seen_at)}`
              : "Never connected"}
          {c.daemon_version && ` · botd ${c.daemon_version}`}
        </span>
        <span className="spacer" />
        <button
          className="ghost"
          onClick={() => void openBrowser()}
          disabled={!c.online}
          title="Open the agents' browser on this computer to sign in to sites"
        >
          <Icon name="globe" size={14} />
          Open browser
        </button>
        <div style={{ position: "relative" }}>
          <button
            className="icon-btn"
            aria-label={`More actions for ${c.name}`}
            aria-haspopup="menu"
            aria-expanded={menu}
            onClick={() => setMenu((v) => !v)}
          >
            <Icon name="more" />
          </button>
          {menu && (
            <div className="menu" role="menu" style={{ right: 0, top: 36 }}>
              <button role="menuitem" onClick={() => void rename()}>
                <Icon name="pencil" />
                Rename
              </button>
              <button
                role="menuitem"
                onClick={() => void rotate()}
                disabled={!c.online}
              >
                <Icon name="key" />
                New token
              </button>
              <hr />
              <button
                role="menuitem"
                className="danger"
                onClick={() => void remove()}
              >
                <Icon name="trash" />
                Remove computer
              </button>
            </div>
          )}
        </div>
      </div>
      {browserNote && <p className="small muted">{browserNote}</p>}
      {c.providers.length > 0 && (
        <div className="group">
          {c.providers.map((p) => (
            <div className="group-row" key={p.name}>
              <span className="row-text">
                <span
                  className="row-title"
                  style={p.installed ? undefined : { color: "var(--fg-2)" }}
                >
                  {p.name}
                </span>
                <span
                  className="row-sub trunc"
                  title={!p.logged_in && p.error ? p.error : undefined}
                >
                  {!p.installed ? (
                    "Not installed"
                  ) : !p.logged_in ? (
                    <>
                      Not signed in. Run <code>{p.name}</code> on this computer
                      to sign in.
                    </>
                  ) : (
                    <>
                      {p.version && `${cleanVersion(p.version)} · `}
                      {p.models.length} models
                    </>
                  )}
                </span>
              </span>
              {!p.installed && INSTALL_URLS[p.name] && (
                <a
                  className="small"
                  href={INSTALL_URLS[p.name]}
                  target="_blank"
                  rel="noreferrer noopener"
                >
                  How to install
                </a>
              )}
              {p.installed && (
                <span className="actions">
                  <span className={`badge${p.logged_in ? "" : " warn"}`}>
                    {p.logged_in && (
                      <span
                        className="presence online"
                        style={{ width: 6, height: 6 }}
                      />
                    )}
                    {p.logged_in ? "Signed in" : "Signed out"}
                  </span>
                  <span
                    className={`badge${p.browser ? "" : " warn"}`}
                    title={
                      p.browser
                        ? "Its agents get the browser tools"
                        : (p.browser_missing ??
                          "Chrome was not found on this computer")
                    }
                  >
                    {p.browser ? "Browser" : "No browser"}
                  </span>
                </span>
              )}
            </div>
          ))}
        </div>
      )}
      <div className="section-head" style={{ marginTop: 8 }}>
        <h3>Agents on {c.name}</h3>
        <button
          className="primary"
          onClick={() => onSheet({ computerId: c.id })}
          aria-pressed={creating}
        >
          <Icon name="plus" size={14} />
          New agent
        </button>
      </div>
      <div className="group">
        {agents.length === 0 && (
          <div className="group-row row-sub">No agents on this computer.</div>
        )}
        {agents.map((a) => (
          <AgentRow
            key={a.id}
            agent={a}
            computer={c}
            selected={sheet?.agentId === a.id}
            onEdit={() => onSheet({ computerId: c.id, agentId: a.id })}
          />
        ))}
      </div>
    </section>
  );
}

function AgentRow({
  agent,
  computer,
  selected,
  onEdit,
}: {
  agent: Agent;
  computer: Computer;
  selected: boolean;
  onEdit: () => void;
}) {
  return (
    <button
      className={`group-row${selected ? " selected" : ""}`}
      onClick={onEdit}
      aria-label={`Edit ${agent.name}`}
      aria-pressed={selected}
    >
      {agent.system ? (
        <span className="avatar room-icon" style={{ width: 32, height: 32 }}>
          <Icon name="book" size={15} />
        </span>
      ) : (
        <AgentAvatar agent={agent} size={32} dim={!computer.online} />
      )}
      <span className="row-text">
        <span className="row-title">
          {agent.name}
          {agent.system && (
            <span className="badge" style={{ marginLeft: 8 }}>
              Librarian
            </span>
          )}
        </span>
        <span className="row-sub">
          {agent.provider}
          {agent.model ? ` · ${agent.model}` : " · provider default"}
          {agentEffort(agent) &&
            ` · ${agentEffort(agent)}${agent.effort ? "" : " (default)"}`}
          {agent.system && " · keeps the wiki, takes no chat"}
        </span>
      </span>
      <Icon name="chevronRight" className="muted" />
    </button>
  );
}

function AgentForm({
  computer,
  agent,
  onDone,
}: {
  computer: Computer;
  agent?: Agent;
  onDone: () => void;
}) {
  const { refresh } = useData();
  // An agent left on a removed provider moves to the first supported one.
  const kept = !!agent && PROVIDERS.includes(agent.provider);
  const [name, setName] = useState(agent?.name ?? "");
  const [color, setColor] = useState(
    agent ? agentColor(agent) : AGENT_COLORS[0],
  );
  const [provider, setProvider] = useState(
    kept ? agent.provider : PROVIDERS[0],
  );
  const [model, setModel] = useState(kept ? agent.model : "");
  const [effort, setEffort] = useState(agent?.effort ?? "");
  // A new agent is a chat agent until it is made the librarian or mail agent.
  const defaultEffort = agent?.default_effort || "medium";
  const [prompt, setPrompt] = useState(agent?.system_prompt ?? "");
  const [error, setError] = useState("");

  const models =
    computer.providers.find((p) => p.name === provider)?.models ?? [];

  async function save(e: React.FormEvent) {
    e.preventDefault();
    const clean = name.trim().replace(/\s+/g, " ");
    if (!/^[A-Za-z0-9]([A-Za-z0-9 _-]{0,30}[A-Za-z0-9])?$/.test(clean)) {
      setError(
        "Names are 1 to 32 letters, digits, spaces, - or _, starting and ending with a letter or digit.",
      );
      return;
    }
    const input = {
      name: clean,
      color,
      provider,
      model,
      effort,
      system_prompt: prompt,
    };
    try {
      if (agent) await api.updateAgent(agent.id, input);
      else await api.createAgent({ ...input, computer_id: computer.id });
      await refresh();
      onDone();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  async function remove() {
    if (!agent) return;
    const yes = await confirmDialog(
      `Delete ${agent.name}? Its messages in rooms stay, but its direct messages, their files and its memory are deleted.`,
      { danger: true },
    );
    if (!yes) return;
    await api.deleteAgent(agent.id);
    await refresh();
  }

  return (
    <form className="sheet-form" onSubmit={save}>
      <div className="agent-form-head">
        <AgentAvatar
          agent={{ id: agent?.id ?? "new", color, name: name || "?" }}
          size={56}
        />
        <div className="field" style={{ gap: 8 }}>
          <span>Color</span>
          <div className="swatches" role="radiogroup" aria-label="Agent color">
            {AGENT_COLORS.map((c) => (
              <button
                key={c}
                type="button"
                className="swatch"
                role="radio"
                aria-checked={color === c}
                aria-label={c}
                style={{ background: c, color: c }}
                onClick={() => setColor(c)}
              />
            ))}
          </div>
        </div>
      </div>
      <label className="field">
        Name
        <input
          value={name}
          onChange={(e) => (setName(e.target.value), setError(""))}
          placeholder="Ada"
          autoFocus
        />
      </label>
      <div className="field-row">
        <label className="field">
          Provider
          <select
            value={provider}
            onChange={(e) => (setProvider(e.target.value), setModel(""))}
          >
            {PROVIDERS.map((p) => {
              const st = computer.providers.find((x) => x.name === p);
              return (
                <option key={p} value={p}>
                  {p}
                  {!st?.installed
                    ? " (not installed)"
                    : !st.logged_in
                      ? " (not signed in)"
                      : ""}
                </option>
              );
            })}
          </select>
        </label>
        <label className="field">
          Model
          <select value={model} onChange={(e) => setModel(e.target.value)}>
            <option value="">Provider default</option>
            {models.map((m) => (
              <option key={m.id} value={m.id}>
                {m.label || m.id}
              </option>
            ))}
            {model && !models.some((m) => m.id === model) && (
              <option value={model}>{model}</option>
            )}
          </select>
        </label>
        <label className="field">
          Thinking
          <select value={effort} onChange={(e) => setEffort(e.target.value)}>
            <option value="">Default ({defaultEffort})</option>
            {EFFORTS.map((x) => (
              <option key={x} value={x}>
                {x}
              </option>
            ))}
          </select>
        </label>
      </div>
      {provider === "agy" && (
        <p className="muted">
          agy agents can read and write files and search the web, but have no
          Abbot tools: no room notes, task updates, routine state, browser or
          connections. A task's result is the agent's reply.
        </p>
      )}
      <label className="field">
        Instructions
        <textarea
          rows={4}
          value={prompt}
          onChange={(e) => setPrompt(e.target.value)}
          placeholder="What this agent is for and how it should behave."
        />
      </label>
      {error && <p className="error small">{error}</p>}
      <div className="actions">
        <button type="submit" className="primary">
          {agent ? "Save" : "Create agent"}
        </button>
        <button type="button" className="ghost" onClick={onDone}>
          Cancel
        </button>
        {agent && !agent.system && (
          <button
            type="button"
            className="ghost"
            onClick={() => navigate(memoryUrl(agent.id))}
          >
            <Icon name="book" size={14} />
            Memory
          </button>
        )}
        <span style={{ flex: 1 }} />
        {agent && (
          <button
            type="button"
            className="danger destructive"
            onClick={() => void remove()}
          >
            Delete
          </button>
        )}
      </div>
      {agent && (
        <p className="row-sub sheet-note">
          Deleting keeps {agent.name}&apos;s messages in rooms. Its direct
          messages, their files and its memory go.
        </p>
      )}
    </form>
  );
}

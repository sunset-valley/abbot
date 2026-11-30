import { useCallback, useEffect, useState } from "react";
import {
  api,
  errorMessage,
  type Agent,
  type Computer,
  type SlackStatus,
  type WikiStatus,
  type AgentUsage,
  type TurnRecord,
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
import { confirmDialog, promptDialog } from "../components/Dialog";
import { memoryUrl } from "./MemoryPage";
import { browserZone } from "./RoutinesPage";
import { navigate } from "../router";

export function SettingsPage() {
  const { computers, agents } = useData();
  return (
    <div className="settings">
      <h2>Settings</h2>
      <PairComputer />
      {computers.length === 0 && (
        <p className="muted">
          No computers yet. Pair one to create agents on it.
        </p>
      )}
      {computers.map((c) => (
        <ComputerCard
          key={c.id}
          computer={c}
          agents={agents.filter((a) => a.computer_id === c.id)}
        />
      ))}
      <NotificationsSection />
      <ActivitySection />
      <ContextSection />
      <RoutinesSection />
      <MemorySection />
      <SlackSection />
    </div>
  );
}

function NotificationsSection() {
  const [on, setOn] = useState(notificationsOn());
  if (!notificationsSupported()) return null;
  return (
    <section className="card">
      <h3>Notifications</h3>
      <label className="small">
        <input
          type="checkbox"
          checked={on}
          onChange={(e) => {
            void setNotifications(e.target.checked).then(setOn);
          }}
        />{" "}
        Notify me on this device when an agent finishes a reply while the app is
        in the background
      </label>
      {Notification.permission === "denied" && (
        <p className="muted small">
          Notifications are blocked for this site in the browser settings.
        </p>
      )}
    </section>
  );
}

function tokens(n: number) {
  return n >= 1_000_000
    ? `${(n / 1_000_000).toFixed(1)}M`
    : n >= 1000
      ? `${(n / 1000).toFixed(1)}k`
      : String(n);
}

function ActivitySection() {
  const { agents, rooms } = useData();
  const [usage, setUsage] = useState<AgentUsage[]>([]);
  const [turns, setTurns] = useState<TurnRecord[]>([]);
  const [open, setOpen] = useState(false);

  const load = useCallback(() => {
    api.usage().then(setUsage, () => undefined);
    api.turns().then(setTurns, () => undefined);
  }, []);
  useEffect(() => {
    load();
    return subscribe((e) => {
      if (e.type === "message.updated" && e.data.author_kind === "agent")
        load();
    });
  }, [load]);

  const name = (id: string) =>
    agents.find((a) => a.id === id)?.name ?? "removed agent";
  const room = (id: string) => rooms.find((r) => r.id === id)?.name ?? "";
  return (
    <section className="card">
      <h3>Usage</h3>
      {usage.length === 0 && <p className="muted small">No turns yet.</p>}
      <ul className="agent-list">
        {usage.map((u) => (
          <li key={u.agent_id}>
            <span className="small">
              <strong>{name(u.agent_id)}</strong> · {u.turns} turns
              {u.failed > 0 && ` (${u.failed} failed)`} ·{" "}
              {tokens(u.input_tokens)} in / {tokens(u.output_tokens)} out
              {u.last_at && ` · last ${new Date(u.last_at).toLocaleString()}`}
            </span>
          </li>
        ))}
      </ul>
      <button className="link small" onClick={() => setOpen((v) => !v)}>
        {open ? "Hide activity" : "Show recent activity"}
      </button>
      {open && (
        <ul className="agent-list activity-log">
          {turns.map((t) => (
            <li key={t.id}>
              <span className="small">
                {new Date(t.created_at).toLocaleString()} ·{" "}
                <strong>{name(t.agent_id)}</strong> in {room(t.room_id)} ·{" "}
                {t.status}
                {t.tools.length > 0 && ` · used ${t.tools.join(", ")}`}
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function RoutinesSection() {
  const [saved, setSaved] = useState<RoutineSettings | null>(null);
  const [tz, setTz] = useState("");
  const [budget, setBudget] = useState("");
  const [note, setNote] = useState("");

  const show = (s: RoutineSettings) => {
    setSaved(s);
    setTz(s.timezone);
    setBudget(String(s.budget));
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
        await api.saveRoutineSettings({ timezone: tz, budget: Number(budget) }),
      );
      setNote("Saved.");
    } catch (err) {
      setNote(errorMessage(err));
    }
  }

  const here = browserZone();
  const changed =
    saved !== null &&
    (saved.timezone !== tz || String(saved.budget) !== budget);
  return (
    <section className="card">
      <h3>Routines</h3>
      <p className="muted small">
        Your time zone is the default for new routines and decides when
        &ldquo;today&rdquo; starts for the budget. Once routines use the daily
        budget (input plus output tokens), further runs that day are capped.
      </p>
      <form
        className="context-form"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <label>
          Time zone
          <input value={tz} onChange={(e) => setTz(e.target.value)} />
        </label>
        {here && here !== tz && (
          <button
            type="button"
            className="link small"
            onClick={() => setTz(here)}
          >
            Use this browser&apos;s ({here})
          </button>
        )}
        <label>
          Daily token budget (0 = none)
          <input
            type="number"
            min={0}
            step={100000}
            value={budget}
            onChange={(e) => setBudget(e.target.value)}
          />
        </label>
        <div className="actions">
          <button type="submit" disabled={!changed}>
            Save
          </button>
        </div>
      </form>
      {note && <p className="small">{note}</p>}
    </section>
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
    <section className="card">
      <h3>Context</h3>
      <p className="muted small">
        Each agent keeps a session per conversation and gets only new messages
        on later replies. Once one reply&apos;s input (summed over all its model
        calls) reaches the limit, the agent starts a new session with just the
        recent messages.
      </p>
      <form
        className="context-form"
        onSubmit={(e) => {
          e.preventDefault();
          void save({ messages: Number(messages), token_limit: Number(limit) });
        }}
      >
        <label>
          Recent messages in a new session
          <input
            type="number"
            min={1}
            max={200}
            value={messages}
            onChange={(e) => setMessages(e.target.value)}
          />
        </label>
        <label>
          Start a new session after (tokens, 0 = never)
          <input
            type="number"
            min={0}
            step={1000}
            value={limit}
            onChange={(e) => setLimit(e.target.value)}
          />
        </label>
        <div className="actions">
          <button type="submit" disabled={!changed}>
            Save
          </button>
          {defaults && (
            <button
              type="button"
              className="link small"
              onClick={() => void save(defaults)}
            >
              Restore defaults ({defaults.messages} messages,{" "}
              {defaults.token_limit.toLocaleString()} tokens)
            </button>
          )}
        </div>
      </form>
      {note && <p className="small">{note}</p>}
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
    <section className="card">
      <h3>Memory</h3>
      <p className="muted small">
        The librarian turns conversations into the wiki after a room has been
        quiet for a while. Every agent can read the wiki.
      </p>
      <div className="add-member">
        <select
          value={status?.librarian_agent_id ?? ""}
          onChange={(e) => void choose(e.target.value)}
          aria-label="Librarian agent"
        >
          <option value="">No librarian (memory off)</option>
          {agents.map((a) => (
            <option key={a.id} value={a.id}>
              {a.name} ({a.provider})
            </option>
          ))}
        </select>
        <button
          onClick={() => void ingest()}
          disabled={!status?.librarian_agent_id || status.running}
        >
          {status?.running ? "Reading…" : "Remember now"}
        </button>
      </div>
      {status && (
        <div className="tidy-status small">
          <span>
            Tidy-up: {status.tidy.changed} page
            {status.tidy.changed === 1 ? "" : "s"} changed since the last one
            (starts on its own at {status.tidy.threshold}).
            {lastTidy &&
              ` Last: ${new Date(lastTidy.created_at).toLocaleString()}, ${lastTidy.status}${
                lastTidy.summary ? `: ${lastTidy.summary}` : ""
              }${lastTidy.error ? `: ${lastTidy.error}` : ""}.`}
          </span>
          <button
            className="link small"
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
      {note && <p className="small">{note}</p>}
      {status && status.jobs.length > 0 && (
        <ul className="agent-list">
          {status.jobs.slice(0, 5).map((j) => (
            <li key={j.id}>
              <span className="small">
                {new Date(j.created_at).toLocaleString()} ·{" "}
                {j.kind === "tidy"
                  ? "tidy-up"
                  : `${roomName(j.room_id)} #${j.from_seq}–${j.to_seq}`}{" "}
                · <strong>{j.status}</strong>
                {j.error && <span className="error"> · {j.error}</span>}
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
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
    <section className="card">
      <h3>Slack</h3>
      {status && !status.enabled && (
        <p className="muted small">
          Not set up. Create a Slack app from slack/manifest.yaml in the
          repository, then set BOT_SLACK_APP_TOKEN, BOT_SLACK_BOT_TOKEN and
          BOT_SLACK_OWNER_ID on the server.
        </p>
      )}
      {status?.enabled && (
        <p className="small">
          <span
            className={`presence ${status.connected ? "online" : "offline"}`}
          />{" "}
          {status.connected ? "Connected" : "Connecting…"}. In a channel or DM
          with the app, run <code>/bot link &lt;room&gt;</code>.
        </p>
      )}
      {status && status.links.length > 0 && (
        <ul className="agent-list">
          {status.links.map((l) => (
            <li key={l.channel_id}>
              <span>
                <code>{l.channel_id}</code> → {l.room_name || l.room_id}
              </span>
              <button
                className="link small danger"
                onClick={() => void unlink(l.channel_id)}
              >
                Unlink
              </button>
            </li>
          ))}
        </ul>
      )}
      {error && <p className="error small">{error}</p>}
    </section>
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
    <section className="card">
      <h3>Pair a computer</h3>
      <p className="muted small">
        Agents run on your computers through botd. Generate a code, then run the
        command on the computer.
      </p>
      {code ? (
        <>
          <pre className="command">{`botd pair ${origin} ${code.code}`}</pre>
          <p className="muted small">
            The code works once and expires at{" "}
            {new Date(code.expires_at).toLocaleTimeString()}. Then start it with{" "}
            <code>botd run</code>.
          </p>
        </>
      ) : (
        <button onClick={() => void create()}>Generate pairing code</button>
      )}
      {error && <p className="error small">{error}</p>}
    </section>
  );
}

function ComputerCard({
  computer: c,
  agents,
}: {
  computer: Computer;
  agents: Agent[];
}) {
  const { refresh } = useData();
  const [creating, setCreating] = useState(false);
  const [browserNote, setBrowserNote] = useState("");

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
    const name = (await promptDialog("Computer name", c.name))?.trim();
    if (!name || name === c.name) return;
    await api.renameComputer(c.id, name);
    await refresh();
  }

  async function remove() {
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
    <section className="card">
      <header className="card-head">
        <h3>
          <span className={`presence ${c.online ? "online" : "offline"}`} />{" "}
          {c.name}
        </h3>
        <div className="actions">
          <button
            className="link small"
            onClick={() => void openBrowser()}
            disabled={!c.online}
            title="Open the agents' browser on this computer to sign in to sites"
          >
            Open browser
          </button>
          <button className="link small" onClick={() => void rename()}>
            Rename
          </button>
          <button
            className="link small"
            onClick={() => void rotate()}
            disabled={!c.online}
            title="Replace this computer's token"
          >
            New token
          </button>
          <button className="link small danger" onClick={() => void remove()}>
            Remove
          </button>
        </div>
      </header>
      <p className="muted small">
        {c.online
          ? "Online"
          : c.last_seen_at
            ? `Offline · last seen ${new Date(c.last_seen_at).toLocaleString()}`
            : "Never connected"}
        {c.daemon_version && ` · botd ${c.daemon_version}`}
      </p>
      {browserNote && <p className="small">{browserNote}</p>}
      <ul className="providers">
        {c.providers.map((p) => (
          <li key={p.name}>
            <strong>{p.name}</strong>{" "}
            <span className="muted small">
              {!p.installed
                ? "not installed"
                : p.logged_in
                  ? `${p.version ?? ""} · ${p.models.length} models`
                  : (p.error ?? "not signed in")}
              {p.installed &&
                (p.browser
                  ? " · browser"
                  : ` · no browser (${p.browser_missing ?? "unknown reason"})`)}
            </span>
          </li>
        ))}
      </ul>
      <h4>Agents</h4>
      {agents.length === 0 && !creating && (
        <p className="muted small">No agents on this computer.</p>
      )}
      <ul className="agent-list">
        {agents.map((a) => (
          <AgentRow key={a.id} agent={a} computer={c} />
        ))}
      </ul>
      {creating ? (
        <AgentForm computer={c} onDone={() => setCreating(false)} />
      ) : (
        <button onClick={() => setCreating(true)}>New agent</button>
      )}
    </section>
  );
}

function AgentRow({ agent, computer }: { agent: Agent; computer: Computer }) {
  const { refresh } = useData();
  const [editing, setEditing] = useState(false);
  if (editing)
    return (
      <AgentForm
        computer={computer}
        agent={agent}
        onDone={() => setEditing(false)}
      />
    );
  return (
    <li className="agent-row">
      <div>
        <strong>
          {agent.avatar && <span className="avatar">{agent.avatar}</span>}
          {agent.name}
        </strong>{" "}
        <span className="muted small">
          {agent.provider}
          {agent.model && ` · ${agent.model}`}
          {agent.system && " · librarian (no chat)"}
        </span>
      </div>
      <div className="actions">
        <button className="link small" onClick={() => setEditing(true)}>
          Edit
        </button>
        {!agent.system && (
          <a
            className="link small"
            href={memoryUrl(agent.id)}
            onClick={(e) => {
              e.preventDefault();
              navigate(memoryUrl(agent.id));
            }}
          >
            Memory
          </a>
        )}
        <button
          className="link small danger"
          onClick={() => {
            void confirmDialog(
              `Delete ${agent.name}? Its messages in rooms stay, but its direct messages, their files and its memory are deleted.`,
              { danger: true },
            ).then((yes) => {
              if (yes) void api.deleteAgent(agent.id).then(refresh);
            });
          }}
        >
          Delete
        </button>
      </div>
    </li>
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
  const usable = computer.providers.filter((p) => p.installed);
  const [name, setName] = useState(agent?.name ?? "");
  const [avatar, setAvatar] = useState(agent?.avatar ?? "");
  const [provider, setProvider] = useState(
    agent?.provider ?? usable[0]?.name ?? "agy",
  );
  const [model, setModel] = useState(agent?.model ?? "");
  const [prompt, setPrompt] = useState(agent?.system_prompt ?? "");
  const [error, setError] = useState("");
  const models =
    computer.providers.find((p) => p.name === provider)?.models ?? [];

  async function save(e: React.FormEvent) {
    e.preventDefault();
    if (!/^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$/.test(name)) {
      setError(
        "Names are 1 to 32 letters, digits, - or _, starting with a letter or digit.",
      );
      return;
    }
    const input = { name, avatar, provider, model, system_prompt: prompt };
    try {
      if (agent) await api.updateAgent(agent.id, input);
      else await api.createAgent({ ...input, computer_id: computer.id });
      await refresh();
      onDone();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <form className="agent-form" onSubmit={save}>
      <div className="row">
        <label>
          Name
          <input
            value={name}
            onChange={(e) => (setName(e.target.value), setError(""))}
            placeholder="Ada"
            autoFocus
          />
        </label>
        <label className="narrow">
          Avatar
          <input
            value={avatar}
            onChange={(e) => setAvatar(e.target.value)}
            placeholder="🤖"
            maxLength={8}
          />
        </label>
      </div>
      <div className="row">
        <label>
          Provider
          <select
            value={provider}
            onChange={(e) => (setProvider(e.target.value), setModel(""))}
          >
            {["agy", "claude", "codex", "opencode"].map((p) => {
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
        <label>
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
      </div>
      <label>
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
        <button type="submit">{agent ? "Save" : "Create agent"}</button>
        <button type="button" className="link" onClick={onDone}>
          Cancel
        </button>
      </div>
    </form>
  );
}

import { Fragment, useCallback, useEffect, useState } from "react";
import { agentModelLabel, api, errorMessage, type Agent } from "../api";
import { useData } from "../data";
import { subscribe } from "../events";
import { BrowserView } from "./BrowserView";
import { memoryUrl } from "../pages/MemoryPage";
import { navigate } from "../router";
import { AgentAvatar } from "./Avatar";
import { AgentConnections, useConnections } from "./AgentConnections";
import { Icon } from "./Icon";
import { AgentContextBlock, useRoomContext } from "./RoomContext";

export function RoomMembers({
  roomId,
  members,
  onChange,
  fixed,
  working,
  loadError,
  onRetry,
}: {
  roomId: string;
  members: Agent[];
  /** Agents replying right now. */
  working: Set<string>;
  onChange: (agents: Agent[]) => void;
  /** A DM: its one agent cannot be removed and no one can be added. */
  fixed?: boolean;
  /** Why the room's agents could not be loaded, if they could not. */
  loadError?: string;
  /** Load the room's agents again. */
  onRetry?: () => void;
}) {
  const { agents, computers } = useData();
  const [pick, setPick] = useState("");
  const [error, setError] = useState("");
  const [viewing, setViewing] = useState<Agent | null>(null);
  const [browsers, setBrowsers] = useState<Record<string, boolean>>({});
  // In a room every agent starts folded; a DM's one agent is always open.
  const [open, setOpen] = useState<Set<string>>(new Set());
  const ctx = useRoomContext(roomId, members.length);
  const conns = useConnections();
  const limit = ctx.settings?.token_limit ?? 0;
  const isOpen = (id: string) => fixed || open.has(id);
  const toggle = (id: string) =>
    setOpen((old) => {
      const next = new Set(old);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  // The live view is offered only while the agent Chrome has a page open.
  // A reply that used the browser, or a computer coming online, can change
  // that, so recheck after replies and now and then.
  const checkBrowsers = useCallback(() => {
    api.roomBrowsers(roomId).then(
      (next) =>
        setBrowsers((old) =>
          JSON.stringify(old) === JSON.stringify(next) ? old : next,
        ),
      () => undefined,
    );
  }, [roomId]);

  useEffect(() => {
    checkBrowsers();
    let timer = 0;
    const later = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(checkBrowsers, 1000);
    };
    const off = subscribe((e) => {
      if (e.type === "ready" || e.type === "computer.updated") later();
      if (e.type === "message.updated" && e.data.room_id === roomId) later();
    });
    const every = window.setInterval(checkBrowsers, 30_000);
    return () => {
      window.clearTimeout(timer);
      window.clearInterval(every);
      off();
    };
  }, [roomId, checkBrowsers, members.length]);
  const candidates = agents.filter(
    (a) => !a.system && !members.some((m) => m.id === a.id),
  );
  const computer = (id: string) => computers.find((c) => c.id === id);

  async function add() {
    if (!pick) {
      setError("Choose an agent to add.");
      return;
    }
    try {
      await api.addRoomAgent(roomId, pick);
      onChange(await api.roomAgents(roomId));
      setPick("");
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  async function remove(agentId: string) {
    try {
      await api.removeRoomAgent(roomId, agentId);
      onChange(members.filter((m) => m.id !== agentId));
      setError("");
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  // The panel loads from three places; when the server is down they all fail
  // the same way, so show one notice rather than one line per load.
  const failed = [loadError, ctx.error, conns.error].filter(
    (e): e is string => !!e,
  );
  const retry = () => {
    onRetry?.();
    void ctx.reload();
    void conns.reload();
  };

  const addPicker = (
    <div className="add-member">
      <select
        value={pick}
        onChange={(e) => {
          setPick(e.target.value);
          setError("");
        }}
        aria-label="Agent to add"
      >
        <option value="">Add an agent…</option>
        {candidates.map((a) => (
          <option key={a.id} value={a.id}>
            {a.name} ({computer(a.computer_id)?.name ?? "?"})
          </option>
        ))}
      </select>
      <button onClick={() => void add()}>
        <Icon name="plus" size={14} />
        Add
      </button>
    </div>
  );
  // Nothing to list, and the list itself loaded: show what to do next.
  const empty = members.length === 0 && !loadError;

  return (
    <section className="panel-section members">
      {!empty && (
        <div className="section-head">
          <h3>{fixed ? "Agent" : "Agents in this room"}</h3>
        </div>
      )}
      {failed.length > 0 && (
        <div className="notice load-failed" role="alert">
          <span className="row-text">
            <span className="notice-text">{loadFailedTitle(failed)}</span>
            <span className="row-sub">
              Some details may be missing or out of date.
            </span>
          </span>
          <button className="ghost small" onClick={retry}>
            Retry
          </button>
        </div>
      )}
      {members.length === 0 ? (
        empty && (
          <div className="members-empty">
            <span className="empty-icon">
              <Icon name="bot" size={20} />
            </span>
            <span className="members-empty-title">No agents yet</span>
            <p className="row-sub">
              {candidates.length > 0
                ? "Add an agent, then write @name in the chat to ask it."
                : "Agents run on your computers. Create one in Settings, then add it here."}
            </p>
            {candidates.length > 0 ? (
              addPicker
            ) : (
              <button onClick={() => navigate("/settings")}>
                <Icon name="plus" size={14} />
                Create an agent
              </button>
            )}
            {error && <p className="error small">{error}</p>}
          </div>
        )
      ) : (
        <div className="group">
          {members.map((a) => {
            const c = computer(a.computer_id);
            const busy = working.has(a.id);
            const expanded = isOpen(a.id);
            const record = ctx.agents.find((x) => x.agent_id === a.id);
            return (
              <Fragment key={a.id}>
                <div
                  className={`group-row agent-row${fixed ? "" : " foldable"}`}
                  onClick={fixed ? undefined : () => toggle(a.id)}
                >
                  {!fixed && (
                    <button
                      className="icon-btn fold"
                      onClick={(e) => {
                        e.stopPropagation();
                        toggle(a.id);
                      }}
                      aria-expanded={expanded}
                      aria-label={`${expanded ? "Hide" : "Show"} ${a.name}'s details`}
                    >
                      <Icon
                        name={expanded ? "chevronDown" : "chevronRight"}
                        size={14}
                      />
                    </button>
                  )}
                  <AgentAvatar agent={a} size={32} dim={!c?.online} />
                  <span className="row-text">
                    <span className="row-title">{a.name}</span>
                    <span className="row-sub trunc">
                      {a.provider}
                      {agentModelLabel(a) && ` · ${agentModelLabel(a)}`} ·{" "}
                      {c?.name ?? "unknown computer"}
                    </span>
                  </span>
                  <span className={`status${busy ? " working" : ""}`}>
                    <span
                      className={`presence ${c?.online ? "online" : "offline"}`}
                    />
                    {!c?.online ? "Offline" : busy ? "Working" : "Idle"}
                  </span>
                  {c?.online && browsers[a.id] && (
                    <button
                      className="icon-btn"
                      onClick={(e) => {
                        e.stopPropagation();
                        setViewing(a);
                      }}
                      aria-label={`Watch ${a.name}'s browser`}
                      title="Watch the agent Chrome on this computer live (agents of one computer share it)"
                    >
                      <Icon name="globe" />
                    </button>
                  )}
                  {!fixed && (
                    <button
                      className="icon-btn"
                      onClick={(e) => {
                        e.stopPropagation();
                        void remove(a.id);
                      }}
                      aria-label={`Remove ${a.name}`}
                      title={`Remove ${a.name} from the room`}
                    >
                      <Icon name="x" />
                    </button>
                  )}
                </div>
                {expanded && (
                  <div className="group-extra agent-detail">
                    <AgentContextBlock
                      c={record}
                      name={a.name}
                      limit={limit}
                      messages={ctx.settings?.messages}
                      onReset={() => void ctx.reset(a.id)}
                    />
                    <AgentConnections
                      agentId={a.id}
                      agentName={a.name}
                      data={conns.data}
                      onSetAccess={(conn, id, access) =>
                        void conns.setAccess(conn, id, access)
                      }
                    />
                    <div className="section-head small">
                      <span className="row-text">
                        <span className="detail-title">Memory</span>
                        <span className="row-sub">
                          What {a.name} keeps in its own notes
                        </span>
                      </span>
                      <button
                        className="ghost small"
                        onClick={() => navigate(memoryUrl(a.id))}
                      >
                        <Icon name="book" size={14} />
                        Open
                      </button>
                    </div>
                  </div>
                )}
              </Fragment>
            );
          })}
        </div>
      )}
      {!fixed && !empty && candidates.length > 0 && addPicker}
      {error && !empty && <p className="error small">{error}</p>}
      {viewing && (
        <BrowserView agent={viewing} onClose={() => setViewing(null)} />
      )}
    </section>
  );
}

/** A plain sentence for a failed load; the browser's fetch errors say little. */
export function loadFailedTitle(errors: string[]): string {
  const offline = errors.every((e) =>
    /failed to fetch|load failed|networkerror|network request failed/i.test(e),
  );
  if (offline) return "Can't reach the server.";
  return errors.length === 1 ? errors[0] : "Couldn't load everything.";
}

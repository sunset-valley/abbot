import { useCallback, useEffect, useState } from "react";
import { api, errorMessage, type Agent } from "../api";
import { useData } from "../data";
import { subscribe } from "../events";
import { BrowserView } from "./BrowserView";
import { memoryUrl } from "../pages/MemoryPage";
import { navigate } from "../router";
import { AgentAvatar } from "./Avatar";
import { Icon } from "./Icon";

export function RoomMembers({
  roomId,
  members,
  onChange,
  fixed,
  working,
}: {
  roomId: string;
  members: Agent[];
  /** Agents replying right now. */
  working: Set<string>;
  onChange: (agents: Agent[]) => void;
  /** A DM: its one agent cannot be removed and no one can be added. */
  fixed?: boolean;
}) {
  const { agents, computers } = useData();
  const [pick, setPick] = useState("");
  const [error, setError] = useState("");
  const [viewing, setViewing] = useState<Agent | null>(null);
  const [browsers, setBrowsers] = useState<Record<string, boolean>>({});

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
    await api.removeRoomAgent(roomId, agentId);
    onChange(members.filter((m) => m.id !== agentId));
  }

  return (
    <section className="panel-section members">
      <div className="section-head">
        <h3>{fixed ? "Agent" : "Agents in this room"}</h3>
      </div>
      {members.length === 0 ? (
        <p className="row-sub" style={{ margin: 0 }}>
          No agents in this room yet.
        </p>
      ) : (
        <div className="group">
          {members.map((a) => {
            const c = computer(a.computer_id);
            const busy = working.has(a.id);
            return (
              <div className="group-row" key={a.id}>
                <AgentAvatar agent={a} size={32} dim={!c?.online} />
                <span className="row-text">
                  <span className="row-title">{a.name}</span>
                  <span className="row-sub trunc">
                    {a.provider}
                    {a.model && ` · ${a.model}`} ·{" "}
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
                    onClick={() => setViewing(a)}
                    aria-label={`Watch ${a.name}'s browser`}
                    title="Watch the agent Chrome on this computer live (agents of one computer share it)"
                  >
                    <Icon name="globe" />
                  </button>
                )}
                <button
                  className="icon-btn"
                  onClick={() => navigate(memoryUrl(a.id))}
                  aria-label={`${a.name}'s memory`}
                  title={`What ${a.name} keeps in its own memory`}
                >
                  <Icon name="book" />
                </button>
                {!fixed && (
                  <button
                    className="icon-btn"
                    onClick={() => void remove(a.id)}
                    aria-label={`Remove ${a.name}`}
                    title={`Remove ${a.name} from the room`}
                  >
                    <Icon name="x" />
                  </button>
                )}
              </div>
            );
          })}
        </div>
      )}
      {fixed ? null : candidates.length > 0 ? (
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
      ) : (
        agents.length === 0 && (
          <p className="row-sub" style={{ margin: 0 }}>
            Create agents in Settings.
          </p>
        )
      )}
      {error && <p className="error small">{error}</p>}
      {viewing && (
        <BrowserView agent={viewing} onClose={() => setViewing(null)} />
      )}
    </section>
  );
}

import { useCallback, useEffect, useState } from "react";
import {
  api,
  errorMessage,
  type Connection,
  type ConnectionAccess,
  type Connections,
} from "../api";
import { subscribe } from "../events";
import { navigate } from "../router";
import { Icon } from "./Icon";

export const ACCESS_LABELS: Record<ConnectionAccess | "", string> = {
  "": "No access",
  read: "Read",
  write: "Read, send & organize",
};

/** The owner's connections, loaded once for every agent in the panel. */
export function useConnections() {
  const [data, setData] = useState<Connections | null>(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      setData(await api.connections());
      setError("");
    } catch (err) {
      setError(errorMessage(err));
    }
  }, []);

  useEffect(() => {
    void load();
    // Grants can change in Settings or another tab; there is no event for
    // them, so recheck when the page comes back.
    const onFocus = () => void load();
    window.addEventListener("focus", onFocus);
    const off = subscribe((e) => {
      if (e.type === "ready") void load();
    });
    return () => {
      window.removeEventListener("focus", onFocus);
      off();
    };
  }, [load]);

  const setAccess = useCallback(
    async (c: Connection, agentId: string, access: ConnectionAccess | "") => {
      const grants = c.agents.filter((g) => g.agent_id !== agentId);
      if (access) grants.push({ agent_id: agentId, access });
      try {
        await api.setConnectionAgents(c.id, grants);
        await load();
      } catch (err) {
        setError(errorMessage(err));
      }
    },
    [load],
  );

  return { data, error, setAccess };
}

/** Which of the owner's accounts one agent may use, and how. */
export function AgentConnections({
  agentId,
  agentName,
  data,
  onSetAccess,
}: {
  agentId: string;
  agentName: string;
  data: Connections | null;
  onSetAccess: (
    c: Connection,
    agentId: string,
    access: ConnectionAccess | "",
  ) => void;
}) {
  const conns = data?.connections ?? [];
  return (
    <div className="agent-connections">
      <div className="section-head small">
        <span className="detail-title">Connections</span>
        <button
          className="ghost small"
          onClick={() => navigate("/settings/gmail")}
          title="Connect, reconnect or disconnect accounts"
        >
          Manage
        </button>
      </div>
      {data && conns.length === 0 && (
        <span className="row-sub">
          {data.google_configured
            ? "No accounts connected yet. Connect Gmail in Settings to give it to agents."
            : "Gmail isn't set up on the server yet. Settings → Gmail has the steps."}
        </span>
      )}
      {conns.map((c) => {
        const access =
          c.agents.find((g) => g.agent_id === agentId)?.access ?? "";
        const ok = c.status === "ok";
        return (
          <div className="conn-row" key={c.id}>
            <Icon name="mail" size={16} />
            <span className="row-text">
              <span className="trunc">{c.account}</span>
              {!ok && (
                <span className="row-sub warn-text">Needs reconnecting</span>
              )}
            </span>
            <select
              value={access}
              onChange={(e) =>
                onSetAccess(c, agentId, e.target.value as ConnectionAccess | "")
              }
              aria-label={`${agentName}'s access to ${c.account}`}
            >
              {(["", "read", "write"] as const).map((v) => (
                <option key={v} value={v}>
                  {ACCESS_LABELS[v]}
                </option>
              ))}
            </select>
          </div>
        );
      })}
    </div>
  );
}

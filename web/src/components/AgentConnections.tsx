import { useCallback, useEffect, useState } from "react";
import {
  api,
  errorMessage,
  type Connection,
  type ConnectionAccess,
  type ConnectionKind,
  type Connections,
} from "../api";
import { useData } from "../data";
import { subscribe } from "../events";
import { AgentAvatar } from "./Avatar";
import { navigate } from "../router";
import { Icon, type IconName } from "./Icon";

/** How each kind of connection is named and shown. */
export const CONNECTION_KINDS: Record<
  ConnectionKind,
  {
    label: string;
    icon: IconName;
    path: string;
    access: Record<ConnectionAccess | "", string>;
    /** The levels to offer, when not all of ACCESS_LEVELS. */
    levels?: readonly (ConnectionAccess | "")[];
  }
> = {
  gmail: {
    label: "Gmail",
    icon: "mail",
    path: "/settings/gmail",
    access: { "": "No access", read: "Read", write: "Read & send" },
  },
  gcal: {
    label: "Google Calendar",
    icon: "calendar",
    path: "/settings/calendar",
    access: { "": "No access", read: "Read", write: "Read & edit" },
  },
  ezbk: {
    label: "ezBookkeeping",
    icon: "wallet",
    path: "/settings/ezbookkeeping",
    // Every write waits for the owner's approval, so one level is enough;
    // a write grant from before works the same.
    access: {
      "": "No access",
      read: "Read & record (after approval)",
      write: "Read & record (after approval)",
    },
    levels: ["", "read"],
  },
};

export const ACCESS_LEVELS = ["", "read", "write"] as const;

/** The access levels to offer for a kind, and how a grant shows among them. */
export function accessLevels(kind: ConnectionKind) {
  return CONNECTION_KINDS[kind].levels ?? ACCESS_LEVELS;
}

export function shownAccess(
  kind: ConnectionKind,
  access: ConnectionAccess | "",
): ConnectionAccess | "" {
  const levels = accessLevels(kind);
  return levels.includes(access) ? access : access ? "read" : "";
}

/**
 * One row per agent with its access to a connection. onChange gets the
 * connection's whole grant list, other agents' grants kept.
 */
export function ConnectionGrantRows({
  connection: c,
  onChange,
}: {
  connection: Connection;
  onChange: (grants: Connection["agents"]) => void;
}) {
  const { agents } = useData();
  const people = agents.filter((a) => !a.system);
  const meta = CONNECTION_KINDS[c.kind];
  if (people.length === 0)
    return (
      <div className="group-row">
        <span className="row-text muted">No agents yet.</span>
      </div>
    );
  return (
    <>
      {people.map((a) => {
        const access = c.agents.find((g) => g.agent_id === a.id)?.access ?? "";
        return (
          <div className="group-row" key={a.id}>
            <AgentAvatar agent={a} size={24} />
            <span className="row-text">
              <span className="row-title">{a.name}</span>
            </span>
            <select
              className="grant-select"
              value={shownAccess(c.kind, access)}
              onChange={(e) => {
                const v = e.target.value as ConnectionAccess | "";
                const grants = c.agents.filter((g) => g.agent_id !== a.id);
                if (v) grants.push({ agent_id: a.id, access: v });
                onChange(grants);
              }}
              aria-label={`${a.name}'s access to ${meta.label} of ${c.account}`}
            >
              {accessLevels(c.kind).map((v) => (
                <option key={v} value={v}>
                  {meta.access[v]}
                </option>
              ))}
            </select>
          </div>
        );
      })}
    </>
  );
}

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

  return { data, error, setAccess, reload: load };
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
  // Manage opens the page of the only kind connected, else Gmail's.
  const kinds = new Set(conns.map((c) => c.kind));
  const managePath =
    kinds.size === 1 ? CONNECTION_KINDS[[...kinds][0]].path : "/settings/gmail";
  return (
    <div className="agent-connections">
      <div className="section-head small">
        <span className="detail-title">Connections</span>
        <button
          className="ghost small"
          onClick={() => navigate(managePath)}
          title="Connect, reconnect or disconnect accounts"
        >
          Manage
        </button>
      </div>
      {data && conns.length === 0 && (
        <span className="row-sub">
          {data.google_configured
            ? "No accounts connected yet. Connect Gmail or Google Calendar in Settings to give them to agents."
            : "Google isn't set up on the server yet. Settings → Gmail has the steps."}
        </span>
      )}
      {conns.map((c) => {
        const access =
          c.agents.find((g) => g.agent_id === agentId)?.access ?? "";
        const ok = c.status === "ok";
        const kind = CONNECTION_KINDS[c.kind];
        return (
          <div className="conn-row" key={c.id}>
            <span className="conn-icon">
              <Icon name={kind.icon} size={15} />
            </span>
            <span className="row-text">
              <span className="conn-kind">{kind.label}</span>
              <span
                className={`row-sub trunc${ok ? "" : " warn-text"}`}
                title={c.account}
              >
                {ok ? c.account : `Needs reconnecting · ${c.account}`}
              </span>
            </span>
            <span className={`conn-access${access ? " on" : ""}`}>
              <select
                value={shownAccess(c.kind, access)}
                onChange={(e) =>
                  onSetAccess(
                    c,
                    agentId,
                    e.target.value as ConnectionAccess | "",
                  )
                }
                aria-label={`${agentName}'s access to ${kind.label} of ${c.account}`}
              >
                {accessLevels(c.kind).map((v) => (
                  <option key={v} value={v}>
                    {kind.access[v]}
                  </option>
                ))}
              </select>
              <Icon name="chevronDown" size={13} />
            </span>
          </div>
        );
      })}
    </div>
  );
}

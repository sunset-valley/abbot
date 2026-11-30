import { useMemo } from "react";
import { memoryApi } from "../api";
import { useData } from "../data";
import { Pages, type PageSpace } from "./WikiPage";

export const memoryUrl = (agentId: string, path = "") =>
  `/agents/${encodeURIComponent(agentId)}/memory` +
  (path ? "/" + path.split("/").map(encodeURIComponent).join("/") : "");

/** One agent's own memory: notes it writes during its turns. */
export function MemoryPage({
  agentId,
  path,
}: {
  agentId: string;
  path: string;
}) {
  const { agents, loaded } = useData();
  const agent = agents.find((a) => a.id === agentId);
  const name = agent?.name ?? "";
  const space = useMemo<PageSpace>(
    () => ({
      title: `${name}'s memory`,
      searchLabel: `${name}'s memory`,
      api: memoryApi(agentId),
      url: (p) => memoryUrl(agentId, p),
      writer: name,
      empty: `${name} has not written anything yet. It writes here during its turns what it wants to remember in later conversations: your preferences for its kind of work, its lessons and notes. Only ${name} is given these pages.`,
      changed: (e) =>
        e.type === "memory.changed" && e.data.agent_id === agentId,
    }),
    [agentId, name],
  );
  if (!agent)
    return (
      <p className="center muted">{loaded ? "No such agent." : "Loading…"}</p>
    );
  return <Pages key={agentId} path={path} space={space} />;
}

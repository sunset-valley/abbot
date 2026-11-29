import { useEffect, useState } from "react";
import { fetchHealth, type Health } from "./health";

type State =
  | { kind: "loading" }
  | { kind: "ok"; health: Health }
  | { kind: "error"; message: string };

export function App() {
  const [state, setState] = useState<State>({ kind: "loading" });

  useEffect(() => {
    const controller = new AbortController();
    fetchHealth(controller.signal)
      .then((health) => setState({ kind: "ok", health }))
      .catch((err: unknown) => {
        if (controller.signal.aborted) return;
        setState({
          kind: "error",
          message: err instanceof Error ? err.message : String(err),
        });
      });
    return () => controller.abort();
  }, []);

  return (
    <main className="shell">
      <h1>Bot</h1>
      <p className="status" data-state={state.kind} role="status">
        {state.kind === "loading" && "Checking server…"}
        {state.kind === "ok" && `Server healthy · ${state.health.version}`}
        {state.kind === "error" && `Server unavailable: ${state.message}`}
      </p>
    </main>
  );
}

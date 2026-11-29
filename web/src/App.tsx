import { useEffect, useState } from "react";
import { ApiError, api, errorMessage } from "./api";
import { DataProvider } from "./data";
import { Login } from "./pages/Login";
import { RoomPage } from "./pages/RoomPage";
import { SettingsPage } from "./pages/SettingsPage";
import { WikiPage } from "./pages/WikiPage";
import { Sidebar } from "./components/Sidebar";
import { useRoute } from "./router";

type Auth = "checking" | "signed_out" | "signed_in" | { error: string };

export function App() {
  const [auth, setAuth] = useState<Auth>("checking");

  useEffect(() => {
    api
      .session()
      .then(() => setAuth("signed_in"))
      .catch((err: unknown) =>
        setAuth(
          err instanceof ApiError && err.status === 401
            ? "signed_out"
            : { error: errorMessage(err) },
        ),
      );
  }, []);

  if (auth === "checking") return <p className="center muted">Loading…</p>;
  if (typeof auth === "object")
    return <p className="center error">Server unavailable: {auth.error}</p>;
  if (auth === "signed_out")
    return <Login onSignedIn={() => setAuth("signed_in")} />;
  return (
    <DataProvider>
      <Shell onSignedOut={() => setAuth("signed_out")} />
    </DataProvider>
  );
}

function Shell({ onSignedOut }: { onSignedOut: () => void }) {
  const route = useRoute();
  return (
    <div className="shell">
      <Sidebar route={route} onSignedOut={onSignedOut} />
      <main className="main">
        {route.name === "room" && <RoomPage key={route.id} roomId={route.id} />}
        {route.name === "settings" && <SettingsPage />}
        {route.name === "wiki" && <WikiPage path={route.path} />}
        {route.name === "home" && <Home />}
      </main>
    </div>
  );
}

function Home() {
  return (
    <div className="empty">
      <h2>Pick a room</h2>
      <p className="muted">
        Create a room in the sidebar, add agents to it, and @mention an agent to
        get a reply. Pair a computer and create agents in Settings.
      </p>
    </div>
  );
}

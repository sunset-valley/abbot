import { useEffect, useState } from "react";
import { ApiError, api, errorMessage } from "./api";
import { DataProvider } from "./data";
import { Login } from "./pages/Login";
import { RoomPage } from "./pages/RoomPage";
import { SettingsPage } from "./pages/SettingsPage";
import { WikiPage } from "./pages/WikiPage";
import { MemoryPage } from "./pages/MemoryPage";
import { SearchPage } from "./pages/SearchPage";
import { useReplyNotifications } from "./notify";
import { Sidebar } from "./components/Sidebar";
import { RoutinesPage } from "./pages/RoutinesPage";
import { useRoute } from "./router";
import { DialogHost } from "./components/Dialog";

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
      <DialogHost />
    </DataProvider>
  );
}

function Shell({ onSignedOut }: { onSignedOut: () => void }) {
  const route = useRoute();
  const [navOpen, setNavOpen] = useState(false);
  useReplyNotifications();
  // Close the phone drawer whenever the screen changes.
  const where = JSON.stringify(route);
  useEffect(() => setNavOpen(false), [where]);
  return (
    <div className={`shell ${navOpen ? "nav-open" : ""}`}>
      <header className="topbar">
        <button
          className="link"
          onClick={() => setNavOpen((v) => !v)}
          aria-label="Menu"
          aria-expanded={navOpen}
        >
          ☰
        </button>
        <strong>Bot</strong>
      </header>
      <Sidebar route={route} onSignedOut={onSignedOut} />
      {navOpen && <div className="scrim" onClick={() => setNavOpen(false)} />}
      <main className="main">
        {route.name === "room" && <RoomPage key={route.id} roomId={route.id} />}
        {route.name === "settings" && <SettingsPage />}
        {route.name === "wiki" && <WikiPage path={route.path} />}
        {route.name === "memory" && (
          <MemoryPage agentId={route.agentId} path={route.path} />
        )}
        {route.name === "search" && <SearchPage q={route.q} />}
        {route.name === "routines" && <RoutinesPage roomId={route.roomId} />}
        {route.name === "home" && <Home />}
      </main>
    </div>
  );
}

function Home() {
  return (
    <div className="empty">
      <h2>Pick a conversation</h2>
      <p className="muted">
        Open an agent under Direct messages to talk to it one to one, or create
        a room, add agents, and @mention one to get a reply. Pair a computer and
        create agents in Settings.
      </p>
    </div>
  );
}

import { useEffect, useRef, useState } from "react";
import { ApiError, api, errorMessage } from "./api";
import { DataProvider, useData } from "./data";
import { lastRoomId } from "./roomView";
import { Login } from "./pages/Login";
import { RoomPage } from "./pages/RoomPage";
import { SettingsPage } from "./pages/SettingsPage";
import { SearchPage } from "./pages/SearchPage";
import { MailPage } from "./pages/MailPage";
import { useReplyNotifications } from "./notify";
import { Sidebar } from "./components/Sidebar";
import { navigate, useRoute } from "./router";
import { Icon } from "./components/Icon";
import { Palette } from "./components/Palette";
import { DialogHost } from "./components/Dialog";
import { browserZone } from "./time";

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
  const [palette, setPalette] = useState(false);
  const { rooms, loaded } = useData();
  useReplyNotifications();
  // Routine times follow the browser's zone unless the owner fixed one.
  useEffect(() => {
    const tz = browserZone();
    if (tz) api.reportBrowserZone(tz).catch(() => {});
  }, []);
  // Opening the app on its home screen resumes the last conversation.
  const resumed = useRef(false);
  const resumeId = resumed.current ? null : lastRoomId();
  useEffect(() => {
    if (resumed.current || !loaded) return;
    resumed.current = true;
    if (
      route.name === "home" &&
      resumeId &&
      rooms.some((r) => r.id === resumeId)
    )
      navigate(`/rooms/${encodeURIComponent(resumeId)}`, { replace: true });
  }, [loaded, route.name, resumeId, rooms]);
  // Close the phone drawer whenever the screen changes.
  const where = JSON.stringify(route);
  useEffect(() => setNavOpen(false), [where]);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPalette((v) => !v);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  return (
    <div
      className={`shell${navOpen ? " nav-open" : ""}${["settings", "wiki", "memory", "routines", "apps"].includes(route.name) ? " settings-mode" : ""}`}
    >
      <header className="topbar">
        <button
          className="icon-btn"
          onClick={() => setNavOpen((v) => !v)}
          aria-label="Menu"
          aria-expanded={navOpen}
        >
          <Icon name="menu" size={18} />
        </button>
        <img className="brand-mark" src="/logo.svg" alt="" />
        <span style={{ flex: 1 }}>Bot</span>
        <button
          className="icon-btn"
          onClick={() => setPalette(true)}
          aria-label="Search"
        >
          <Icon name="search" size={18} />
        </button>
      </header>
      <Sidebar
        route={route}
        onSignedOut={onSignedOut}
        onSearch={() => setPalette(true)}
      />
      {navOpen && <div className="scrim" onClick={() => setNavOpen(false)} />}
      <main className="main">
        {route.name === "room" && <RoomPage key={route.id} roomId={route.id} />}
        {route.name === "settings" && (
          <SettingsPage section={route.section} onSignedOut={onSignedOut} />
        )}
        {route.name === "wiki" && (
          <SettingsPage
            section="wiki"
            wikiPath={route.path}
            onSignedOut={onSignedOut}
          />
        )}
        {route.name === "memory" && (
          <SettingsPage
            section="agent-memory"
            agentId={route.agentId}
            wikiPath={route.path}
            onSignedOut={onSignedOut}
          />
        )}
        {route.name === "routines" && (
          <SettingsPage
            section="routines"
            roomId={route.roomId}
            onSignedOut={onSignedOut}
          />
        )}
        {route.name === "apps" && (
          <SettingsPage
            section="apps"
            app={route.app}
            onSignedOut={onSignedOut}
          />
        )}
        {route.name === "search" && <SearchPage q={route.q} />}
        {route.name === "mail" && (
          <MailPage account={route.account} open={route.open} />
        )}
        {route.name === "home" && (loaded || !resumeId) && (
          <Home onSearch={() => setPalette(true)} />
        )}
      </main>
      {palette && <Palette onClose={() => setPalette(false)} />}
    </div>
  );
}

function Home({ onSearch }: { onSearch: () => void }) {
  return (
    <div className="empty">
      <span className="empty-icon">
        <Icon name="message" size={20} />
      </span>
      <h2>Pick a conversation</h2>
      <p className="muted">
        Talk to one agent from the list, or create a room, add agents and
        @mention one to get a reply.
      </p>
      <div className="actions" style={{ marginTop: 6 }}>
        <button onClick={onSearch}>
          <Icon name="search" size={14} />
          Search <kbd>⌘K</kbd>
        </button>
        <button onClick={() => navigate("/settings")}>
          <Icon name="settings" size={14} />
          Computers &amp; agents
        </button>
      </div>
    </div>
  );
}

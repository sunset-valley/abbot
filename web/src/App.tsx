import { useEffect, useRef, useState } from "react";
import { ApiError, api, errorMessage } from "./api";
import { DataProvider, useData } from "./data";
import { lastRoomId, readRoomView } from "./roomView";
import { pageTitle, unreadRooms } from "./pageTitle";
import { Login } from "./pages/Login";
import { RoomPage } from "./pages/RoomPage";
import { SettingsPage } from "./pages/SettingsPage";
import { SearchPage } from "./pages/SearchPage";
import { MailPage } from "./pages/MailPage";
import { TodosPage } from "./pages/TodosPage";
import { useReplyNotifications } from "./notify";
import { Sidebar } from "./components/Sidebar";
import {
  SECTION_HOME,
  lastChatPath,
  navigate,
  sectionOf,
  useRoute,
  type Route,
  type Section,
} from "./router";
import { AppRail } from "./components/AppRail";
import { PaneActiveProvider } from "./pane";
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
  const unread = usePageTitle(route);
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

  // Every section visited stays mounted behind the current one, showing the
  // screen it was last on, so switching back loses nothing.
  const section = sectionOf(route);
  const last = useRef<Partial<Record<Section, { route: Route; path: string }>>>(
    {},
  );
  last.current[section] = {
    route,
    path: window.location.pathname + window.location.search,
  };
  const shown = (s: Section) => last.current[s]?.route;
  function select(s: Section) {
    // Chat has no landing screen worth going back to: re-clicking it while
    // already there leaves the open conversation as it is.
    if (s === section && s === "chat") return;
    navigate(
      s === section
        ? SECTION_HOME[s]
        : (last.current[s]?.path ??
            (s === "chat" ? lastChatPath() : null) ??
            SECTION_HOME[s]),
    );
  }

  const chat = shown("chat") ?? ({ name: "home" } as Route);
  const mail = shown("mail");
  const todos = shown("todos");
  const routines = shown("routines");
  const settings = shown("settings");
  return (
    <div className={`shell${navOpen ? " nav-open" : ""}`}>
      <AppRail
        section={section}
        onSelect={select}
        chatUnread={section !== "chat" && unread > 0}
      />
      <div className="panes">
        <Pane active={section === "chat"} label="Chat">
          <header className="topbar">
            <button
              className="icon-btn"
              onClick={() => setNavOpen((v) => !v)}
              aria-label={unread > 0 ? "Menu, new messages" : "Menu"}
              aria-expanded={navOpen}
            >
              <Icon name="menu" size={18} />
              {unread > 0 && <span className="menu-dot" />}
            </button>
            <span style={{ flex: 1 }}>Chat</span>
            <button
              className="icon-btn"
              onClick={() => setPalette(true)}
              aria-label="Search"
            >
              <Icon name="search" size={18} />
            </button>
          </header>
          <Sidebar route={chat} onSearch={() => setPalette(true)} />
          {navOpen && (
            <div className="scrim" onClick={() => setNavOpen(false)} />
          )}
          <main className="main">
            {chat.name === "room" && (
              <RoomPage
                key={chat.id}
                roomId={chat.id}
                jumpTo={chat.seq}
                onMenu={() => setNavOpen((v) => !v)}
                menuDot={unread > 0}
                onSearch={() => setPalette(true)}
              />
            )}
            {chat.name === "search" && <SearchPage q={chat.q} />}
            {chat.name === "home" && (loaded || !resumeId) && (
              <Home onSearch={() => setPalette(true)} />
            )}
          </main>
        </Pane>
        {todos?.name === "todos" && (
          <Pane active={section === "todos"} label="To-dos">
            <main className="main">
              <TodosPage />
            </main>
          </Pane>
        )}
        {mail?.name === "mail" && (
          <Pane active={section === "mail"} label="Mail">
            <main className="main">
              <MailPage account={mail.account} open={mail.open} />
            </main>
          </Pane>
        )}
        {routines?.name === "routines" && (
          <Pane active={section === "routines"} label="Routines">
            <main className="main">
              <SettingsPage section="routines" roomId={routines.roomId} />
            </main>
          </Pane>
        )}
        {settings && (
          <Pane active={section === "settings"} label="Settings">
            <main className="main">
              {settings.name === "settings" && (
                <SettingsPage
                  section={settings.section}
                  onSignedOut={onSignedOut}
                />
              )}
              {settings.name === "apps" && (
                <SettingsPage section="apps" app={settings.app} />
              )}
              {settings.name === "wiki" && (
                <SettingsPage section="wiki" wikiPath={settings.path} />
              )}
              {settings.name === "memory" && (
                <SettingsPage
                  section="agent-memory"
                  agentId={settings.agentId}
                  wikiPath={settings.path}
                />
              )}
            </main>
          </Pane>
        )}
      </div>
      {palette && <Palette onClose={() => setPalette(false)} />}
    </div>
  );
}

/** One section's screen; hidden, not unmounted, while another is shown. */
function Pane({
  active,
  label,
  children,
}: {
  active: boolean;
  label: string;
  children: React.ReactNode;
}) {
  return (
    <section
      className={`pane${active ? "" : " inactive"}`}
      aria-label={label}
      aria-hidden={!active || undefined}
      inert={!active}
    >
      <PaneActiveProvider value={active}>{children}</PaneActiveProvider>
    </section>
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

/**
 * Keeps the browser tab's title on the screen and the unread count, and
 * returns that count.
 */
function usePageTitle(route: Route): number {
  const { rooms, agents } = useData();
  const [looking, setLooking] = useState(!document.hidden);
  useEffect(() => {
    const onChange = () => setLooking(!document.hidden);
    document.addEventListener("visibilitychange", onChange);
    return () => document.removeEventListener("visibilitychange", onChange);
  }, []);
  const openId = route.name === "room" ? route.id : undefined;
  const unread = unreadRooms(
    rooms,
    agents,
    (id) => readRoomView(id).read,
    openId,
    looking,
  );
  const title = pageTitle(route, rooms, agents, unread);
  useEffect(() => {
    document.title = title;
  }, [title]);
  return unread;
}

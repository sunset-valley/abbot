import {
  Fragment,
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { api, errorMessage, type Agent, type Message } from "../api";
import { Composer, attachmentPath } from "../components/Composer";
import { MailPreview } from "../components/MailPreview";
import { useResizablePane } from "../components/ResizablePane";
import { FilePreview, type PreviewTarget } from "../components/PreviewPane";
import { MessageView, retryableIds } from "../components/MessageView";
import {
  SelectionComment,
  type QuoteComment,
} from "../components/SelectionComment";
import { RoomFiles } from "../components/RoomFiles";
import { loadFailedTitle, RoomMembers } from "../components/RoomMembers";
import { RoomMemory } from "../components/RoomMemory";
import { RoomBrief, RoomNotes } from "../components/RoomNotes";
import { RoomTasks } from "../components/RoomTasks";
import { RoomRoutines } from "../components/RoomRoutines";
import { useData } from "../data";
import { subscribe } from "../events";
import { confirmDialog, promptDialog } from "../components/Dialog";
import { navigate } from "../router";
import { usePaneActive } from "../pane";
import { AgentAvatar, agentColor, bubbleColor } from "../components/Avatar";
import { Icon } from "../components/Icon";
import { clock, dayLabel } from "../time";
import {
  foldRuns,
  visibleDivider,
  visibleMessages,
  withReminders,
} from "../routineRuns";
import { useRoomRoutines } from "../useRoomRoutines";
import {
  readRoomView,
  saveRoomView,
  setLastRoomId,
  showJump,
  unreadAfter,
} from "../roomView";

const PAGE = 100;
const PANEL_KEY = "bot.room.panel";
// The room header floats over the top of the message list.
const HEAD_PX = 72;

type Tab = "agents" | "work" | "files";
const TABS: { key: Tab; label: string }[] = [
  { key: "agents", label: "Agents" },
  { key: "work", label: "Work" },
  { key: "files", label: "Files" },
];

/** A saved tab, including ones folded into others: Context now lives in each
 * agent's details, room Memory at the end of Work. */
function savedTab(tab?: string): Tab {
  if (tab === "context") return "agents";
  if (tab === "memory") return "work";
  return TABS.some((t) => t.key === tab) ? (tab as Tab) : "agents";
}

/**
 * The panel opens as the owner left it in this room; a room they haven't
 * set follows their last choice anywhere, then the screen width.
 */
function readPanel(saved?: boolean): boolean {
  if (saved !== undefined) return saved && window.innerWidth > 960;
  try {
    const saved = localStorage.getItem(PANEL_KEY);
    if (saved !== null) return saved === "1" && window.innerWidth > 960;
  } catch {
    // Fall through to the default.
  }
  return window.innerWidth > 1200;
}

export function RoomPage({
  roomId,
  jumpTo,
  onMenu,
  menuDot,
  onSearch,
}: {
  roomId: string;
  /** A message to scroll to and highlight, from a search result. */
  jumpTo?: number;
  /** On a phone the room header stands in for the app's top bar: these
   * open the conversation list and search. */
  onMenu?: () => void;
  /** Other conversations have something new: a dot on the menu button. */
  menuDot?: boolean;
  onSearch?: () => void;
}) {
  const { rooms, setRooms, agents, computers, loaded, refresh } = useData();
  const room = rooms.find((r) => r.id === roomId);
  const [messages, setMessages] = useState<Message[]>([]);
  const { routines } = useRoomRoutines(roomId);
  const [hasMore, setHasMore] = useState(false);
  const [members, setMembers] = useState<Agent[]>([]);
  const [tools, setTools] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const [preview, setPreview] = useState<PreviewTarget | null>(() => {
    const file = new URLSearchParams(window.location.search).get("file");
    return file ? { kind: "file", path: file } : null;
  });
  const openFile = useCallback(
    (path: string) => setPreview({ kind: "file", path }),
    [],
  );
  const closePreview = useCallback(() => setPreview(null), []);
  // Where the last visit to this room ended.
  const [saved] = useState(() => readRoomView(roomId));
  const [panelOpen, setPanelOpen] = useState(() => readPanel(saved.panel));
  const [tab, setTab] = useState<Tab>(() => savedTab(saved.tab));
  const sidePane = useResizablePane({
    storageKey: "bot.panel.ratio",
    minPx: 280,
    label: "Resize panel",
  });
  const [messagesLoaded, setMessagesLoaded] = useState(false);
  // The "new since you left" divider stays put for the whole visit.
  const [dividerAt, setDividerAt] = useState<number | null>(null);
  // Earlier runs of a repeating routine fold up to the newest message read
  // when the room opened (all loaded ones on a first visit); set once, so
  // runs that arrive or are read later never fold away mid-visit.
  const [foldUpTo, setFoldUpTo] = useState<number | null>(null);
  const [unfolded, setUnfolded] = useState<Set<string>>(() => new Set());
  // The message a search result jumped to, once it is loaded; n tells two
  // jumps to the same message apart.
  const [target, setTarget] = useState<{ seq: number; n: number } | null>(null);
  const [away, setAway] = useState(false);
  // How far the list is scrolled up from the newest message, and its
  // height, for when to offer "Jump to latest".
  const [fromBottom, setFromBottom] = useState(0);
  const [listHeight, setListHeight] = useState(0);
  const [readUpTo, setReadUpTo] = useState(saved.read ?? 0);
  const [menu, setMenu] = useState(false);
  const [comments, setComments] = useState<QuoteComment[]>([]);
  const menuRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!menu) return;
    const close = (e: MouseEvent) => {
      if (!menuRef.current?.contains(e.target as Node)) setMenu(false);
    };
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, [menu]);
  /** The conversation column, where dropped files go to the composer. */
  const conversationRef = useRef<HTMLDivElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const stickToBottom = useRef(true);
  const restoring = useRef(true);
  const readRef = useRef(saved.read);
  // Set while the page is hidden: the next reply marks where reading stopped,
  // and coming back shows that mark.
  const markOnReply = useRef(false);
  const revealOnShow = useRef(false);
  const firstLoad = useRef(true);
  const messagesRef = useRef(messages);
  messagesRef.current = messages;
  // Away also while another section of the app is on screen.
  const paneActive = usePaneActive();
  const paneActiveRef = useRef(paneActive);
  paneActiveRef.current = paneActive;
  function isAway() {
    return document.hidden || !paneActiveRef.current;
  }

  useEffect(() => {
    if (room) setLastRoomId(roomId);
  }, [roomId, room]);

  const load = useCallback(async () => {
    try {
      const [latest, agents] = await Promise.all([
        api.messages(roomId),
        api.roomAgents(roomId),
      ]);
      let msgs = latest;
      let more = latest.length === PAGE;
      const first = firstLoad.current;
      firstLoad.current = false;
      if (first) {
        // Reach back far enough to show where the last visit ended.
        const want = Math.min(
          saved.atBottom === false ? (saved.anchor ?? Infinity) : Infinity,
          saved.read ?? Infinity,
        );
        for (let i = 0; i < 10 && more && msgs[0].seq > want; i++) {
          const older = await api.messages(roomId, msgs[0].seq);
          more = older.length === PAGE;
          msgs = [...older, ...msgs];
        }
      }
      // A reload on reconnect keeps the earlier pages already loaded.
      const prev = messagesRef.current;
      const head = msgs[0]?.seq;
      const keep =
        head !== undefined && prev.length && prev[prev.length - 1].seq >= head
          ? prev.filter((m) => m.seq < head)
          : [];
      setMessages([...keep, ...msgs]);
      if (!keep.length) setHasMore(more);
      setMembers(agents);
      setError("");
      if (first) {
        setDividerAt(unreadAfter(visibleMessages(msgs), saved.read));
        setFoldUpTo(saved.read ?? msgs[msgs.length - 1]?.seq ?? null);
        setMessagesLoaded(true);
      }
    } catch (err) {
      setError(errorMessage(err));
    }
  }, [roomId, saved]);

  useEffect(() => {
    void load();
    // The first reply shown while the page is hidden moves the divider to
    // where the reader stopped.
    const markReply = (m: Message) => {
      if (
        isAway() &&
        markOnReply.current &&
        m.author_kind !== "owner" &&
        readRef.current !== undefined
      ) {
        markOnReply.current = false;
        revealOnShow.current = true;
        setDividerAt(
          unreadAfter(
            visibleMessages([
              ...messagesRef.current.filter((x) => x.id !== m.id),
              m,
            ]),
            readRef.current,
          ),
        );
      }
    };
    return subscribe((e) => {
      switch (e.type) {
        case "ready":
          void load();
          break;
        case "room.deleted":
          if (e.data.room_id === roomId) navigate("/", { replace: true });
          break;
        case "message.created":
          if (e.data.room_id !== roomId) return;
          if (!e.data.quiet) markReply(e.data);
          setMessages((ms) =>
            ms.some((m) => m.id === e.data.id) ? ms : [...ms, e.data],
          );
          break;
        case "message.updated": {
          if (e.data.room_id !== roomId) return;
          // A reply held back while the agent decided whether to answer
          // a message that @mentioned no one is shown now.
          const was = messagesRef.current.find((m) => m.id === e.data.id);
          if (was?.quiet && !e.data.quiet) markReply(e.data);
          setMessages((ms) => ms.map((m) => (m.id === e.data.id ? e.data : m)));
          setTools((t) => {
            const { [e.data.id]: _, ...rest } = t;
            return rest;
          });
          break;
        }
        case "message.delta":
          if (e.data.room_id !== roomId) return;
          setMessages((ms) =>
            ms.map((m) =>
              m.id === e.data.id ? { ...m, body: m.body + e.data.delta } : m,
            ),
          );
          break;
        case "turn.tool":
          if (e.data.room_id !== roomId) return;
          setTools((t) => ({
            ...t,
            [e.data.message_id]: e.data.state === "start" ? e.data.name : "",
          }));
          break;
      }
    });
  }, [roomId, load]);

  // Follow new output until the reader scrolls up; scrolling back to the
  // bottom resumes following. Content growing under an automatic scroll must
  // not count as the reader leaving the bottom.
  const lastAutoTop = useRef(0);
  useEffect(() => {
    const el = listRef.current;
    // While hidden, new output waits below until the reader is back.
    if (el && stickToBottom.current && !restoring.current && !isAway()) {
      el.scrollTop = el.scrollHeight;
      lastAutoTop.current = el.scrollTop;
      scheduleCapture();
    }
  }, [messages, tools]);

  // Remember what's on screen: the first message below the header (to come
  // back to) and the newest one that has been in view (read). Nothing counts
  // as read while the page is hidden.
  const capture = useCallback(() => {
    const el = listRef.current;
    if (!el || restoring.current) return;
    const box = el.getBoundingClientRect();
    let anchor: number | undefined;
    let offset = 0;
    let read: number | undefined;
    for (const n of el.querySelectorAll<HTMLElement>("[data-seq]")) {
      const r = n.getBoundingClientRect();
      if (r.top >= box.bottom) break;
      read = Number(n.dataset.seq);
      if (anchor === undefined && r.bottom > box.top + HEAD_PX) {
        anchor = read;
        offset = r.top - box.top;
      }
    }
    if (isAway()) read = undefined;
    // While the restored spot is held, the screen may not show it yet.
    saveRoomView(
      roomId,
      holding.current
        ? { read }
        : { anchor, offset, read, atBottom: stickToBottom.current },
    );
    if (read !== undefined) {
      readRef.current = Math.max(readRef.current ?? 0, read);
      setReadUpTo((r) => Math.max(r, read));
    }
  }, [roomId]);

  const captureTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  function scheduleCapture() {
    if (captureTimer.current) return;
    captureTimer.current = setTimeout(() => {
      captureTimer.current = null;
      capture();
    }, 250);
  }

  // Switching sections counts like leaving and coming back to the tab.
  const onPaneChange = useRef<(() => void) | null>(null);
  const paneSeen = useRef(paneActive);
  useLayoutEffect(() => {
    if (paneSeen.current === paneActive) return;
    paneSeen.current = paneActive;
    onPaneChange.current?.();
  }, [paneActive]);

  // Save on leaving the room (before its list leaves the page) or the app.
  useLayoutEffect(() => {
    const onHide = () => capture();
    const onVisible = () => {
      const el = listRef.current;
      if (isAway()) {
        capture();
        markOnReply.current = true;
        return;
      }
      markOnReply.current = false;
      if (el && !restoring.current && !holding.current) {
        const divider = revealOnShow.current
          ? el.querySelector<HTMLElement>(".unread-divider")
          : null;
        revealOnShow.current = false;
        if (divider) {
          el.scrollTop +=
            divider.getBoundingClientRect().top -
            el.getBoundingClientRect().top -
            HEAD_PX;
        } else if (stickToBottom.current) {
          el.scrollTop = el.scrollHeight;
        }
        lastAutoTop.current = el.scrollTop;
        stickToBottom.current =
          el.scrollHeight - el.scrollTop - el.clientHeight < 40;
        setAway(!stickToBottom.current);
      }
      scheduleCapture();
    };
    onPaneChange.current = onVisible;
    window.addEventListener("pagehide", onHide);
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      window.removeEventListener("pagehide", onHide);
      document.removeEventListener("visibilitychange", onVisible);
      if (captureTimer.current) clearTimeout(captureTimer.current);
      captureTimer.current = null;
      capture();
    };
  }, [capture]);

  // The element at the top of the list and its distance from the top, kept
  // there when content above changes height.
  const pin = useRef<{ sel: string; offset: number } | null>(null);
  function setPin() {
    const el = listRef.current;
    if (!el) return;
    const top = el.getBoundingClientRect().top;
    pin.current = null;
    for (const n of el.querySelectorAll<HTMLElement>("[data-seq]")) {
      const r = n.getBoundingClientRect();
      if (r.bottom > top + HEAD_PX) {
        pin.current = {
          sel: `[data-seq="${n.dataset.seq}"]`,
          offset: r.top - top,
        };
        break;
      }
    }
  }

  // Set from a restore until the content stops changing size or the reader
  // scrolls: until then scroll events are layout settling, not reading.
  const holding = useRef(false);
  const holdTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  function holdFor() {
    if (holdTimer.current) clearTimeout(holdTimer.current);
    holdTimer.current = setTimeout(release, 1500);
  }
  function stopHolding() {
    holding.current = false;
    if (holdTimer.current) clearTimeout(holdTimer.current);
    holdTimer.current = null;
  }
  function release() {
    if (!holding.current) return;
    stopHolding();
    const el = listRef.current;
    if (!el) return;
    stickToBottom.current =
      el.scrollHeight - el.scrollTop - el.clientHeight < 40;
    setAway(!stickToBottom.current);
    setPin();
    scheduleCapture();
  }

  // The list only renders once the room itself is known.
  const hasRoom = !!room;
  // On the first load, go back to where the reader was: the same message if
  // they had scrolled up, else the "new since you left" divider, else the
  // newest message.
  useLayoutEffect(() => {
    const el = listRef.current;
    if (!messagesLoaded || !restoring.current || !el) return;
    restoring.current = false;
    // The saved message may now sit in a folded run: take the first one
    // shown at or after it (a fold line carries its last message's seq).
    const anchorEl =
      saved.atBottom === false && saved.anchor !== undefined
        ? ([...el.querySelectorAll<HTMLElement>("[data-seq]")].find(
            (n) => Number(n.dataset.seq) >= saved.anchor!,
          ) ?? null)
        : null;
    const anchor = anchorEl;
    const target = anchor ?? el.querySelector<HTMLElement>(".unread-divider");
    if (target) {
      const offset = anchor ? (saved.offset ?? 0) : HEAD_PX;
      el.scrollTop +=
        target.getBoundingClientRect().top -
        el.getBoundingClientRect().top -
        offset;
      // Images and cards above may still be loading, leaving the list too
      // short to reach this spot; hold it rather than take the clamped
      // position for the bottom.
      pin.current = {
        sel: anchor ? `[data-seq="${anchor.dataset.seq}"]` : ".unread-divider",
        offset,
      };
      stickToBottom.current = false;
      holding.current = true;
      holdFor();
    } else {
      el.scrollTop = el.scrollHeight;
      stickToBottom.current = true;
    }
    lastAutoTop.current = el.scrollTop;
    setAway(!stickToBottom.current);
    if (!isAway()) scheduleCapture();
  }, [messagesLoaded, saved, hasRoom]);

  // Content that changes height after it was drawn (images, maps and cards
  // loading, earlier messages loaded above) keeps the bottom in view while
  // following, else keeps the message at the top where it is.
  useEffect(() => {
    const el = listRef.current;
    const thread = el?.firstElementChild;
    if (!el || !thread || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => {
      // A hidden section has no layout to keep.
      if (restoring.current || !el.clientHeight) return;
      if (holding.current) holdFor();
      if (stickToBottom.current) {
        if (isAway()) return;
        el.scrollTop = el.scrollHeight;
      } else {
        const p = pin.current;
        const n = p && el.querySelector<HTMLElement>(p.sel);
        if (!p || !n) return;
        const moved =
          n.getBoundingClientRect().top - el.getBoundingClientRect().top;
        if (Math.abs(moved - p.offset) < 1) return;
        el.scrollTop += moved - p.offset;
      }
      lastAutoTop.current = el.scrollTop;
    });
    ro.observe(thread);
    return () => {
      ro.disconnect();
      if (holdTimer.current) clearTimeout(holdTimer.current);
    };
  }, [hasRoom]);

  function jumpToLatest() {
    const el = listRef.current;
    if (!el) return;
    stopHolding();
    stickToBottom.current = true;
    setAway(false);
    el.scrollTo({ top: el.scrollHeight, behavior: "smooth" });
  }

  // Jumping to a message: load older pages until it is in, then show it.
  // The ?m= leaves the address once used, so a reload opens the room as
  // usual.
  const hasMoreRef = useRef(hasMore);
  hasMoreRef.current = hasMore;
  useEffect(() => {
    if (!messagesLoaded || jumpTo == null) return;
    let cancelled = false;
    void (async () => {
      const older: Message[] = [];
      let more = hasMoreRef.current;
      const head = () => older[0] ?? messagesRef.current[0];
      for (let i = 0; i < 50 && more && head() && head().seq > jumpTo; i++) {
        const page = await api.messages(roomId, head().seq);
        if (cancelled) return;
        more = page.length === PAGE;
        older.unshift(...page);
      }
      if (cancelled) return;
      if (older.length) {
        stickToBottom.current = false;
        setMessages((ms) => [...older, ...ms]);
        setHasMore(more);
      }
      setTarget((t) => ({ seq: jumpTo, n: (t?.n ?? 0) + 1 }));
      navigate(`/rooms/${encodeURIComponent(roomId)}`, { replace: true });
    })().catch((err: unknown) => !cancelled && setError(errorMessage(err)));
    return () => {
      cancelled = true;
    };
  }, [messagesLoaded, jumpTo, roomId]);

  useLayoutEffect(() => {
    const el = listRef.current;
    if (!target || !el) return;
    // The message, or the first one shown after it if it is hidden.
    const n = [
      ...el.querySelectorAll<HTMLElement>("[data-seq]:not(.routine-fold)"),
    ].find((x) => Number(x.dataset.seq) >= target.seq);
    if (!n) return;
    stopHolding();
    const offset = Math.round(el.clientHeight / 4);
    el.scrollTop +=
      n.getBoundingClientRect().top - el.getBoundingClientRect().top - offset;
    pin.current = {
      sel: `[data-seq="${n.dataset.seq}"]:not(.routine-fold)`,
      offset,
    };
    stickToBottom.current = false;
    holding.current = true;
    holdFor();
    lastAutoTop.current = el.scrollTop;
    setAway(true);
    n.classList.remove("msg-flash");
    void n.offsetWidth; // restart the animation on a second jump
    n.classList.add("msg-flash");
    const t = window.setTimeout(() => n.classList.remove("msg-flash"), 2400);
    return () => window.clearTimeout(t);
  }, [target]);

  async function loadEarlier() {
    const first = messages[0];
    if (!first) return;
    const older = await api.messages(roomId, first.seq);
    setHasMore(older.length === PAGE);
    stickToBottom.current = false;
    setMessages((ms) => [...older, ...ms]);
  }

  async function send(body: string, interrupt: boolean, files: File[]) {
    const paths = files.length ? await uploadAttachments(files) : [];
    stopHolding();
    stickToBottom.current = true;
    const m = await api.postMessage(roomId, body, interrupt, paths);
    setMessages((ms) => (ms.some((x) => x.id === m.id) ? ms : [...ms, m]));
  }

  async function rename() {
    setMenu(false);
    if (!room) return;
    const name = (await promptDialog("Room name", room.name))?.trim();
    if (!name || name === room.name) return;
    const updated = await api.updateRoom(room.id, { name });
    setRooms((rs) =>
      rs.map((r) => (r.id === updated.id ? { ...r, ...updated } : r)),
    );
  }

  async function toggleArchive() {
    setMenu(false);
    if (!room) return;
    const updated = await api.updateRoom(room.id, { archived: !room.archived });
    setRooms((rs) =>
      rs.map((r) => (r.id === updated.id ? { ...r, ...updated } : r)),
    );
  }

  async function remove() {
    setMenu(false);
    if (!room) return;
    const yes = await confirmDialog(
      `Delete ${room.name}? Its conversation, files, notes, tasks and routines are deleted for good. What the wiki already remembered from it stays.`,
      { danger: true },
    );
    if (!yes) return;
    await api.deleteRoom(room.id);
    setRooms((rs) => rs.filter((r) => r.id !== room.id));
    navigate("/", { replace: true });
  }

  async function removeAgent(agent: Agent) {
    setMenu(false);
    const yes = await confirmDialog(
      `Delete ${agent.name}? Its messages in rooms stay, but its direct messages, their files and its memory are deleted.`,
      { danger: true },
    );
    if (!yes) return;
    await api.deleteAgent(agent.id);
    navigate("/", { replace: true });
    await refresh();
  }

  // uploadAttachments puts files sent with a message under uploads/ in the
  // room files, never over an existing file, and returns their paths.
  async function uploadAttachments(files: File[]): Promise<string[]> {
    const taken = new Set((await api.files(roomId)).map((f) => f.path));
    const paths: string[] = [];
    for (const f of files) {
      const p = attachmentPath(f.name, taken);
      taken.add(p);
      await api.uploadFile(roomId, p, f);
      paths.push(p);
    }
    return paths;
  }

  function togglePanel(next = !panelOpen) {
    // The preview pane holds the panel's place: the toggle brings the
    // panel back.
    if (preview) {
      setPreview(null);
      next = true;
    }
    setPanelOpen(next);
    saveRoomView(roomId, { panel: next });
    try {
      localStorage.setItem(PANEL_KEY, next ? "1" : "0");
    } catch {
      // The choice just won't stick.
    }
  }

  if (!room) {
    return (
      <p className="center muted">
        {error || (loaded ? "Room not found." : "Loading…")}
      </p>
    );
  }
  const dm = room.kind === "dm";
  const dmAgent = dm
    ? (agents.find((a) => a.id === room.agent_id) ?? members[0])
    : undefined;
  const dmComputer =
    dmAgent && computers.find((c) => c.id === dmAgent.computer_id);
  // Say before sending that nobody can answer, not only after it failed.
  const reachable = (a: Agent) =>
    computers.some((c) => c.id === a.computer_id && c.online);
  const offlineNotice = !loaded
    ? undefined
    : dmAgent
      ? reachable(dmAgent)
        ? undefined
        : `${dmComputer?.name ?? "Its computer"} is offline: ${dmAgent.name} can't reply until it reconnects.`
      : members.length > 0 && !members.some(reachable)
        ? "Every agent here is offline: nobody can reply until a computer reconnects."
        : undefined;
  const agentOf = (id?: string) =>
    id
      ? (agents.find((a) => a.id === id) ?? members.find((a) => a.id === id))
      : undefined;
  // Quiet routine runs (nothing new) never show in the room; a reminder's
  // reply shows as a card, without its trigger line.
  const { shown, reminders } = withReminders(
    visibleMessages(messages),
    routines,
  );
  const unreadBelow = shown.filter(
    (m) => m.seq > readUpTo && m.author_kind !== "owner",
  ).length;
  const divider = visibleDivider(shown, dividerAt);
  // What the list renders: messages, and fold lines for earlier runs of a
  // repeating routine (with their runs under them once unfolded).
  type Row =
    | { kind: "message"; m: Message }
    | {
        kind: "fold";
        key: string;
        name: string;
        runs: number;
        seq: number;
        open: boolean;
        /** First and last folded message, for the day line. */
        first: Message;
        last: Message;
      };
  const retryable = retryableIds(messages);
  const rows: Row[] = [];
  for (const it of foldRuns(shown, foldUpTo)) {
    if (it.kind === "message") {
      rows.push(it);
      continue;
    }
    // A fold holding the message a search jumped to opens.
    const open =
      unfolded.has(it.key) ||
      (!!target && it.messages.some((m) => m.seq === target.seq));
    const routineId = it.messages[0].routine_id;
    rows.push({
      kind: "fold",
      key: it.key,
      name: routines.find((r) => r.id === routineId)?.name ?? it.name,
      runs: it.runs,
      seq: it.messages[it.messages.length - 1].seq,
      open,
      first: it.messages[0],
      last: it.messages[it.messages.length - 1],
    });
    if (open) for (const m of it.messages) rows.push({ kind: "message", m });
  }
  // Opening or closing a fold keeps its line where it is on screen.
  const toggleFold = (key: string, seq: number) => {
    const el = listRef.current;
    const sel = `.routine-fold[data-seq="${seq}"]`;
    const n = el?.querySelector<HTMLElement>(sel);
    if (el && n) {
      stopHolding();
      stickToBottom.current = false;
      pin.current = {
        sel,
        offset: n.getBoundingClientRect().top - el.getBoundingClientRect().top,
      };
    }
    setUnfolded((s) => {
      const next = new Set(s);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  };
  // In a DM the send button takes the agent's color.
  const tint = dmAgent ? bubbleColor(agentColor(dmAgent)) : undefined;
  const tintStyle = tint
    ? ({
        "--send": tint,
        "--send-fg": "#fff",
      } as React.CSSProperties)
    : undefined;

  return (
    <div className="room">
      <div className="room-body">
        <div className="conversation" style={tintStyle} ref={conversationRef}>
          <header className="room-head">
            <span className="head-left">
              {onMenu && (
                <button
                  className="round-btn glass phone-only"
                  onClick={onMenu}
                  aria-label={menuDot ? "Menu, new messages" : "Menu"}
                >
                  <Icon name="menu" size={18} />
                  {menuDot && <span className="menu-dot" />}
                </button>
              )}
            </span>
            <div className="title-wrap" ref={menuRef}>
              <button
                className="title-pill glass"
                onClick={() => setMenu((v) => !v)}
                aria-haspopup="menu"
                aria-expanded={menu}
              >
                {dmAgent ? (
                  <AgentAvatar agent={dmAgent} size={28} />
                ) : (
                  <span className="avatar room-icon">
                    <Icon name={room.archived ? "archive" : "hash"} />
                  </span>
                )}
                <span
                  className="trunc"
                  title={!dm && room.brief ? room.brief : undefined}
                >
                  {room.name}
                </span>
                <span className="meta">
                  {dm
                    ? dmComputer
                      ? `${dmAgent?.provider} · ${dmComputer.name}`
                      : dmAgent?.provider
                    : room.archived
                      ? "archived"
                      : `${members.length} agent${members.length === 1 ? "" : "s"}`}
                </span>
                <Icon name="chevronDown" size={14} className="muted" />
              </button>
              {menu && (
                <div className="menu" role="menu">
                  <button
                    role="menuitem"
                    onClick={() => {
                      setMenu(false);
                      togglePanel(true);
                    }}
                  >
                    <Icon name="panelRight" />
                    {dm
                      ? "Agent, routines, context and files"
                      : "Agents, work, context and files"}
                  </button>
                  {dmAgent && (
                    <>
                      <hr />
                      <button
                        role="menuitem"
                        className="danger"
                        onClick={() => void removeAgent(dmAgent)}
                      >
                        <Icon name="trash" />
                        Delete agent
                      </button>
                    </>
                  )}
                  {!dm && (
                    <>
                      <button role="menuitem" onClick={() => void rename()}>
                        <Icon name="pencil" />
                        Rename
                      </button>
                      <button
                        role="menuitem"
                        onClick={() => void toggleArchive()}
                      >
                        <Icon name="archive" />
                        {room.archived ? "Unarchive" : "Archive"}
                      </button>
                      <hr />
                      <button
                        role="menuitem"
                        className="danger"
                        onClick={() => void remove()}
                      >
                        <Icon name="trash" />
                        Delete
                      </button>
                    </>
                  )}
                </div>
              )}
            </div>
            <div className="head-right">
              {onSearch && (
                <button
                  className="round-btn glass phone-only"
                  onClick={onSearch}
                  aria-label="Search"
                >
                  <Icon name="search" size={18} />
                </button>
              )}
              <button
                className="round-btn glass"
                onClick={() => togglePanel()}
                aria-pressed={panelOpen}
                aria-label={
                  panelOpen ? "Hide the room panel" : "Show the room panel"
                }
                title={panelOpen ? "Hide panel" : "Show panel"}
              >
                <Icon name="panelRight" />
              </button>
            </div>
          </header>
          <div
            className="messages scroll"
            ref={listRef}
            // Any reader input ends holding the restored spot.
            onWheel={release}
            onTouchStart={release}
            onMouseDown={release}
            onKeyDown={release}
            onScroll={(e) => {
              const el = e.currentTarget;
              setFromBottom(
                Math.max(0, el.scrollHeight - el.scrollTop - el.clientHeight),
              );
              setListHeight(el.clientHeight);
              if (holding.current) return;
              if (el.scrollHeight - el.scrollTop - el.clientHeight < 40) {
                stickToBottom.current = true;
              } else if (el.scrollTop < lastAutoTop.current - 4) {
                stickToBottom.current = false;
              }
              if (away === stickToBottom.current) setAway(!away);
              if (!restoring.current) setPin();
              scheduleCapture();
            }}
          >
            <div className="thread">
              {hasMore && (
                <button
                  className="ghost small load-earlier"
                  onClick={() => void loadEarlier()}
                >
                  Load earlier messages
                </button>
              )}
              {shown.length === 0 && (
                <div className="empty" style={{ margin: "18vh auto 0" }}>
                  {dmAgent ? (
                    <AgentAvatar agent={dmAgent} size={44} />
                  ) : (
                    <span className="empty-icon">
                      <Icon name="hash" size={20} />
                    </span>
                  )}
                  <h2>
                    {dm ? `Start with ${room.name}` : `Welcome to ${room.name}`}
                  </h2>
                  <p className="muted">
                    {dm
                      ? "Every message here gets a reply."
                      : members.length
                        ? "Write @name to ask an agent."
                        : "Add agents from the panel, then write @name to ask one."}
                  </p>
                </div>
              )}
              {rows.map((row, i) => {
                const before = rows[i - 1];
                const lastMsg =
                  before?.kind === "fold" ? before.last : before?.m;
                const firstMsg = row.kind === "fold" ? row.first : row.m;
                const newDay =
                  !lastMsg ||
                  new Date(lastMsg.created_at).toDateString() !==
                    new Date(firstMsg.created_at).toDateString();
                const dayLine = newDay && (
                  <div className="day meta">
                    {dayLabel(firstMsg.created_at)} {clock(firstMsg.created_at)}
                  </div>
                );
                if (row.kind === "fold") {
                  return (
                    <Fragment key={`fold-${row.key}`}>
                      {dayLine}
                      <button
                        data-seq={row.seq}
                        className="routine-line routine-fold small"
                        onClick={() => toggleFold(row.key, row.seq)}
                        aria-expanded={row.open}
                      >
                        <Icon
                          name={row.open ? "chevronDown" : "chevronRight"}
                          size={13}
                        />
                        {row.name} ·{" "}
                        {row.open
                          ? `Hide ${row.runs} earlier run${row.runs === 1 ? "" : "s"}`
                          : `${row.runs} earlier run${row.runs === 1 ? "" : "s"}`}
                      </button>
                    </Fragment>
                  );
                }
                const m = row.m;
                const prev = before?.kind === "message" ? before.m : undefined;
                const cont =
                  !newDay &&
                  !!prev &&
                  prev.author_kind === m.author_kind &&
                  prev.author_name === m.author_name &&
                  new Date(m.created_at).getTime() -
                    new Date(prev.created_at).getTime() <
                    5 * 60_000;
                return (
                  <Fragment key={m.id}>
                    {dayLine}
                    <MessageView
                      message={m}
                      tool={tools[m.id]}
                      agent={agentOf(m.agent_id)}
                      cont={cont}
                      reminder={reminders.get(m.id)}
                      retryable={!room.archived && retryable.has(m.id)}
                      onOpenFile={openFile}
                      onOpenMail={(card, id) =>
                        setPreview({ kind: "mail", card, id })
                      }
                      openMail={
                        preview?.kind === "mail"
                          ? { cardId: preview.card.id, id: preview.id }
                          : undefined
                      }
                    />
                    {m.seq === divider && (
                      <div className="unread-divider" role="separator">
                        <span>New since you left</span>
                      </div>
                    )}
                  </Fragment>
                );
              })}
            </div>
          </div>
          {!room.archived && (
            <SelectionComment
              root={listRef}
              onAdd={(c) =>
                setComments((cs) => [...cs, { ...c, id: crypto.randomUUID() }])
              }
            />
          )}
          {error && (
            <p className="error center" style={{ margin: 8 }}>
              {loadFailedTitle([error])}
            </p>
          )}
          <div className="composer-wrap">
            {away && showJump(fromBottom, listHeight, unreadBelow) && (
              <button className="jump-latest glass" onClick={jumpToLatest}>
                <Icon name="chevronDown" size={14} />
                {unreadBelow
                  ? `${unreadBelow} new message${unreadBelow === 1 ? "" : "s"}`
                  : "Jump to latest"}
              </button>
            )}
            {room.archived ? (
              <p className="composer-archived">
                This room is archived.{" "}
                <button className="link" onClick={() => void toggleArchive()}>
                  Unarchive
                </button>{" "}
                to post.
              </p>
            ) : (
              <Composer
                draftKey={roomId}
                agents={members}
                onSend={send}
                busy={messages.some(
                  (m) => m.status === "streaming" && !!m.agent_id,
                )}
                comments={comments}
                onRemoveComment={(id) =>
                  setComments((cs) => cs.filter((c) => c.id !== id))
                }
                onSent={() => setComments([])}
                dm={dm}
                roomName={room.name}
                dropZone={conversationRef}
                notice={offlineNotice}
                grabsTyping
              />
            )}
          </div>
        </div>
        {preview?.kind === "file" && (
          <FilePreview
            roomId={roomId}
            path={preview.path}
            onClose={closePreview}
          />
        )}
        {preview?.kind === "mail" && (
          <MailPreview
            key={`${preview.card.id}/${preview.id}`}
            card={preview.card}
            id={preview.id}
            onClose={closePreview}
          />
        )}
        {panelOpen && !preview && (
          <aside
            ref={sidePane.paneRef}
            className={sidePane.dragging ? "side-panel resizing" : "side-panel"}
            aria-label="Room panel"
            style={sidePane.style}
          >
            {sidePane.handle}
            <div className="panel-head">
              <div className="seg" role="tablist">
                {TABS.map((t) => (
                  <button
                    key={t.key}
                    role="tab"
                    aria-selected={tab === t.key}
                    onClick={() => {
                      setTab(t.key);
                      saveRoomView(roomId, { tab: t.key });
                    }}
                  >
                    {t.key === "agents" && dm ? "Agent" : t.label}
                  </button>
                ))}
              </div>
              <button
                className="icon-btn"
                onClick={() => togglePanel(false)}
                aria-label="Close panel"
              >
                <Icon name="x" />
              </button>
            </div>
            <div className="panel-body scroll" role="tabpanel">
              {tab === "agents" && (
                <RoomMembers
                  roomId={roomId}
                  members={members}
                  onChange={setMembers}
                  loadError={error}
                  onRetry={() => void load()}
                  fixed={dm}
                  working={
                    new Set(
                      messages
                        .filter((m) => m.status === "streaming" && m.agent_id)
                        .map((m) => m.agent_id!),
                    )
                  }
                />
              )}
              {tab === "work" && (
                <>
                  {!dm && <RoomBrief room={room} />}
                  {!dm && <RoomTasks roomId={roomId} members={members} />}
                  {!dm && <RoomNotes room={room} />}
                  <RoomRoutines roomId={roomId} />
                  <RoomMemory roomId={roomId} />
                </>
              )}
              {tab === "files" && (
                <RoomFiles roomId={roomId} onOpen={openFile} />
              )}
            </div>
          </aside>
        )}
      </div>
    </div>
  );
}

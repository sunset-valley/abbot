// Typed client for the server's owner API.

export interface Room {
  id: string;
  name: string;
  /** "dm" is the owner's direct messages with one agent. */
  kind: "room" | "dm";
  /** The DM's agent. */
  agent_id?: string;
  archived: boolean;
  /** Whether the librarian reads this room into the wiki. */
  memory: boolean;
  /** The owner's statement of the room's goal and ground rules. */
  brief: string;
  /** Set on a mail discussion: a DM about one email thread, shown only in the mail app. */
  mail?: { connection_id: string; thread_id: string; message_id: string };
  created_at: string;
  /** The newest message, from the room list only. */
  last_message?: RoomPreview;
}

/** What the room list carries of a room's newest message. */
export interface RoomPreview {
  seq: number;
  author_kind: "owner" | "agent" | "system";
  author_name: string;
  /** The first 200 characters. */
  body: string;
  status: MessageStatus;
  created_at: string;
}

export type TaskStatus = "todo" | "doing" | "done" | "blocked" | "cancelled";

/** An item on a room's task board, numbered within the room. */
export interface Task {
  id: string;
  room_id: string;
  num: number;
  title: string;
  detail: string;
  assignee_id?: string;
  status: TaskStatus;
  /** Numbers of the tasks it waits for. */
  deps: number[];
  result: string;
  /** Why it is blocked, when a reply failed. */
  error: string;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface TaskPatch {
  title?: string;
  detail?: string;
  assignee_id?: string;
  status?: TaskStatus;
  deps?: number[];
  result?: string;
}

/** A decision, finding or status kept for the whole room. */
export interface Note {
  id: string;
  room_id: string;
  author_kind: "owner" | "agent";
  agent_id?: string;
  author_name: string;
  body: string;
  created_at: string;
  updated_at: string;
}

export interface Model {
  id: string;
  label: string;
}

export interface ProviderStatus {
  name: string;
  installed: boolean;
  version?: string;
  logged_in: boolean;
  /** Whether this provider's agents get the browser tools. */
  browser?: boolean;
  /** What the computer lacks for the browser tools, when browser is false. */
  browser_missing?: string;
  models: Model[];
  error?: string;
}

export interface Computer {
  id: string;
  name: string;
  providers: ProviderStatus[];
  daemon_version: string;
  created_at: string;
  last_seen_at: string | null;
  online: boolean;
}

export interface Agent {
  id: string;
  computer_id: string;
  name: string;
  avatar: string;
  /** "#rrggbb", or empty: the app derives one from the id. */
  color: string;
  system_prompt: string;
  provider: string;
  model: string;
  /** Reasoning effort ("low" … "max"); empty runs with `default_effort`. */
  effort?: string;
  /** The effort the agent's role defaults to: the librarian's, the mail agent's or a chat agent's. */
  default_effort?: string;
  created_at: string;
  /** The librarian or the mail agent: does system work, takes no DMs and joins no rooms. */
  system?: boolean;
}

export type MessageStatus = "complete" | "streaming" | "failed" | "cancelled";

export interface Message {
  seq: number;
  id: string;
  room_id: string;
  author_kind: "owner" | "agent" | "system";
  agent_id?: string;
  author_name: string;
  body: string;
  status: MessageStatus;
  error?: string;
  turn_id?: string;
  files: string[];
  /** Cards an agent showed in this message: mail or questions. */
  cards?: AnyCard[];
  source?: "web" | "slack";
  /** False when the owner excluded it from memory. */
  memory: boolean;
  /**
   * Set on a routine run's trigger (a system message named after the
   * routine) and its reply.
   */
  routine_id?: string;
  /** A routine run that found nothing new; the room hides it. */
  quiet?: boolean;
  created_at: string;
  updated_at: string;
}

/** A mail card: a snapshot of the messages an agent showed. */
export interface Card {
  id: string;
  kind: "gmail";
  connection_id: string;
  account: string;
  title?: string;
  items: CardItem[];
}

/** A card of questions an agent asked the owner, one option each. */
export interface ChoiceCard {
  id: string;
  kind: "choice";
  title?: string;
  questions: ChoiceQuestion[];
  /** The owner's answers, one per question, once given. */
  answers?: ChoiceAnswer[];
  answered_at?: string;
}

export interface ChoiceQuestion {
  question: string;
  options: { label: string; description?: string }[];
}

/**
 * An answer: an option's index, or the owner's own words (other). The
 * server fills text with the option's label.
 */
export interface ChoiceAnswer {
  option: number;
  other?: boolean;
  text: string;
}

/**
 * A write an agent asked to make through a connection (such as recording a
 * transaction), held by the server until the owner approves it.
 */
export interface ApprovalCard {
  id: string;
  kind: "approval";
  title?: string;
  connection_id: string;
  account: string;
  /** The connection's tool, such as add_transaction. */
  tool: string;
  args: Record<string, unknown>;
  /** The agent's one-line description of the write. */
  summary: string;
  status: "pending" | "running" | "done" | "failed" | "rejected";
  /** What the service answered, or why the write failed. */
  result?: string;
  /** The owner's reason for rejecting. */
  note?: string;
  decided_at?: string;
}

/**
 * The routine an agent created, as it was then, on the system message that
 * announces it. title is its name and summary its prompt.
 */
export interface RoutineCard {
  id: string;
  kind: "routine";
  routine_id: string;
  agent_id?: string;
  title: string;
  summary?: string;
  /** Five-field cron expression; empty for a one-off. */
  cron?: string;
  /** A one-off's time. */
  at?: string;
  tz?: string;
}

/**
 * A to-do an agent added for the owner, on the reply it added it in. title
 * and summary (its detail) are as they were then; its status comes from
 * the to-do list.
 */
export interface TodoCard {
  id: string;
  kind: "todo";
  todo_id: string;
  title: string;
  summary?: string;
}

export type AnyCard = Card | ChoiceCard | ApprovalCard | RoutineCard | TodoCard;

/** Something only the owner can do, which an agent noticed. */
export interface Todo {
  id: string;
  title: string;
  detail: string;
  status: "open" | "done" | "dismissed";
  /** Why an agent closed it. */
  note: string;
  /** "owner", or the name of the agent that closed it. */
  closed_by: string;
  room_id?: string;
  agent_id?: string;
  message_id?: string;
  created_at: string;
  updated_at: string;
  closed_at?: string;
}

export interface CardItem {
  id: string;
  thread_id: string;
  from: string;
  subject: string;
  received_at: string;
  /** The agent's judgement when it showed the card. */
  important: boolean;
  summary: string;
}

/** The live state of one message on a card, from the mail cache. */
export interface MailItem {
  /** False once the message left the cache: no unread state is known. */
  cached: boolean;
  unread: boolean;
  starred: boolean;
  /** Labeled INBOX: false once archived or trashed. */
  inbox: boolean;
  important?: boolean;
  summary?: string;
}

export interface MailState {
  /** The connection's: "reconnect" when Google refused it. */
  status: "ok" | "reconnect";
  messages: Record<string, MailItem>;
}

/** A message for the preview pane: headers, sanitized HTML and/or text. */
export interface MailBody {
  from: string;
  to: string;
  cc: string;
  subject: string;
  received_at: string;
  text: string;
  html: string;
  remote_images: boolean;
  attachments: { filename: string; mime_type: string; size: number }[];
}

/** When the server last polled the inboxes, and when it may be asked again. */
export interface MailPoll {
  /** Zero time ("0001-…") before the first poll. */
  polled_at: string;
  next_refresh_at: string;
  next_poll_at: string;
}

/** A Gmail connection as the mail app shows it. */
export interface MailAccount {
  id: string;
  account: string;
  status: "ok" | "reconnect";
  unread: number;
  polled_at: string;
}

/** One message in the mail app's inbox list (no body). */
export interface InboxMessage {
  connection_id: string;
  account: string;
  id: string;
  thread_id: string;
  from: string;
  to: string;
  subject: string;
  snippet: string;
  received_at: string;
  unread: boolean;
  starred: boolean;
  has_attachments: boolean;
  important?: boolean;
  summary?: string;
  /** Where it is; search results can be outside the inbox. */
  in_inbox?: boolean;
  sent?: boolean;
  draft?: boolean;
}

/** One page of a Gmail search, over all mail in one account or every one. */
export interface MailSearch {
  messages: InboxMessage[];
  /** Asks for the next page; absent on the last. */
  cursor?: string;
  more: boolean;
  /** Accounts that could not be searched. */
  failed: { connection_id: string; account: string; error: string }[];
}

/** The mail app's inbox, read from the server's cache. */
export interface MailInbox extends MailPoll {
  accounts: MailAccount[];
  messages: InboxMessage[];
  /** Older inbox mail is cached past the last message. */
  more: boolean;
}

/** One new message on a mail.new event. */
export interface NewMail {
  id: string;
  from: string;
  subject: string;
  snippet: string;
  received_at: string;
}

export type RunStatus =
  "running" | "ok" | "quiet" | "failed" | "skipped" | "missed" | "capped";

/** Settings of a routine, as sent to create or change one. */
export interface RoutineInput {
  name?: string;
  prompt?: string;
  /** Five-field cron expression; empty for a one-off. */
  cron?: string;
  /** A one-off's local time, "YYYY-MM-DD HH:MM" in tz. */
  at?: string;
  tz?: string;
  state?: string;
  browser?: boolean;
  /** Give runs the agent's connection tools (Gmail, Calendar). */
  connections?: boolean;
  remember?: boolean;
  missed?: "skip" | "once";
  enabled?: boolean;
}

export interface RoutineUsage {
  runs: Partial<Record<RunStatus, number>>;
  input_tokens: number;
  output_tokens: number;
}

export interface Routine {
  id: string;
  room_id: string;
  agent_id: string;
  name: string;
  prompt: string;
  cron: string;
  at?: string;
  tz: string;
  state: string;
  browser: boolean;
  connections: boolean;
  remember: boolean;
  missed: "skip" | "once";
  enabled: boolean;
  next_run_at: string | null;
  failures: number;
  /** "owner" or the ID of the agent that created it. */
  created_by: string;
  created_at: string;
  updated_at: string;
  next_runs: string[];
  week: RoutineUsage;
  month: RoutineUsage;
}

export interface RoutineRun {
  id: string;
  routine_id: string;
  scheduled_at: string;
  started_at: string;
  status: RunStatus;
  turn_id?: string;
  error?: string;
  input_tokens: number;
  output_tokens: number;
}

export interface RoutineSettings {
  timezone: string;
  /** The zone is the one the owner's browser last reported (the default). */
  follow_browser: boolean;
  /** Daily input plus output tokens across all routines; 0 for none. */
  budget: number;
}

export interface RoutineList {
  routines: Routine[];
  /** Tokens routines used today, in the owner's time zone. */
  today: number;
  settings: RoutineSettings;
}

/** Who wrote a revision: the librarian (wiki), the agent (its memory) or you. */
export type PageAuthor = "librarian" | "agent" | "owner";

export interface WikiPage {
  path: string;
  size: number;
  author: PageAuthor;
  updated_at: string;
}

export interface WikiSource {
  room_id: string;
  from_seq: number;
  to_seq: number;
}

export interface WikiRevision {
  id: number;
  path: string;
  body?: string;
  deleted: boolean;
  author: PageAuthor;
  note: string;
  sources: WikiSource[];
  job_id?: string;
  created_at: string;
}

export interface WikiJob {
  id: string;
  /** ingest reads one room; tidy reorganizes the pages changed since the last one. */
  kind: "ingest" | "tidy";
  /** Empty for a tidy-up. */
  room_id: string;
  agent_id: string;
  from_seq: number;
  to_seq: number;
  status: "running" | "complete" | "failed";
  error: string;
  summary: string;
  changed: string[];
  created_at: string;
  finished_at: string | null;
}

/** The librarian's work on one conversation. */
export interface RoomMemory {
  memory: boolean;
  librarian: {
    id: string;
    name: string;
    provider: string;
    /** The model and effort its librarian jobs run with. */
    profile: { model: string; effort?: string };
    online: boolean;
  } | null;
  last_job: WikiJob | null;
  /** Messages the librarian has not read yet. */
  pending: number;
  /** A job is reading this conversation now. */
  running: boolean;
  /** A job is reading another conversation. */
  busy: boolean;
}

export interface WikiStatus {
  librarian_agent_id: string;
  running: boolean;
  jobs: WikiJob[];
  tidy: {
    /** Pages changed since the last tidy-up. */
    changed: number;
    /** A tidy-up starts on its own at this many. */
    threshold: number;
    last: WikiJob | null;
  };
}

/** How much context an agent's provider session carries. */
export interface ContextSettings {
  /** Recent messages a new session is given. */
  messages: number;
  /** Reply input in tokens at which a session is compacted; 0 is off. */
  token_limit: number;
}

/** One reply's tokens by kind. */
export interface Tokens {
  input: number;
  cache_read: number;
  cache_write: number;
  output: number;
  thinking: number;
}

/** What one agent carries in a conversation. */
export interface AgentContext {
  agent_id: string;
  /** Whether its next reply resumes a session. */
  session: boolean;
  /** Whether a new session starts from the summary of a compacted one. */
  summary: boolean;
  /** Whether that summary is being written now. */
  compacting: boolean;
  /** Messages it has not been given yet. */
  unseen: number;
  /** Its context after its latest reply here: what the last model call was sent. */
  last_input: number;
  /** Its latest reply here, by token kind, summed over its model calls. */
  last: Tokens;
  last_at?: string;
  running: boolean;
}

export interface RoomFile {
  path: string;
  size: number;
  sha256: string;
  modified: string;
}

export function fileUrl(
  roomId: string,
  path: string,
  download = false,
): string {
  return `/api/rooms/${roomId}/files/content?path=${encodeURIComponent(path)}${download ? "&download=1" : ""}`;
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message);
  }
}

async function request<T>(
  method: string,
  path: string,
  body?: unknown,
): Promise<T> {
  const res = await fetch(path, {
    method,
    headers:
      body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
    credentials: "same-origin",
  });
  if (res.status === 204 || res.status === 202) {
    return undefined as T;
  }
  const data: unknown = await res.json().catch(() => ({}));
  if (!res.ok) {
    const err = (data as { error?: { code?: string; message?: string } }).error;
    throw new ApiError(
      res.status,
      err?.code ?? "UNKNOWN",
      err?.message ?? res.statusText,
    );
  }
  return data as T;
}

export interface SlackStatus {
  enabled: boolean;
  connected: boolean;
  links: { channel_id: string; room_id: string; room_name: string }[];
}

export type ConnectionAccess = "read" | "write";

/** Gmail, Google Calendar, or an ezBookkeeping server. */
export type ConnectionKind = "gmail" | "gcal" | "ezbk";

export interface ConnectionGrant {
  agent_id: string;
  access: ConnectionAccess;
}

/** One of the owner's accounts on an outside service; tokens stay on the server. */
export interface Connection {
  id: string;
  kind: ConnectionKind;
  /** The Google account's email address, or the ezBookkeeping MCP URL. */
  account: string;
  scope: string;
  /** "reconnect" once the service refused the token. */
  status: "ok" | "reconnect";
  created_at: string;
  updated_at: string;
  agents: ConnectionGrant[];
}

/** Who can discuss an email thread in the mail app, and the discussions so far. */
export interface MailDiscussions {
  thread_id: string;
  /** The mail agent, set in Apps → Email; empty when unset. */
  mail_agent_id: string;
  /** The mail agent with its access to the email's account, if it has any. */
  agents: { agent_id: string; access: ConnectionAccess }[];
  /** The mail agent's discussion of the thread, once started. */
  rooms: Room[];
}

/** The mail app's own settings. */
export interface MailApp {
  /** The mail agent: a system agent, like the librarian; empty for none. */
  agent_id: string;
}

export interface Connections {
  google_configured: boolean;
  /** Whether Calendar connections can be made. */
  calendar_configured: boolean;
  /** The redirect URI to register with Google (one for every kind), when configured. */
  redirect_uri?: string;
  connections: Connection[];
}

export interface AgentUsage {
  agent_id: string;
  turns: number;
  failed: number;
  input_tokens: number;
  output_tokens: number;
  last_at: string | null;
}

/** Turns and token kinds summed; input excludes cache reads. */
export interface UsageTotals {
  turns: number;
  failed: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  thinking_tokens: number;
  /** What the provider priced the turns at; 0 when it does not say. */
  cost: number;
}

export interface UsageSummary {
  totals: UsageTotals;
  /** Calendar days (YYYY-MM-DD) with turns, oldest first. */
  days: (UsageTotals & { day: string })[];
  /** By turns, most first; an empty model is the provider's default. */
  models: (UsageTotals & { model: string; last_at: string | null })[];
}

export interface TurnRecord {
  id: string;
  room_id: string;
  agent_id: string;
  message_id: string;
  /** Empty for the provider's default. */
  model: string;
  status: "running" | "complete" | "failed" | "cancelled";
  usage: { input_tokens?: number; output_tokens?: number } | null;
  tools: string[];
  created_at: string;
  finished_at: string | null;
}

export interface SearchResults {
  messages: (Message & { room_name: string })[];
  files: { room_id: string; room_name: string; path: string }[];
}

/** A built-in app the owner turns on by giving agents its tools. */
export interface App {
  id: string;
  name: string;
  description: string;
  /** The agents allowed to use the app's tools. */
  agents: string[];
}

/** A feed agents publish to, served as RSS 2.0 at a private URL. */
export interface RssFeed {
  id: string;
  slug: string;
  title: string;
  description: string;
  entries: number;
  last_published_at: string | null;
  /** The full private URL, token included, to subscribe to in a reader. */
  url: string;
  created_at: string;
}

export interface RssEntry {
  id: string;
  feed_id: string;
  source_id: string;
  guid: string;
  title: string;
  url: string;
  /** Markdown. */
  summary: string;
  published_at: string;
  revision: number;
  /** Empty when the owner or the server published it. */
  agent_id: string;
  created_at: string;
  updated_at: string;
}

export interface RssApp {
  token: string;
  feeds: RssFeed[];
}

export interface AgentInput {
  computer_id?: string;
  name?: string;
  avatar?: string;
  color?: string;
  system_prompt?: string;
  provider?: string;
  model?: string;
  effort?: string;
}

/** The reasoning efforts an agent can set; empty uses its role's default. */
export const EFFORTS = ["low", "medium", "high", "max"] as const;

/** The effort an agent's turns run with: its own, or its role's default. */
export function agentEffort(
  a: Pick<Agent, "effort" | "default_effort">,
): string {
  return a.effort || a.default_effort || "";
}

/** "model · effort" for an agent, leaving out what is unset. */
export function agentModelLabel(
  a: Pick<Agent, "model" | "effort" | "default_effort">,
): string {
  return [a.model, agentEffort(a)].filter(Boolean).join(" · ");
}

export const api = {
  session: () => request<{ signed_in: boolean }>("GET", "/api/session"),
  login: (password: string) =>
    request<{ signed_in: boolean }>("POST", "/api/session", { password }),
  logout: () => request<void>("DELETE", "/api/session"),

  rooms: () => request<Room[]>("GET", "/api/rooms"),
  createRoom: (name: string) => request<Room>("POST", "/api/rooms", { name }),
  contextSettings: () =>
    request<{ settings: ContextSettings; defaults: ContextSettings }>(
      "GET",
      "/api/settings/context",
    ),
  saveContextSettings: (c: ContextSettings) =>
    request<ContextSettings>("PUT", "/api/settings/context", c),
  /** Which member agents have a browser window open. */
  roomBrowsers: (roomId: string) =>
    request<Record<string, boolean>>("GET", `/api/rooms/${roomId}/browsers`),
  roomContext: (roomId: string) =>
    request<{ settings: ContextSettings; agents: AgentContext[] }>(
      "GET",
      `/api/rooms/${roomId}/context`,
    ),
  newSession: (roomId: string, agentId: string) =>
    request<void>("POST", `/api/rooms/${roomId}/agents/${agentId}/new-session`),
  /** The agent's DM, opened on first use. */
  agentDM: (agentId: string) =>
    request<Room>("GET", `/api/agents/${agentId}/dm`),
  updateRoom: (
    id: string,
    patch: { name?: string; archived?: boolean; brief?: string },
  ) => request<Room>("PATCH", `/api/rooms/${id}`, patch),
  /** Deletes a room with its conversation, files and memory. */
  deleteRoom: (id: string) => request<void>("DELETE", `/api/rooms/${id}`),
  notes: (roomId: string) =>
    request<Note[]>("GET", `/api/rooms/${roomId}/notes`),
  addNote: (roomId: string, body: string) =>
    request<Note>("POST", `/api/rooms/${roomId}/notes`, { body }),
  editNote: (roomId: string, id: string, body: string) =>
    request<Note>("PATCH", `/api/rooms/${roomId}/notes/${id}`, { body }),
  deleteNote: (roomId: string, id: string) =>
    request<void>("DELETE", `/api/rooms/${roomId}/notes/${id}`),
  tasks: (roomId: string) =>
    request<Task[]>("GET", `/api/rooms/${roomId}/tasks`),
  /** Open to-dos and those closed in the last 30 days, newest first. */
  todos: () => request<Todo[]>("GET", "/api/todos"),
  setTodo: (id: string, status: Todo["status"]) =>
    request<Todo>("PATCH", `/api/todos/${id}`, { status }),
  createTask: (
    roomId: string,
    t: {
      title: string;
      detail?: string;
      assignee_id?: string;
      deps?: number[];
    },
  ) => request<Task>("POST", `/api/rooms/${roomId}/tasks`, t),
  updateTask: (roomId: string, num: number, patch: TaskPatch) =>
    request<Task>("PATCH", `/api/rooms/${roomId}/tasks/${num}`, patch),
  routines: (roomId?: string) =>
    request<RoutineList>(
      "GET",
      `/api/routines${roomId ? `?room_id=${encodeURIComponent(roomId)}` : ""}`,
    ),
  createRoutine: (r: RoutineInput & { room_id: string; agent_id: string }) =>
    request<Routine>("POST", "/api/routines", r),
  updateRoutine: (id: string, r: RoutineInput) =>
    request<Routine>("PATCH", `/api/routines/${id}`, r),
  deleteRoutine: (id: string) => request<void>("DELETE", `/api/routines/${id}`),
  runRoutine: (id: string) => request<void>("POST", `/api/routines/${id}/run`),
  routineRuns: (id: string) =>
    request<RoutineRun[]>("GET", `/api/routines/${id}/runs`),
  previewRoutine: (r: RoutineInput) =>
    request<{ next_runs: string[] }>("POST", "/api/routines/preview", r),
  routineSettings: () =>
    request<RoutineSettings>("GET", "/api/settings/routines"),
  saveRoutineSettings: (s: RoutineSettings) =>
    request<RoutineSettings>("PUT", "/api/settings/routines", s),
  reportBrowserZone: (timezone: string) =>
    request<RoutineSettings>("PUT", "/api/settings/browser-timezone", {
      timezone,
    }),
  messages: (roomId: string, beforeSeq?: number) =>
    request<Message[]>(
      "GET",
      `/api/rooms/${roomId}/messages${beforeSeq ? `?before_seq=${beforeSeq}` : ""}`,
    ),
  /** interrupt stops the woken agents' replies in progress instead of queueing. */
  postMessage: (
    roomId: string,
    body: string,
    interrupt = false,
    files: string[] = [],
  ) =>
    request<Message>("POST", `/api/rooms/${roomId}/messages`, {
      body,
      interrupt,
      ...(files.length ? { files } : {}),
    }),
  roomAgents: (roomId: string) =>
    request<Agent[]>("GET", `/api/rooms/${roomId}/agents`),
  addRoomAgent: (roomId: string, agentId: string) =>
    request<void>("PUT", `/api/rooms/${roomId}/agents/${agentId}`),
  removeRoomAgent: (roomId: string, agentId: string) =>
    request<void>("DELETE", `/api/rooms/${roomId}/agents/${agentId}`),

  computers: () => request<Computer[]>("GET", "/api/computers"),
  pairingCode: () =>
    request<{ code: string; expires_at: string }>(
      "POST",
      "/api/computers/pairing-codes",
    ),
  renameComputer: (id: string, name: string) =>
    request<void>("PATCH", `/api/computers/${id}`, { name }),
  deleteComputer: (id: string) =>
    request<void>("DELETE", `/api/computers/${id}`),
  setMessageMemory: (id: string, memory: boolean) =>
    request<Message>("PATCH", `/api/messages/${id}`, { memory }),
  answerCard: (
    messageId: string,
    cardId: string,
    answers: { option: number; other?: boolean; text?: string }[],
  ) =>
    request<Message>(
      "POST",
      `/api/messages/${messageId}/cards/${cardId}/answer`,
      { answers },
    ),
  decideCard: (
    messageId: string,
    cardId: string,
    approve: boolean,
    note = "",
    args?: Record<string, unknown>,
  ) =>
    request<Message>(
      "POST",
      `/api/messages/${messageId}/cards/${cardId}/decide`,
      args ? { approve, note, args } : { approve, note },
    ),
  wikiStatus: () => request<WikiStatus>("GET", "/api/wiki/status"),
  tidyWiki: () => request<void>("POST", "/api/wiki/tidy"),
  setLibrarian: (agentId: string) =>
    request<void>("PUT", "/api/wiki/librarian", { agent_id: agentId }),
  ingestWiki: () => request<void>("POST", "/api/wiki/ingest"),
  roomMemory: (roomId: string) =>
    request<RoomMemory>("GET", `/api/rooms/${roomId}/memory`),
  ingestRoom: (roomId: string) =>
    request<void>("POST", `/api/rooms/${roomId}/memory/ingest`),
  search: (q: string) =>
    request<SearchResults>("GET", `/api/search?q=${encodeURIComponent(q)}`),
  usage: (days?: number) =>
    request<AgentUsage[]>("GET", `/api/usage${days ? `?days=${days}` : ""}`),
  /** Days are the browser's calendar days. */
  usageSummary: (days?: number) =>
    request<UsageSummary>(
      "GET",
      `/api/usage/summary?tz=${-new Date().getTimezoneOffset()}${days ? `&days=${days}` : ""}`,
    ),
  turns: () => request<TurnRecord[]>("GET", "/api/turns"),
  rotateToken: (computerId: string) =>
    request<void>("POST", `/api/computers/${computerId}/token`),
  apps: () => request<{ apps: App[] }>("GET", "/api/apps"),
  setAppAgents: (app: string, agentIds: string[]) =>
    request<App>("PUT", `/api/apps/${app}/agents`, { agent_ids: agentIds }),
  rss: () => request<RssApp>("GET", "/api/apps/rss"),
  mailApp: () => request<MailApp>("GET", "/api/apps/mail"),
  setMailApp: (app: MailApp) => request<MailApp>("PUT", "/api/apps/mail", app),
  regenerateRssToken: () =>
    request<{ token: string }>("POST", "/api/apps/rss/token"),
  createRssFeed: (f: { slug: string; title: string; description: string }) =>
    request<RssFeed>("POST", "/api/apps/rss/feeds", f),
  updateRssFeed: (id: string, f: { title?: string; description?: string }) =>
    request<RssFeed>("PATCH", `/api/apps/rss/feeds/${id}`, f),
  deleteRssFeed: (id: string) =>
    request<void>("DELETE", `/api/apps/rss/feeds/${id}`),
  rssEntries: (feedId: string) =>
    request<{ entries: RssEntry[] }>(
      "GET",
      `/api/apps/rss/feeds/${feedId}/entries`,
    ),
  deleteRssEntry: (id: string) =>
    request<void>("DELETE", `/api/apps/rss/entries/${id}`),

  connections: () => request<Connections>("GET", "/api/connections"),
  /** Where the browser goes to connect a Google account for a kind. */
  connectUrl: (kind: ConnectionKind, account = "") =>
    `/api/connections/${kind}/start` +
    (account ? `?account=${encodeURIComponent(account)}` : ""),
  /** Connects an ezBookkeeping server, or saves a new token for it. */
  connectEzbk: (url: string, token: string) =>
    request<Connection>("POST", "/api/connections/ezbk", { url, token }),
  setConnectionAgents: (id: string, agents: ConnectionGrant[]) =>
    request<void>("PUT", `/api/connections/${id}/agents`, { agents }),
  deleteConnection: (id: string) =>
    request<void>("DELETE", `/api/connections/${id}`),
  mailState: (connId: string, ids: string[]) =>
    request<MailState>(
      "GET",
      `/api/connections/${connId}/gmail/state?ids=${ids.map(encodeURIComponent).join(",")}`,
    ),
  mailModify: (
    connId: string,
    ids: string[],
    change: { add?: string[]; remove?: string[] },
  ) =>
    request<MailState>("POST", `/api/connections/${connId}/gmail/modify`, {
      message_ids: ids,
      add: change.add ?? [],
      remove: change.remove ?? [],
    }),
  mailTrash: (connId: string, ids: string[]) =>
    request<MailState>("POST", `/api/connections/${connId}/gmail/trash`, {
      message_ids: ids,
    }),
  mailInbox: (
    opts: {
      connection?: string;
      before?: string;
      limit?: number;
      unread?: boolean;
    } = {},
  ) => {
    const q = new URLSearchParams();
    if (opts.connection) q.set("connection", opts.connection);
    if (opts.unread) q.set("unread", "1");
    if (opts.before) q.set("before", opts.before);
    if (opts.limit) q.set("limit", String(opts.limit));
    const qs = q.toString();
    return request<MailInbox>("GET", `/api/mail${qs ? `?${qs}` : ""}`);
  },
  /** Searches all mail with Gmail's search (not just the cached inbox). */
  mailSearch: (opts: {
    q: string;
    connection?: string;
    unread?: boolean;
    cursor?: string;
  }) => {
    const q = new URLSearchParams({ q: opts.q });
    if (opts.connection) q.set("connection", opts.connection);
    if (opts.unread) q.set("unread", "1");
    if (opts.cursor) q.set("cursor", opts.cursor);
    return request<MailSearch>("GET", `/api/mail/search?${q}`);
  },
  mailRefresh: () => request<MailPoll>("POST", "/api/mail/refresh"),
  /** The agents that can discuss a message's thread, and the discussions started. */
  mailDiscussions: (connId: string, messageId: string) =>
    request<MailDiscussions>(
      "GET",
      `/api/mail/discussions?connection=${encodeURIComponent(connId)}&message=${encodeURIComponent(messageId)}`,
    ),
  /** The agent's discussion of a message's thread, started the first time. */
  startMailDiscussion: (connId: string, messageId: string, agentId: string) =>
    request<Room>("POST", "/api/mail/discussions", {
      connection_id: connId,
      message_id: messageId,
      agent_id: agentId,
    }),
  mailBody: (connId: string, id: string) =>
    request<MailBody>(
      "GET",
      `/api/connections/${connId}/gmail/messages/${encodeURIComponent(id)}/body`,
    ),
  slack: () => request<SlackStatus>("GET", "/api/slack"),
  slackUnlink: (channel: string) =>
    request<void>("DELETE", `/api/slack/links/${channel}`),
  openBrowser: (id: string) =>
    request<void>("POST", `/api/computers/${id}/browser`),
  /** A JPEG of the agent's browser window, as an object URL. */
  agentScreenshot: async (id: string): Promise<string> => {
    const res = await fetch(`/api/agents/${id}/browser/screenshot`, {
      credentials: "same-origin",
    });
    if (!res.ok) {
      const data: unknown = await res.json().catch(() => ({}));
      const err = (data as { error?: { code?: string; message?: string } })
        .error;
      throw new ApiError(
        res.status,
        err?.code ?? "UNKNOWN",
        err?.message ?? res.statusText,
      );
    }
    return URL.createObjectURL(await res.blob());
  },

  agents: () => request<Agent[]>("GET", "/api/agents"),
  createAgent: (input: AgentInput) =>
    request<Agent>("POST", "/api/agents", input),
  updateAgent: (id: string, input: AgentInput) =>
    request<Agent>("PATCH", `/api/agents/${id}`, input),
  deleteAgent: (id: string) => request<void>("DELETE", `/api/agents/${id}`),

  files: (roomId: string) =>
    request<RoomFile[]>("GET", `/api/rooms/${roomId}/files`),
  uploadFile: async (
    roomId: string,
    path: string,
    body: Blob,
  ): Promise<RoomFile> => {
    const res = await fetch(fileUrl(roomId, path), {
      method: "PUT",
      body,
      credentials: "same-origin",
    });
    const data: unknown = await res.json().catch(() => ({}));
    if (!res.ok) {
      const err = (data as { error?: { code?: string; message?: string } })
        .error;
      throw new ApiError(
        res.status,
        err?.code ?? "UNKNOWN",
        err?.message ?? res.statusText,
      );
    }
    return data as RoomFile;
  },
  deleteFile: (roomId: string, path: string) =>
    request<void>("DELETE", fileUrl(roomId, path)),

  cancelTurn: (turnId: string) =>
    request<void>("POST", `/api/turns/${turnId}/cancel`),

  /** Runs a failed reply's turn again; the new reply arrives as events. */
  retryMessage: (id: string) =>
    request<void>("POST", `/api/messages/${id}/retry`),
};

/** The page API shared by the wiki and each agent's memory. */
export function pagesApi(base: string) {
  const q = (path: string) => `?path=${encodeURIComponent(path)}`;
  return {
    pages: () => request<WikiPage[]>("GET", base),
    page: (path: string) =>
      request<WikiRevision>("GET", `${base}/page${q(path)}`),
    save: (path: string, body: string) =>
      request<WikiRevision>("PUT", `${base}/page${q(path)}`, { body }),
    remove: (path: string) =>
      request<WikiRevision>("DELETE", `${base}/page${q(path)}`),
    history: (path: string) =>
      request<WikiRevision[]>("GET", `${base}/history${q(path)}`),
    revision: (id: number) =>
      request<WikiRevision>("GET", `${base}/revisions/${id}`),
    revert: (id: number) =>
      request<WikiRevision>("POST", `${base}/revisions/${id}/revert`),
    search: (text: string) =>
      request<{ path: string; snippet: string }[]>(
        "GET",
        `${base}/search?q=${encodeURIComponent(text)}`,
      ),
  };
}

export type PagesApi = ReturnType<typeof pagesApi>;

export const wikiApi = pagesApi("/api/wiki");
export const memoryApi = (agentId: string) =>
  pagesApi(`/api/agents/${agentId}/memory`);

export function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

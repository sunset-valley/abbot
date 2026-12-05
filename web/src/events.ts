// One shared EventSource for server events. Listeners get every event; the
// "ready" event fires on each (re)connect so views can refetch what they may
// have missed while disconnected.

export type ServerEvent =
  | { type: "ready" }
  | { type: "message.created"; data: import("./api").Message }
  | { type: "message.updated"; data: import("./api").Message }
  | {
      type: "message.delta";
      data: { id: string; room_id: string; delta: string };
    }
  | {
      type: "turn.tool";
      data: {
        message_id: string;
        room_id: string;
        name: string;
        state: string;
      };
    }
  | { type: "computer.updated"; data: { id: string; online: boolean } }
  | { type: "files.changed"; data: { room_id: string } }
  | { type: "wiki.changed"; data: { job_id?: string; path?: string } }
  | { type: "memory.changed"; data: { agent_id: string; path: string } }
  | { type: "notes.changed"; data: { room_id: string } }
  | { type: "context.changed"; data: { room_id: string } }
  | { type: "tasks.changed"; data: { room_id: string } }
  | { type: "routines.changed"; data: { room_id: string } }
  | { type: "apps.changed"; data: unknown }
  | { type: "gmail.changed"; data: { connection_id: string; ids: string[] } }
  | { type: "mail.polled"; data: import("./api").MailPoll }
  | {
      type: "mail.new";
      data: {
        connection_id: string;
        account: string;
        count: number;
        messages: import("./api").NewMail[];
      };
    }
  | { type: "room.deleted"; data: { room_id: string } }
  | { type: "todos.changed"; data: import("./api").Todo };

type Listener = (e: ServerEvent) => void;

const listeners = new Set<Listener>();
let source: EventSource | null = null;

const types = [
  "ready",
  "message.created",
  "message.updated",
  "message.delta",
  "turn.tool",
  "computer.updated",
  "files.changed",
  "wiki.changed",
  "memory.changed",
  "notes.changed",
  "context.changed",
  "tasks.changed",
  "gmail.changed",
  "mail.polled",
  "mail.new",
  "apps.changed",
  "room.deleted",
  "todos.changed",
] as const;

function connect() {
  source = new EventSource("/api/events");
  for (const type of types) {
    source.addEventListener(type, (ev) => {
      const data: unknown = JSON.parse((ev as MessageEvent<string>).data);
      const event = { type, data } as ServerEvent;
      for (const l of listeners) l(event);
    });
  }
}

export function subscribe(listener: Listener): () => void {
  listeners.add(listener);
  if (!source) connect();
  return () => {
    listeners.delete(listener);
    if (listeners.size === 0 && source) {
      source.close();
      source = null;
    }
  };
}

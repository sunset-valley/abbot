import type { RoomEvent } from "./timeline";

/**
 * resource.invalidated (human-events.yaml ResourceInvalidatedSseEvent). SSE
 * payloads are not generated into the client types, so it is declared here.
 */
export interface ResourceInvalidated {
  tenant_id: string;
  resource: string;
  id: string;
  room_seq?: number;
}

export interface EventStreamHandlers {
  onRoomEvent: (event: RoomEvent) => void;
  onInvalidated: (hint: ResourceInvalidated) => void;
  /** Hints may have been lost; refetch every displayed hint-scoped resource. */
  onResync: () => void;
  onSessionExpired: () => void;
}

export interface EventSourceLike {
  addEventListener(type: string, listener: (event: MessageEvent) => void): void;
  close(): void;
  onerror: ((event: Event) => void) | null;
}

export type EventSourceFactory = (url: string) => EventSourceLike;

export interface EventStreamOptions {
  /** Current `roomId:room_seq` cursors, read again on every (re)connect. */
  cursors: () => string[];
  handlers: EventStreamHandlers;
  createSource?: EventSourceFactory;
  /** Delay before reconnect attempt `n` (0-based). */
  backoff?: (attempt: number) => number;
}

export function streamUrl(cursors: readonly string[]): string {
  const query = new URLSearchParams();
  for (const cursor of cursors) query.append("room", cursor);
  const search = query.toString();
  return search ? `/v0/events?${search}` : "/v0/events";
}

const defaultBackoff = (attempt: number) =>
  Math.min(1_000 * 2 ** attempt, 30_000);

function parse<T>(event: MessageEvent): T | undefined {
  try {
    return JSON.parse(String(event.data)) as T;
  } catch {
    return undefined;
  }
}

/**
 * One SSE connection to /v0/events. Events carry no SSE id, so a native
 * auto-reconnect would resume from a stale URL; this closes on error and
 * reconnects itself with the cursors the caller holds at that moment.
 */
export class EventStream {
  #options: EventStreamOptions;
  #source: EventSourceLike | undefined;
  #timer: ReturnType<typeof setTimeout> | undefined;
  #attempt = 0;
  #stopped = true;

  constructor(options: EventStreamOptions) {
    this.#options = options;
  }

  start() {
    this.#stopped = false;
    this.#connect();
  }

  /** Reconnects now, for example after the set of cursor Rooms changed. */
  restart() {
    if (this.#stopped) return;
    this.#clear();
    this.#connect();
  }

  /** Drops the connection and reconnects after the backoff delay. */
  recover() {
    if (this.#stopped) return;
    this.#clear();
    this.#scheduleReconnect();
  }

  stop() {
    this.#stopped = true;
    this.#clear();
  }

  #clear() {
    clearTimeout(this.#timer);
    this.#timer = undefined;
    this.#source?.close();
    this.#source = undefined;
  }

  #connect() {
    const { cursors, handlers } = this.#options;
    const create =
      this.#options.createSource ??
      ((url: string) =>
        new EventSource(url, { withCredentials: true }) as EventSourceLike);
    const source = create(streamUrl(cursors()));
    this.#source = source;
    source.addEventListener("room.event", (event) => {
      const value = parse<RoomEvent>(event);
      if (value) handlers.onRoomEvent(value);
    });
    source.addEventListener("resource.invalidated", (event) => {
      const value = parse<ResourceInvalidated>(event);
      if (value) handlers.onInvalidated(value);
    });
    source.addEventListener("stream.resync", () => {
      this.#attempt = 0;
      handlers.onResync();
    });
    source.addEventListener("session.expired", () => {
      this.stop();
      handlers.onSessionExpired();
    });
    source.onerror = () => {
      if (this.#source !== source) return;
      source.close();
      this.#source = undefined;
      if (!this.#stopped) this.#scheduleReconnect();
    };
  }

  #scheduleReconnect() {
    const delay = (this.#options.backoff ?? defaultBackoff)(this.#attempt);
    this.#attempt += 1;
    this.#timer = setTimeout(() => {
      this.#timer = undefined;
      if (!this.#stopped) this.#connect();
    }, delay);
  }
}

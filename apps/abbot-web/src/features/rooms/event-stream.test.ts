import {
  EventStream,
  streamUrl,
  type EventSourceLike,
  type EventStreamHandlers,
} from "./event-stream";

class FakeSource implements EventSourceLike {
  listeners = new Map<string, (event: MessageEvent) => void>();
  onerror: ((event: Event) => void) | null = null;
  closed = false;
  constructor(readonly url: string) {}
  addEventListener(type: string, listener: (event: MessageEvent) => void) {
    this.listeners.set(type, listener);
  }
  close() {
    this.closed = true;
  }
  emit(type: string, data: unknown) {
    this.listeners.get(type)?.(
      new MessageEvent(type, { data: JSON.stringify(data) }),
    );
  }
}

function setup(cursors: () => string[]) {
  const sources: FakeSource[] = [];
  const handlers: EventStreamHandlers = {
    onRoomEvent: vi.fn(),
    onInvalidated: vi.fn(),
    onResync: vi.fn(),
    onSessionExpired: vi.fn(),
  };
  const stream = new EventStream({
    cursors,
    handlers,
    createSource: (url) => {
      const source = new FakeSource(url);
      sources.push(source);
      return source;
    },
    backoff: () => 10,
  });
  return { stream, sources, handlers };
}

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

it("builds the cursor query", () => {
  expect(streamUrl([])).toBe("/v0/events");
  expect(streamUrl(["r1:5", "r2:0"])).toBe(
    "/v0/events?room=r1%3A5&room=r2%3A0",
  );
});

it("dispatches named events to their handlers", () => {
  const { stream, sources, handlers } = setup(() => []);
  stream.start();
  sources[0]!.emit("room.event", { room_seq: 1 });
  sources[0]!.emit("resource.invalidated", { resource: "room", id: "r1" });
  sources[0]!.emit("stream.resync", { reason: "connected" });
  expect(handlers.onRoomEvent).toHaveBeenCalledWith({ room_seq: 1 });
  expect(handlers.onInvalidated).toHaveBeenCalledWith({
    resource: "room",
    id: "r1",
  });
  expect(handlers.onResync).toHaveBeenCalledOnce();
});

it("reconnects after an error with the cursors current at that time", () => {
  let seq = 3;
  const { stream, sources } = setup(() => [`r1:${seq}`]);
  stream.start();
  expect(sources[0]!.url).toBe("/v0/events?room=r1%3A3");
  seq = 8;
  sources[0]!.onerror?.(new Event("error"));
  expect(sources[0]!.closed).toBe(true);
  vi.advanceTimersByTime(10);
  expect(sources[1]!.url).toBe("/v0/events?room=r1%3A8");
});

it("stops for good when the session expires", () => {
  const { stream, sources, handlers } = setup(() => []);
  stream.start();
  sources[0]!.emit("session.expired", {});
  sources[0]!.onerror?.(new Event("error"));
  vi.advanceTimersByTime(100);
  expect(handlers.onSessionExpired).toHaveBeenCalledOnce();
  expect(sources).toHaveLength(1);
});

it("restart replaces the connection", () => {
  const { stream, sources } = setup(() => []);
  stream.start();
  stream.restart();
  expect(sources[0]!.closed).toBe(true);
  expect(sources).toHaveLength(2);
  stream.stop();
  expect(sources[1]!.closed).toBe(true);
});

it("recover reconnects only after the backoff delay", () => {
  const { stream, sources } = setup(() => []);
  stream.start();
  stream.recover();
  expect(sources[0]!.closed).toBe(true);
  expect(sources).toHaveLength(1);
  vi.advanceTimersByTime(10);
  expect(sources).toHaveLength(2);
});

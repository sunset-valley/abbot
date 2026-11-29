import {
  activeRuns,
  addOwnMessage,
  applyRoomEvents,
  buildSegments,
  emptyLiveState,
  historyFromPages,
  mergeTimeline,
  rebaseLiveState,
  unreadAnchor,
  upsertRun,
  hasGap,
  visibleMessages,
  type Message,
  type MessagePage,
  type RoomEvent,
  type RoomRunStatus,
} from "./timeline";

const author = {
  id: "h1",
  tenant_id: "t1",
  kind: "human" as const,
  display_name: "Ada",
};

function message(id: string): Message {
  return {
    id,
    tenant_id: "t1",
    room_id: "r1",
    author,
    message_kind: "conversation",
    raw_message: id,
    segments: [{ type: "text", content: id }],
    attachments: [],
    created_at: "2026-11-28T10:00:00Z",
  };
}

function page(ids: string[], snapshot = 0): MessagePage {
  return {
    items: ids.map(message),
    page: { has_more: false },
    snapshot_room_seq: snapshot,
  };
}

function event(
  seq: number,
  type: string,
  payload: Record<string, unknown> = {},
): RoomEvent {
  return {
    event_id: `e${seq}`,
    tenant_id: "t1",
    room_id: "r1",
    room_seq: seq,
    occurred_at: "2026-11-28T10:00:00Z",
    event_type: type as RoomEvent["event_type"],
    payload: payload as RoomEvent["payload"],
  };
}

function run(
  id: string,
  status: RoomRunStatus["status"],
  ordinal = 1,
): RoomRunStatus {
  return {
    run_id: id,
    room_id: "r1",
    replied: false,
    agent: { id: "a1", kind: "agent", display_name: "Scout" },
    status,
    event_ordinal: ordinal,
    created_at: "2026-11-28T10:00:00Z",
    updated_at: "2026-11-28T10:00:00Z",
  };
}

const ids = (messages: Message[]) => messages.map((m) => m.id);

describe("historyFromPages", () => {
  it("orders older pages before newer ones and drops duplicates", () => {
    const newest = page(["m3", "m4"]);
    const older = page(["m1", "m2", "m3"]);
    expect(ids(historyFromPages([newest, older]))).toEqual([
      "m1",
      "m2",
      "m3",
      "m4",
    ]);
  });
});

describe("mergeTimeline", () => {
  it("appends live messages the history lacks", () => {
    const merged = mergeTimeline(
      [message("m1"), message("m2")],
      [message("m2"), message("m3")],
    );
    expect(ids(merged)).toEqual(["m1", "m2", "m3"]);
  });
});

describe("applyRoomEvents", () => {
  it("adds created messages, records their seq and advances the cursor", () => {
    const { state } = applyRoomEvents(emptyLiveState(5), [
      event(7, "message.created", { message: message("m2") }),
      event(6, "message.created", { message: message("m1") }),
    ]);
    expect(state.appliedSeq).toBe(7);
    expect(ids(state.messages)).toEqual(["m1", "m2"]);
    expect(state.seqByMessageId).toEqual({ m1: 6, m2: 7 });
  });

  it("skips events at or below the cursor", () => {
    const start = emptyLiveState(5);
    const { state } = applyRoomEvents(start, [
      event(5, "message.created", { message: message("m1") }),
    ]);
    expect(state).toBe(start);
  });

  it("advances over hidden and unknown events without projecting them", () => {
    const { state } = applyRoomEvents(emptyLiveState(1), [
      event(2, "message.hidden"),
      event(3, "future.event"),
    ]);
    expect(state.appliedSeq).toBe(3);
    expect(state.messages).toEqual([]);
  });

  it("records the seq of a message already added locally", () => {
    const own = addOwnMessage(emptyLiveState(1), message("m1"));
    const { state } = applyRoomEvents(own, [
      event(2, "message.created", { message: message("m1") }),
    ]);
    expect(ids(state.messages)).toEqual(["m1"]);
    expect(state.seqByMessageId.m1).toBe(2);
  });

  it("reports run status changes and stale projections", () => {
    const runs: RoomRunStatus[] = [];
    const { stale } = applyRoomEvents(
      emptyLiveState(0),
      [
        event(1, "agent_run.status_changed", { run: run("x", "active") }),
        event(2, "room.member.added"),
        event(3, "room.updated"),
      ],
      (changed) => runs.push(changed),
    );
    expect(runs.map((r) => r.run_id)).toEqual(["x"]);
    expect(stale).toEqual({ room: true, members: true });
  });
});

describe("rebaseLiveState", () => {
  it("keeps the higher cursor and drops messages the page now has", () => {
    const live = applyRoomEvents(emptyLiveState(3), [
      event(4, "message.created", { message: message("m4") }),
      event(5, "message.created", { message: message("m5") }),
    ]).state;
    const rebased = rebaseLiveState(live, page(["m3", "m4"], 4));
    expect(rebased.appliedSeq).toBe(5);
    expect(ids(rebased.messages)).toEqual(["m5"]);
  });

  it("starts from the snapshot without earlier state", () => {
    expect(rebaseLiveState(undefined, page([], 9))).toEqual(emptyLiveState(9));
  });
});

describe("runs", () => {
  it("replaces a run by id, ignoring older ordinals", () => {
    let runs = upsertRun([], run("x", "active", 2));
    runs = upsertRun(runs, run("x", "completed", 1));
    expect(runs[0]!.status).toBe("active");
    runs = upsertRun(runs, run("x", "completed", 3));
    expect(activeRuns(runs)).toEqual([]);
  });
});

describe("unreadAnchor", () => {
  it("finds the first message after the cursor", () => {
    const anchor = unreadAnchor(
      [
        event(4, "room.member.added"),
        event(6, "message.created", { message: message("m6") }),
        event(5, "message.created", { message: message("m5") }),
      ],
      4,
    );
    expect(anchor.messageId).toBe("m5");
    expect(anchor.seqByMessageId).toEqual({ m5: 5, m6: 6 });
  });

  it("skips hidden agent runtime messages when anchoring", () => {
    const hidden = { ...message("m5"), message_kind: "agent_runtime" as const };
    const anchor = unreadAnchor(
      [
        event(5, "message.created", { message: hidden }),
        event(6, "message.created", { message: message("m6") }),
      ],
      4,
    );
    expect(anchor.messageId).toBe("m6");
  });

  it("has no anchor when nothing was posted after the cursor", () => {
    expect(unreadAnchor([event(5, "room.updated")], 4).messageId).toBe(
      undefined,
    );
  });
});

describe("buildSegments", () => {
  const scout = { actorId: "a1", kind: "agent" as const, label: "Scout" };

  it("turns picked mentions into references that rebuild the text", () => {
    const text = "Hi @Scout, look at this";
    const segments = buildSegments(text, [scout]);
    expect(segments).toEqual([
      { type: "text", content: "Hi " },
      {
        type: "reference",
        content: "@Scout",
        target: "a1",
        target_type: "agent",
      },
      { type: "text", content: ", look at this" },
    ]);
    expect(segments.map((s) => s.content).join("")).toBe(text);
  });

  it("prefers the longest label and maps humans to user references", () => {
    const segments = buildSegments("@Ada Lovelace", [
      { actorId: "h1", kind: "human", label: "Ada" },
      { actorId: "h2", kind: "human", label: "Ada Lovelace" },
    ]);
    expect(segments).toEqual([
      {
        type: "reference",
        content: "@Ada Lovelace",
        target: "h2",
        target_type: "user",
      },
    ]);
  });

  it("leaves text alone when the mention was deleted", () => {
    expect(buildSegments("hello", [scout])).toEqual([
      { type: "text", content: "hello" },
    ]);
  });
});

describe("visibility and gaps", () => {
  it("hides agent runtime input messages", () => {
    const hidden = { ...message("m2"), message_kind: "agent_runtime" as const };
    expect(ids(visibleMessages([message("m1"), hidden]))).toEqual(["m1"]);
  });

  it("treats an active run that already replied as done", () => {
    expect(activeRuns([{ ...run("x", "active"), replied: true }])).toEqual([]);
  });

  it("detects a skipped room_seq", () => {
    expect(hasGap(emptyLiveState(4), event(5, "room.updated"))).toBe(false);
    expect(hasGap(emptyLiveState(4), event(7, "room.updated"))).toBe(true);
  });
});

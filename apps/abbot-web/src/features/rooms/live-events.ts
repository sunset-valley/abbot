import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useRef } from "react";
import { sessionKey } from "@/features/auth/session";
import { EventStream } from "./event-stream";
import {
  applyReadState,
  applyRunStatus,
  putReadState,
  roomKeys,
  useRoomLive,
} from "./queries";
import { applyRoomEvents, hasGap, type RoomLiveState } from "./timeline";

/**
 * Keeps one /v0/events connection for the signed-in Human. The open Room, once
 * its history is loaded, is followed with a cursor; every other Room arrives
 * as an invalidation hint that refreshes the Room list.
 */
export function useLiveEvents(
  tenantId: string,
  openRoomId: string | undefined,
) {
  const client = useQueryClient();
  const seeded = useRoomLive(openRoomId ?? "") != null && !!openRoomId;
  const cursorKey = seeded ? openRoomId : undefined;
  const cursorRoom = useRef<string | undefined>(undefined);
  const streamRef = useRef<EventStream | undefined>(undefined);

  useEffect(() => {
    const listKey = roomKeys.list(tenantId);
    const stream = new EventStream({
      cursors: () => {
        const roomId = cursorRoom.current;
        const state = roomId
          ? client.getQueryData<RoomLiveState>(roomKeys.live(roomId))
          : undefined;
        return roomId && state ? [`${roomId}:${state.appliedSeq}`] : [];
      },
      handlers: {
        onRoomEvent: (event) => {
          const key = roomKeys.live(event.room_id);
          const state = client.getQueryData<RoomLiveState>(key);
          if (!state) return;
          // A skipped room_seq means lost events: resume from the cursor.
          if (hasGap(state, event)) {
            streamRef.current?.recover();
            return;
          }
          const applied = applyRoomEvents(state, [event], (run) =>
            applyRunStatus(client, event.room_id, run),
          );
          if (applied.state !== state) client.setQueryData(key, applied.state);
          if (applied.stale.room) {
            void client.invalidateQueries({
              queryKey: roomKeys.detail(event.room_id),
              exact: true,
            });
          }
          if (applied.stale.members) {
            void client.invalidateQueries({
              queryKey: roomKeys.members(event.room_id),
            });
          }
          if (event.event_type === "message.created" || applied.stale.room)
            void client.invalidateQueries({ queryKey: listKey });
        },
        onInvalidated: (hint) => {
          // Settings lists: a Computer connecting or an Agent changing.
          if (hint.resource === "computers" || hint.resource === "agents") {
            void client.invalidateQueries({
              queryKey: [hint.resource, tenantId],
            });
            return;
          }
          if (hint.resource !== "room") return;
          void client.invalidateQueries({ queryKey: listKey });
          void client.invalidateQueries({
            queryKey: roomKeys.detail(hint.id),
            exact: true,
          });
        },
        onResync: () => {
          void client.invalidateQueries({ queryKey: listKey });
          const roomId = cursorRoom.current;
          if (roomId)
            void client.invalidateQueries({ queryKey: roomKeys.runs(roomId) });
        },
        onSessionExpired: () => client.setQueryData(sessionKey, null),
      },
    });
    streamRef.current = stream;
    stream.start();
    return () => {
      stream.stop();
      streamRef.current = undefined;
    };
  }, [client, tenantId]);

  useEffect(() => {
    if (cursorRoom.current === cursorKey) return;
    cursorRoom.current = cursorKey;
    streamRef.current?.restart();
  }, [cursorKey]);
}

const READ_FLUSH_DELAY = 400;

/**
 * Advances the Human's read cursor for one Room. Calls only raise the target;
 * writes are batched and retried on the next advance after a failure.
 */
export function useReadAdvancer(
  tenantId: string,
  roomId: string,
  initialReadThrough: number,
) {
  const client = useQueryClient();
  const acknowledged = useRef(initialReadThrough);
  const target = useRef(initialReadThrough);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const inFlight = useRef(false);

  const flush = useCallback(async () => {
    timer.current = undefined;
    if (inFlight.current || target.current <= acknowledged.current) return;
    inFlight.current = true;
    const through = target.current;
    let failed = false;
    try {
      const state = await putReadState(roomId, through);
      acknowledged.current = Math.max(
        acknowledged.current,
        state.read_through_room_seq,
      );
      applyReadState(client, tenantId, roomId, acknowledged.current);
    } catch {
      // The next advance retries; the cursor is monotonic server-side.
      failed = true;
    } finally {
      inFlight.current = false;
    }
    if (!failed && target.current > acknowledged.current && !timer.current)
      timer.current = setTimeout(() => void flush(), READ_FLUSH_DELAY);
  }, [client, roomId, tenantId]);

  useEffect(
    () => () => {
      if (timer.current) {
        clearTimeout(timer.current);
        void flush();
      }
    },
    [flush],
  );

  return useCallback(
    (seq: number) => {
      target.current = Math.max(target.current, seq);
      if (target.current > acknowledged.current && !timer.current)
        timer.current = setTimeout(() => void flush(), READ_FLUSH_DELAY);
    },
    [flush],
  );
}

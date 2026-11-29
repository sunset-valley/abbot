import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from "@tanstack/react-query";
import { ApiError, api, unwrap, type Schemas } from "@/lib/api";
import {
  addOwnMessage,
  emptyLiveState,
  rebaseLiveState,
  upsertRun,
  type Message,
  type RoomLiveState,
  type RoomRunStatus,
} from "./timeline";

export type RoomListItem = Schemas["RoomListItem"];
export type RoomMember = Schemas["RoomMember"];
export type AttachmentUpload = Schemas["MessageAttachmentUpload"];

export const roomKeys = {
  list: (tenantId: string) => ["rooms", tenantId] as const,
  detail: (roomId: string) => ["room", roomId] as const,
  members: (roomId: string) => ["room", roomId, "members"] as const,
  messages: (roomId: string) => ["room", roomId, "messages"] as const,
  live: (roomId: string) => ["room", roomId, "live"] as const,
  runs: (roomId: string) => ["room", roomId, "runs"] as const,
};

const PAGE_LIMIT = 200;
const MESSAGE_PAGE_LIMIT = 50;

/** Every Room the caller is in, read through all pages. */
export function useRooms(tenantId: string) {
  return useQuery({
    queryKey: roomKeys.list(tenantId),
    queryFn: async () => {
      const items: RoomListItem[] = [];
      let cursor: string | undefined;
      do {
        const page = unwrap(
          await api.GET("/v0/tenants/{tenantId}/rooms", {
            params: {
              path: { tenantId },
              query: { limit: PAGE_LIMIT, cursor },
            },
          }),
        );
        items.push(...page.items);
        cursor = page.page.has_more ? page.page.next_cursor : undefined;
      } while (cursor);
      return items;
    },
    staleTime: 30_000,
  });
}

export function useCreateRoom(tenantId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (name: string) =>
      unwrap(
        await api.POST("/v0/tenants/{tenantId}/rooms", {
          params: { path: { tenantId } },
          body: { name },
        }),
      ),
    onSuccess: () =>
      client.invalidateQueries({ queryKey: roomKeys.list(tenantId) }),
  });
}

export function useRoom(roomId: string) {
  return useQuery({
    queryKey: roomKeys.detail(roomId),
    queryFn: async () =>
      unwrap(
        await api.GET("/v0/rooms/{roomId}", {
          params: { path: { roomId } },
        }),
      ),
  });
}

export function useRoomMembers(roomId: string) {
  return useQuery({
    queryKey: roomKeys.members(roomId),
    queryFn: async () => {
      const items: RoomMember[] = [];
      let cursor: string | undefined;
      do {
        const page = unwrap(
          await api.GET("/v0/rooms/{roomId}/members", {
            params: {
              path: { roomId },
              query: { limit: PAGE_LIMIT, cursor },
            },
          }),
        );
        items.push(...page.items);
        cursor = page.page.has_more ? page.page.next_cursor : undefined;
      } while (cursor);
      return items;
    },
    staleTime: 60_000,
  });
}

/**
 * Message history, newest page first. Fetching the newest page re-bases the
 * live state on its snapshot, so the event cursor always matches the pages.
 */
export function useRoomMessages(roomId: string) {
  const client = useQueryClient();
  return useInfiniteQuery({
    queryKey: roomKeys.messages(roomId),
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const page = unwrap(
        await api.GET("/v0/rooms/{roomId}/messages", {
          params: {
            path: { roomId },
            query: { limit: MESSAGE_PAGE_LIMIT, cursor: pageParam },
          },
        }),
      );
      if (pageParam === undefined)
        client.setQueryData<RoomLiveState>(roomKeys.live(roomId), (state) =>
          rebaseLiveState(state, page),
        );
      return page;
    },
    getNextPageParam: (page) =>
      page.page.has_more ? page.page.next_cursor : undefined,
    staleTime: Number.POSITIVE_INFINITY,
    refetchOnWindowFocus: false,
  });
}

/** Live state kept in the cache; written only by the stream and senders. */
export function useRoomLive(roomId: string) {
  return useQuery<RoomLiveState | null>({
    queryKey: roomKeys.live(roomId),
    queryFn: () => null,
    enabled: false,
    staleTime: Number.POSITIVE_INFINITY,
  }).data;
}

export function useRunStatuses(roomId: string) {
  return useQuery({
    queryKey: roomKeys.runs(roomId),
    queryFn: async () =>
      unwrap(
        await api.GET("/v0/rooms/{roomId}/run-statuses", {
          params: { path: { roomId } },
        }),
      ).items,
  });
}

export function applyRunStatus(
  client: QueryClient,
  roomId: string,
  run: RoomRunStatus,
) {
  client.setQueryData<RoomRunStatus[]>(roomKeys.runs(roomId), (runs) =>
    upsertRun(runs ?? [], run),
  );
}

export function useCancelRun(roomId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (runId: string) =>
      unwrap(
        await api.POST("/v0/rooms/{roomId}/runs/{runId}/cancel", {
          params: { path: { roomId, runId } },
          body: { request_id: crypto.randomUUID() },
        }),
      ),
    onSuccess: () =>
      client.invalidateQueries({ queryKey: roomKeys.runs(roomId) }),
  });
}

export interface SendInput {
  idempotencyKey: string;
  body: Schemas["MessageCreateRequest"];
}

export function useSendMessage(roomId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({ idempotencyKey, body }: SendInput) =>
      unwrap(
        await api.POST("/v0/rooms/{roomId}/messages", {
          params: {
            path: { roomId },
            header: { "Idempotency-Key": idempotencyKey },
          },
          body,
        }),
      ),
    onSuccess: (message: Message) =>
      client.setQueryData<RoomLiveState>(roomKeys.live(roomId), (state) =>
        addOwnMessage(state ?? emptyLiveState(0), message),
      ),
  });
}

/** Stores one attachment for a later Message (multipart, so plain fetch). */
export async function uploadAttachment(
  roomId: string,
  file: File,
  signal?: AbortSignal,
): Promise<AttachmentUpload> {
  const form = new FormData();
  form.append("filename", file.name);
  if (file.type) form.append("media_type", file.type);
  form.append("content", file, file.name);
  const response = await globalThis.fetch(
    `/v0/rooms/${encodeURIComponent(roomId)}/message-attachment-uploads`,
    {
      method: "POST",
      credentials: "include",
      headers: { "Idempotency-Key": crypto.randomUUID() },
      body: form,
      signal,
    },
  );
  const body: unknown = await response.json().catch(() => undefined);
  if (!response.ok) {
    const detail = (body as { error?: { code?: string; message?: string } })
      ?.error;
    throw new ApiError(
      response.status,
      detail?.code ?? `HTTP_${response.status}`,
      detail?.message ?? response.statusText,
    );
  }
  return body as AttachmentUpload;
}

export async function cancelAttachment(roomId: string, uploadId: string) {
  await api.DELETE(
    "/v0/rooms/{roomId}/message-attachment-uploads/{attachmentUploadId}",
    { params: { path: { roomId, attachmentUploadId: uploadId } } },
  );
}

/** Catch-up page of Room Events after a sequence. */
export async function fetchRoomEvents(roomId: string, after: number) {
  return unwrap(
    await api.GET("/v0/rooms/{roomId}/events", {
      params: { path: { roomId }, query: { after, limit: PAGE_LIMIT } },
    }),
  );
}

export async function putReadState(roomId: string, throughRoomSeq: number) {
  return unwrap(
    await api.PUT("/v0/rooms/{roomId}/read-state", {
      params: { path: { roomId } },
      body: { through_room_seq: throughRoomSeq },
    }),
  );
}

/** Reflects a new read cursor in the cached Room list. */
export function applyReadState(
  client: QueryClient,
  tenantId: string,
  roomId: string,
  readThrough: number,
) {
  let exact = true;
  client.setQueryData<RoomListItem[]>(roomKeys.list(tenantId), (rooms) =>
    rooms?.map((room) => {
      if (room.id !== roomId || room.read_through_room_seq >= readThrough)
        return room;
      // Reading through the latest event zeroes the counts; a partial read
      // needs TeamHub to recount the rest.
      exact = readThrough >= room.latest_room_seq;
      return {
        ...room,
        read_through_room_seq: readThrough,
        unread_message_count: exact ? 0 : room.unread_message_count,
        unread_mention_count: exact ? 0 : room.unread_mention_count,
      };
    }),
  );
  if (!exact)
    void client.invalidateQueries({ queryKey: roomKeys.list(tenantId) });
}

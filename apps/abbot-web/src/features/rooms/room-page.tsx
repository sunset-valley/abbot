import { Square, Users } from "lucide-react";
import { useCallback, useState } from "react";
import { useParams } from "react-router";
import { Avatar } from "@/components/ui/avatar";
import { EmptyState } from "@/components/ui/empty-state";
import { Spinner } from "@/components/ui/spinner";
import { useSession } from "@/features/auth/session";
import { t } from "@/i18n";
import { ApiError } from "@/lib/api";
import { Composer } from "./composer";
import {
  FilePreviewPanel,
  PreviewProvider,
  type Attachment,
} from "./file-preview";
import { roomTitle } from "./format";
import {
  useCancelRun,
  useRoom,
  useRoomMembers,
  useRooms,
  useRunStatuses,
} from "./queries";
import { activeRuns } from "./timeline";
import { TimelineView } from "./timeline-view";

function RunBar({ roomId }: { roomId: string }) {
  const runs = useRunStatuses(roomId);
  const cancel = useCancelRun(roomId);
  const active = activeRuns(runs.data ?? []);
  if (active.length === 0) return null;
  return (
    <div className="flex flex-col gap-1 px-5 pb-2">
      {active.map((run) => (
        <div
          key={run.run_id}
          className="flex items-center gap-2 text-[12.5px] text-muted"
        >
          <Avatar
            id={run.agent.id}
            name={run.agent.display_name}
            kind="agent"
            size={18}
          />
          <span className="animate-pulse">
            {t("chat.replying", { name: run.agent.display_name })}
          </span>
          <button
            type="button"
            onClick={() => cancel.mutate(run.run_id)}
            disabled={cancel.isPending && cancel.variables === run.run_id}
            className="ml-1 flex h-6 items-center gap-1 rounded-sm px-1.5 text-[12px] font-medium text-muted hover:bg-hover hover:text-ink disabled:opacity-50"
          >
            <Square className="size-3 fill-current" />
            {t("chat.stop")}
          </button>
        </div>
      ))}
    </div>
  );
}

function RoomView({
  roomId,
  tenantId,
  readThrough,
  latestSeq,
}: {
  roomId: string;
  tenantId: string;
  readThrough: number | undefined;
  latestSeq: number | undefined;
}) {
  const room = useRoom(roomId);
  const members = useRoomMembers(roomId);
  const session = useSession();
  const [sent, setSent] = useState(0);
  // Frozen for this visit, so the divider stays put while reading advances.
  const [visit] = useState({ readThrough, latestSeq });
  const [preview, setPreview] = useState<Attachment>();
  const closePreview = useCallback(() => setPreview(undefined), []);
  const selfIds = new Set(
    session.data?.identity.actors.map((actor) => actor.id) ?? [],
  );

  if (room.isPending)
    return (
      <div className="grid h-full place-items-center text-faint">
        <Spinner />
      </div>
    );
  if (room.isError) {
    const missing = room.error instanceof ApiError && room.error.status === 404;
    return (
      <EmptyState
        title={missing ? t("rooms.notFound") : t("error.title")}
        description={missing ? undefined : t("error.hint")}
      />
    );
  }

  const title = roomTitle(room.data);
  const memberCount = members.data?.length;

  return (
    <div className="flex h-full">
      <PreviewProvider onOpen={setPreview}>
        <div className="flex min-w-0 flex-1 flex-col bg-canvas">
          <header className="flex h-14 shrink-0 items-center gap-3 border-b border-line px-5">
            <h2 className="truncate text-[15px] font-semibold">{title}</h2>
            {memberCount !== undefined && room.data.kind !== "direct" && (
              <span className="flex items-center gap-1 text-[12.5px] text-faint">
                <Users className="size-3.5" />
                {t("rooms.members", { count: String(memberCount) })}
              </span>
            )}
          </header>
          <TimelineView
            roomId={roomId}
            tenantId={tenantId}
            readThrough={visit.readThrough}
            latestSeq={visit.latestSeq}
            selfIds={selfIds}
            scrollToBottomSignal={sent}
          />
          <RunBar roomId={roomId} />
          <Composer
            roomId={roomId}
            roomName={title}
            members={members.data ?? []}
            selfIds={selfIds}
            onSent={() => setSent((count) => count + 1)}
          />
        </div>
      </PreviewProvider>
      {preview && (
        <FilePreviewPanel attachment={preview} onClose={closePreview} />
      )}
    </div>
  );
}

/** /t/:tenantId/rooms/:roomId. TeamHub links point here; keep the shape. */
export function RoomPage() {
  const { tenantId = "", roomId = "" } = useParams();
  const rooms = useRooms(tenantId);
  if (rooms.isPending)
    return (
      <div className="grid h-full place-items-center text-faint">
        <Spinner />
      </div>
    );
  const listed = rooms.data?.find((room) => room.id === roomId);
  return (
    <RoomView
      key={roomId}
      roomId={roomId}
      tenantId={tenantId}
      readThrough={listed?.read_through_room_seq}
      latestSeq={listed?.latest_room_seq}
    />
  );
}

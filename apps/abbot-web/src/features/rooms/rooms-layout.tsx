import { MessagesSquare, Plus } from "lucide-react";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { NavLink, Outlet, useNavigate, useParams } from "react-router";
import { Avatar } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { cn } from "@/components/ui/cn";
import { EmptyState } from "@/components/ui/empty-state";
import { Spinner } from "@/components/ui/spinner";
import { useSession } from "@/features/auth/session";
import { t } from "@/i18n";
import { ApiError } from "@/lib/api";
import { formatListTime, roomTitle, sortRooms } from "./format";
import { useCreateRoom, useRooms, type RoomListItem } from "./queries";

function NewRoomForm({
  tenantId,
  onDone,
}: {
  tenantId: string;
  onDone: () => void;
}) {
  const [name, setName] = useState("");
  const input = useRef<HTMLInputElement>(null);
  // The form opens on an explicit click, so focusing it is expected.
  useEffect(() => input.current?.focus(), []);
  const create = useCreateRoom(tenantId);
  const navigate = useNavigate();
  const error =
    create.error instanceof ApiError && create.error.status === 409
      ? t("rooms.nameTaken")
      : create.error
        ? t("rooms.createFailed")
        : undefined;

  const submit = (event: FormEvent) => {
    event.preventDefault();
    const trimmed = name.trim();
    if (!trimmed) return;
    create.mutate(trimmed, {
      onSuccess: (room) => {
        onDone();
        void navigate(`/t/${tenantId}/rooms/${room.id}`);
      },
    });
  };

  return (
    <form onSubmit={submit} className="flex flex-col gap-2 px-3 pb-3">
      <input
        ref={input}
        value={name}
        maxLength={120}
        onChange={(event) => setName(event.target.value)}
        onKeyDown={(event) => event.key === "Escape" && onDone()}
        placeholder={t("rooms.namePlaceholder")}
        aria-label={t("rooms.namePlaceholder")}
        className="h-9 rounded-md border border-line bg-raised px-3 text-sm placeholder:text-faint focus:border-accent focus:ring-3 focus:ring-accent-soft focus:outline-none"
      />
      {error && <p className="text-[12.5px] text-danger">{error}</p>}
      <div className="flex justify-end gap-1.5">
        <Button variant="ghost" size="sm" onClick={onDone}>
          {t("rooms.cancel")}
        </Button>
        <Button
          type="submit"
          size="sm"
          loading={create.isPending}
          disabled={!name.trim()}
        >
          {t("rooms.create")}
        </Button>
      </div>
    </form>
  );
}

function preview(room: RoomListItem, selfIds: ReadonlySet<string>) {
  const latest = room.latest_message;
  if (!latest) return room.description ?? "";
  const text = latest.raw_message.trim() || t("chat.attachment");
  if (room.kind === "direct" && !selfIds.has(latest.author.id)) return text;
  const author = selfIds.has(latest.author.id)
    ? t("chat.you")
    : latest.author.display_name;
  return `${author}: ${text}`;
}

function RoomRow({
  room,
  tenantId,
  selfIds,
}: {
  room: RoomListItem;
  tenantId: string;
  selfIds: ReadonlySet<string>;
}) {
  const title = roomTitle(room);
  const unread = room.unread_message_count;
  const mentions = room.unread_mention_count;
  const peer = room.kind === "direct" ? room.direct_peer : undefined;
  return (
    <NavLink
      to={`/t/${tenantId}/rooms/${room.id}`}
      className={({ isActive }) =>
        cn(
          "flex items-center gap-3 rounded-md px-2.5 py-2 transition-colors",
          isActive ? "bg-hover" : "hover:bg-hover/60",
        )
      }
    >
      <Avatar
        id={peer?.id ?? room.id}
        name={title}
        kind={peer?.kind ?? "agent"}
        size={34}
      />
      <div className="min-w-0 flex-1">
        <div className="flex items-baseline gap-2">
          <span
            className={cn(
              "truncate text-[13.5px]",
              unread > 0 ? "font-semibold text-ink" : "font-medium",
            )}
          >
            {title}
          </span>
          {room.latest_message && (
            <span className="ml-auto shrink-0 text-[11.5px] text-faint">
              {formatListTime(room.latest_message.created_at)}
            </span>
          )}
        </div>
        <div className="flex items-center gap-2">
          <span
            className={cn(
              "truncate text-[12.5px]",
              unread > 0 ? "text-muted" : "text-faint",
            )}
          >
            {preview(room, selfIds)}
          </span>
          {mentions > 0 ? (
            <span
              className="ml-auto grid h-[18px] min-w-[18px] shrink-0 place-items-center rounded-full bg-marker px-1.5 text-[11px] font-semibold text-white"
              title={t("rooms.unreadMentions", { count: String(mentions) })}
            >
              @
            </span>
          ) : unread > 0 ? (
            <span
              className="ml-auto grid h-[18px] min-w-[18px] shrink-0 place-items-center rounded-full bg-accent px-1.5 text-[11px] font-semibold text-on-accent"
              title={t("rooms.unread", { count: String(unread) })}
            >
              {unread > 99 ? "99+" : unread}
            </span>
          ) : null}
        </div>
      </div>
    </NavLink>
  );
}

/** Chat section: the Room list beside the open Room. */
export function RoomsLayout() {
  const { tenantId = "" } = useParams();
  const rooms = useRooms(tenantId);
  const session = useSession();
  const [creating, setCreating] = useState(false);
  const selfIds = new Set(
    session.data?.identity.actors.map((actor) => actor.id) ?? [],
  );

  return (
    <div className="flex h-full">
      <section className="flex w-72 shrink-0 flex-col border-r border-line bg-surface/60">
        <header className="flex h-14 items-center justify-between px-4">
          <h1 className="text-[15px] font-semibold">{t("nav.rooms")}</h1>
          <button
            type="button"
            onClick={() => setCreating(true)}
            title={t("rooms.new")}
            aria-label={t("rooms.new")}
            className="grid size-8 place-items-center rounded-md text-muted hover:bg-hover hover:text-ink [&_svg]:size-[18px]"
          >
            <Plus />
          </button>
        </header>
        {creating && (
          <NewRoomForm tenantId={tenantId} onDone={() => setCreating(false)} />
        )}
        <div className="min-h-0 flex-1 overflow-y-auto px-2 pb-3">
          {rooms.isPending ? (
            <div className="grid place-items-center py-10 text-faint">
              <Spinner />
            </div>
          ) : rooms.isError ? (
            <p className="px-3 py-6 text-center text-muted">
              {t("rooms.loadError")}
            </p>
          ) : rooms.data.length === 0 ? (
            <div className="px-3 py-10 text-center">
              <p className="font-medium">{t("rooms.empty")}</p>
              <p className="mt-1 text-[13px] text-muted">
                {t("rooms.emptyHint")}
              </p>
            </div>
          ) : (
            <nav className="flex flex-col gap-0.5">
              {sortRooms(rooms.data).map((room) => (
                <RoomRow
                  key={room.id}
                  room={room}
                  tenantId={tenantId}
                  selfIds={selfIds}
                />
              ))}
            </nav>
          )}
        </div>
      </section>
      <div className="min-w-0 flex-1">
        <Outlet />
      </div>
    </div>
  );
}

export function ChatHome() {
  return <EmptyState icon={<MessagesSquare />} title={t("rooms.select")} />;
}

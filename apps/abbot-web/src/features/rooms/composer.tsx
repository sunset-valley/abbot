import { ArrowUp, Paperclip, X } from "lucide-react";
import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ChangeEvent,
  type ClipboardEvent,
  type DragEvent,
  type KeyboardEvent,
} from "react";
import { Avatar } from "@/components/ui/avatar";
import { cn } from "@/components/ui/cn";
import { Spinner } from "@/components/ui/spinner";
import { t } from "@/i18n";
import {
  cancelAttachment,
  uploadAttachment,
  useSendMessage,
  type AttachmentUpload,
  type RoomMember,
} from "./queries";
import { buildSegments, type Mention } from "./timeline";

const MAX_ATTACHMENTS = 5;
const MENTION_QUERY = /(?:^|\s)@([^\s@]{0,40})$/u;

interface PendingFile {
  localId: string;
  file: File;
  status: "uploading" | "ready" | "error";
  upload?: AttachmentUpload;
  controller: AbortController;
}

function useAttachments(roomId: string) {
  const [files, setFiles] = useState<PendingFile[]>([]);
  const [notice, setNotice] = useState<string>();

  const update = (localId: string, patch: Partial<PendingFile>) =>
    setFiles((current) =>
      current.map((file) =>
        file.localId === localId ? { ...file, ...patch } : file,
      ),
    );

  const add = (incoming: File[]) => {
    setNotice(undefined);
    const room = MAX_ATTACHMENTS - files.length;
    if (incoming.length > room) setNotice(t("chat.tooManyAttachments"));
    const accepted = incoming.slice(0, Math.max(room, 0)).map((file) => ({
      localId: crypto.randomUUID(),
      file,
      status: "uploading" as const,
      controller: new AbortController(),
    }));
    setFiles((current) => [...current, ...accepted]);
    for (const pending of accepted) {
      uploadAttachment(roomId, pending.file, pending.controller.signal).then(
        (upload) => update(pending.localId, { status: "ready", upload }),
        () => {
          if (pending.controller.signal.aborted) return;
          update(pending.localId, { status: "error" });
          setNotice(t("chat.uploadFailed", { name: pending.file.name }));
        },
      );
    }
  };

  const remove = (localId: string) => {
    const pending = files.find((file) => file.localId === localId);
    if (!pending) return;
    pending.controller.abort();
    if (pending.upload) void cancelAttachment(roomId, pending.upload.id);
    setFiles((current) => current.filter((file) => file.localId !== localId));
  };

  return {
    files,
    notice,
    add,
    remove,
    clear: () => setFiles([]),
    uploading: files.some((file) => file.status === "uploading"),
    readyIds: files.flatMap((file) =>
      file.status === "ready" && file.upload ? [file.upload.id] : [],
    ),
  };
}

export function Composer({
  roomId,
  roomName,
  members,
  selfIds,
  onSent,
}: {
  roomId: string;
  roomName: string;
  members: readonly RoomMember[];
  selfIds: ReadonlySet<string>;
  onSent: () => void;
}) {
  const [text, setText] = useState("");
  // Picked mentions only shape the request at send time; no render needs them.
  const mentions = useRef<Mention[]>([]);
  const [caret, setCaret] = useState(0);
  const [highlight, setHighlight] = useState(0);
  const [dismissedAt, setDismissedAt] = useState<number>();
  // One key per distinct request, so a retried send cannot post twice.
  const idempotency = useRef<{ key: string; request: string }>(undefined);
  const textarea = useRef<HTMLTextAreaElement>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  const attachments = useAttachments(roomId);
  const send = useSendMessage(roomId);

  // Opening a Room is a request to talk in it.
  useEffect(() => textarea.current?.focus(), []);

  useLayoutEffect(() => {
    const element = textarea.current;
    if (!element) return;
    element.style.height = "auto";
    element.style.height = `${Math.min(element.scrollHeight, 240)}px`;
  }, [text]);

  const query =
    dismissedAt === caret
      ? undefined
      : MENTION_QUERY.exec(text.slice(0, caret));
  const needle = query?.[1]!.toLocaleLowerCase();
  const candidates =
    needle === undefined
      ? []
      : members
          .filter(
            (member) =>
              !selfIds.has(member.actor.id) &&
              member.actor.display_name.toLocaleLowerCase().includes(needle),
          )
          .slice(0, 8);
  const popoverOpen = !!query;

  const pick = (member: RoomMember) => {
    if (!query) return;
    const start = caret - query[1]!.length - 1;
    const label = member.actor.display_name;
    const inserted = `@${label} `;
    const next = text.slice(0, start) + inserted + text.slice(caret);
    setText(next);
    mentions.current = [
      ...mentions.current.filter(
        (mention) => mention.actorId !== member.actor.id,
      ),
      { actorId: member.actor.id, kind: member.actor.kind, label },
    ];
    const position = start + inserted.length;
    setCaret(position);
    requestAnimationFrame(() => {
      textarea.current?.focus();
      textarea.current?.setSelectionRange(position, position);
    });
  };

  const trimmed = text.trim();
  const canSend =
    !send.isPending &&
    !attachments.uploading &&
    (trimmed.length > 0 || attachments.readyIds.length > 0);

  const submit = () => {
    if (!canSend) return;
    const body = {
      raw_message: trimmed,
      segments: trimmed ? buildSegments(trimmed, mentions.current) : [],
      ...(attachments.readyIds.length > 0 && {
        attachment_upload_ids: attachments.readyIds,
      }),
    };
    const request = JSON.stringify(body);
    if (idempotency.current?.request !== request)
      idempotency.current = { key: crypto.randomUUID(), request };
    send.mutate(
      { idempotencyKey: idempotency.current.key, body },
      {
        onSuccess: () => {
          idempotency.current = undefined;
          setText("");
          mentions.current = [];
          setCaret(0);
          attachments.clear();
          onSent();
        },
      },
    );
  };

  const onChange = (event: ChangeEvent<HTMLTextAreaElement>) => {
    setText(event.target.value);
    setCaret(event.target.selectionStart);
    setHighlight(0);
    setDismissedAt(undefined);
  };

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.nativeEvent.isComposing) return;
    if (popoverOpen && candidates.length > 0) {
      if (event.key === "ArrowDown" || event.key === "ArrowUp") {
        event.preventDefault();
        const step = event.key === "ArrowDown" ? 1 : -1;
        setHighlight(
          (current) => (current + step + candidates.length) % candidates.length,
        );
        return;
      }
      if (event.key === "Enter" || event.key === "Tab") {
        event.preventDefault();
        pick(candidates[Math.min(highlight, candidates.length - 1)]!);
        return;
      }
    }
    if (popoverOpen && event.key === "Escape") {
      event.preventDefault();
      setDismissedAt(caret);
      return;
    }
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      submit();
    }
  };

  const onPaste = (event: ClipboardEvent<HTMLTextAreaElement>) => {
    const files = [...event.clipboardData.files];
    if (files.length === 0) return;
    event.preventDefault();
    attachments.add(files);
  };

  const onDrop = (event: DragEvent<HTMLDivElement>) => {
    const files = [...event.dataTransfer.files];
    if (files.length === 0) return;
    event.preventDefault();
    attachments.add(files);
  };

  const error = send.isError ? t("chat.sendFailed") : attachments.notice;

  return (
    <div className="px-5 pb-5">
      <div
        onDragOver={(event) => event.preventDefault()}
        onDrop={onDrop}
        className="relative rounded-lg border border-line bg-raised shadow-card focus-within:border-line-strong"
      >
        {popoverOpen && (
          <div
            role="listbox"
            aria-label={t("chat.mention")}
            className="absolute bottom-full left-2 mb-2 w-72 overflow-hidden rounded-md border border-line bg-raised py-1 shadow-pop"
          >
            {candidates.length === 0 ? (
              <p className="px-3 py-2 text-[13px] text-faint">
                {t("chat.noMatches")}
              </p>
            ) : (
              candidates.map((member, index) => (
                <button
                  key={member.actor.id}
                  type="button"
                  role="option"
                  aria-selected={index === highlight}
                  onMouseDown={(event) => {
                    event.preventDefault();
                    pick(member);
                  }}
                  onMouseEnter={() => setHighlight(index)}
                  className={cn(
                    "flex w-full items-center gap-2.5 px-3 py-1.5 text-left text-[13.5px]",
                    index === highlight && "bg-hover",
                  )}
                >
                  <Avatar
                    id={member.actor.id}
                    name={member.actor.display_name}
                    kind={member.actor.kind}
                    size={22}
                  />
                  <span className="truncate">{member.actor.display_name}</span>
                  {member.actor.kind === "agent" && (
                    <span className="ml-auto text-[11px] text-faint">
                      {t("chat.agent")}
                    </span>
                  )}
                </button>
              ))
            )}
          </div>
        )}
        {attachments.files.length > 0 && (
          <div className="flex flex-wrap gap-1.5 px-3 pt-3">
            {attachments.files.map((file) => (
              <span
                key={file.localId}
                className={cn(
                  "flex max-w-56 items-center gap-1.5 rounded-md border bg-canvas py-1 pr-1 pl-2 text-[12.5px]",
                  file.status === "error"
                    ? "border-danger text-danger"
                    : "border-line",
                )}
              >
                {file.status === "uploading" ? (
                  <Spinner className="size-3.5 shrink-0" />
                ) : (
                  <Paperclip className="size-3.5 shrink-0 text-faint" />
                )}
                <span className="truncate">{file.file.name}</span>
                <button
                  type="button"
                  onClick={() => attachments.remove(file.localId)}
                  aria-label={t("chat.removeAttachment", {
                    name: file.file.name,
                  })}
                  className="grid size-5 shrink-0 place-items-center rounded-sm text-faint hover:bg-hover hover:text-ink"
                >
                  <X className="size-3.5" />
                </button>
              </span>
            ))}
          </div>
        )}
        <textarea
          ref={textarea}
          value={text}
          rows={1}
          onChange={onChange}
          onKeyDown={onKeyDown}
          onPaste={onPaste}
          onSelect={(event) => setCaret(event.currentTarget.selectionStart)}
          placeholder={t("chat.placeholder", { room: roomName })}
          aria-label={t("chat.placeholder", { room: roomName })}
          className="block max-h-60 w-full resize-none bg-transparent px-4 pt-3 pb-1 text-[14px] placeholder:text-faint focus:outline-none"
        />
        <div className="flex items-center gap-1 px-2 pb-2">
          <input
            ref={fileInput}
            type="file"
            multiple
            hidden
            onChange={(event) => {
              attachments.add([...(event.target.files ?? [])]);
              event.target.value = "";
            }}
          />
          <button
            type="button"
            onClick={() => fileInput.current?.click()}
            title={t("chat.attach")}
            aria-label={t("chat.attach")}
            className="grid size-8 place-items-center rounded-md text-muted hover:bg-hover hover:text-ink [&_svg]:size-[18px]"
          >
            <Paperclip />
          </button>
          {error && (
            <span className="truncate text-[12.5px] text-danger">{error}</span>
          )}
          <button
            type="button"
            onClick={submit}
            disabled={!canSend}
            title={t("chat.send")}
            aria-label={t("chat.send")}
            className="ml-auto grid size-8 place-items-center rounded-md bg-accent text-on-accent transition-opacity hover:bg-accent-hover disabled:opacity-35 [&_svg]:size-[18px]"
          >
            {send.isPending ? <Spinner className="size-4" /> : <ArrowUp />}
          </button>
        </div>
      </div>
    </div>
  );
}

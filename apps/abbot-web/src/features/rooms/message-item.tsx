import { FileText, Paperclip } from "lucide-react";
import type { MouseEvent, ReactNode } from "react";
import { Avatar } from "@/components/ui/avatar";
import { cn } from "@/components/ui/cn";
import { t } from "@/i18n";
import type { Schemas } from "@/lib/api";
import { contentUrl, useOpenPreview } from "./file-preview";
import { formatBytes, formatTime } from "./format";
import type { Message } from "./timeline";

const URL_PATTERN = /https?:\/\/[^\s<>"')\]]+/gu;

function Linkified({ text }: { text: string }) {
  const parts: ReactNode[] = [];
  let last = 0;
  for (const match of text.matchAll(URL_PATTERN)) {
    const index = match.index;
    if (index > last) parts.push(text.slice(last, index));
    parts.push(
      <a
        key={index}
        href={match[0]}
        target="_blank"
        rel="noreferrer noopener"
        className="text-accent underline decoration-accent/40 underline-offset-2 hover:decoration-accent"
      >
        {match[0]}
      </a>,
    );
    last = index + match[0].length;
  }
  if (last < text.length) parts.push(text.slice(last));
  return <>{parts}</>;
}

function Segment({
  segment,
  selfIds,
}: {
  segment: Schemas["MessageSegment"];
  selfIds: ReadonlySet<string>;
}) {
  switch (segment.type) {
    case "text":
      return <Linkified text={segment.content} />;
    case "reference":
      return (
        <span
          className={cn(
            "rounded-sm px-0.5 font-medium",
            selfIds.has(segment.target)
              ? "bg-marker-soft text-marker"
              : "bg-accent-soft text-accent",
          )}
        >
          {segment.content}
        </span>
      );
    case "file":
      // Attachments render below the text; the file segment names them again.
      return null;
    case "document":
      return (
        <span className="inline-flex items-center gap-1 rounded-sm bg-sunken px-1.5 align-baseline text-[13px]">
          <FileText className="size-3.5" />
          {segment.content}
        </span>
      );
    default:
      // html_fragment and other rich segments: show their plain text only.
      return <>{segment.content}</>;
  }
}

function Attachment({
  attachment,
}: {
  attachment: Schemas["MessageAttachment"];
}) {
  const openPreview = useOpenPreview();
  const href = contentUrl(attachment);
  // A plain click previews in the side panel; modified clicks keep the link.
  const onClick = (event: MouseEvent) => {
    if (!openPreview || !attachment.available) return;
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.button !== 0)
      return;
    event.preventDefault();
    openPreview(attachment);
  };
  if (attachment.available && attachment.media_type.startsWith("image/")) {
    return (
      <a
        href={href}
        target="_blank"
        rel="noreferrer"
        onClick={onClick}
        title={attachment.filename}
        className="block w-fit"
      >
        <img
          src={href}
          alt={attachment.filename}
          loading="lazy"
          className="max-h-72 max-w-sm rounded-md border border-line object-contain"
        />
      </a>
    );
  }
  return (
    <a
      href={attachment.available ? href : undefined}
      target="_blank"
      rel="noreferrer"
      onClick={onClick}
      className={cn(
        "flex w-fit max-w-sm items-center gap-2.5 rounded-md border border-line bg-raised px-3 py-2",
        attachment.available ? "hover:border-line-strong" : "opacity-60",
      )}
    >
      <Paperclip className="size-4 shrink-0 text-faint" />
      <span className="truncate text-[13px] font-medium">
        {attachment.filename}
      </span>
      <span className="shrink-0 text-[12px] text-faint">
        {formatBytes(attachment.size_bytes)}
      </span>
    </a>
  );
}

function MessageBody({
  message,
  selfIds,
}: {
  message: Message;
  selfIds: ReadonlySet<string>;
}) {
  const hasText = message.segments.some((segment) => segment.type !== "file");
  return (
    <>
      {hasText ? (
        <div className="break-words whitespace-pre-wrap">
          {message.segments.map((segment, index) => (
            <Segment key={index} segment={segment} selfIds={selfIds} />
          ))}
        </div>
      ) : (
        message.attachments.length === 0 &&
        message.raw_message && (
          <div className="break-words whitespace-pre-wrap">
            <Linkified text={message.raw_message} />
          </div>
        )
      )}
      {message.attachments.length > 0 && (
        <div className="mt-1.5 flex flex-col gap-1.5">
          {message.attachments.map((attachment) => (
            <Attachment key={attachment.id} attachment={attachment} />
          ))}
        </div>
      )}
    </>
  );
}

/** One timeline row. `grouped` hides the header under the same author. */
export function MessageItem({
  message,
  grouped,
  selfIds,
  seq,
}: {
  message: Message;
  grouped: boolean;
  selfIds: ReadonlySet<string>;
  seq?: number;
}) {
  if (message.message_kind === "room_notice" || message.notice) {
    return (
      <div
        data-message-id={message.id}
        data-seq={seq}
        className="py-1.5 text-center text-[12.5px] text-faint"
      >
        {message.raw_message}
      </div>
    );
  }
  const author = message.author;
  return (
    <div
      data-message-id={message.id}
      data-seq={seq}
      className={cn(
        "group flex gap-3 rounded-md px-3 hover:bg-hover/40",
        grouped ? "py-0.5" : "mt-2 pt-1.5 pb-0.5",
      )}
    >
      <div className="w-8 shrink-0">
        {grouped ? (
          <span className="invisible block pt-0.5 text-right text-[10.5px] text-faint group-hover:visible">
            {formatTime(message.created_at)}
          </span>
        ) : (
          <Avatar
            id={author.id}
            name={author.display_name}
            kind={author.kind}
          />
        )}
      </div>
      <div className="min-w-0 flex-1">
        {!grouped && (
          <div className="flex items-baseline gap-2">
            <span className="text-[13.5px] font-semibold">
              {author.display_name}
            </span>
            {author.kind === "agent" && (
              <span className="rounded-sm bg-accent-soft px-1 text-[10.5px] font-medium tracking-wide text-accent uppercase">
                {t("chat.agent")}
              </span>
            )}
            <span className="text-[11.5px] text-faint">
              {formatTime(message.created_at)}
            </span>
          </div>
        )}
        <MessageBody message={message} selfIds={selfIds} />
      </div>
    </div>
  );
}

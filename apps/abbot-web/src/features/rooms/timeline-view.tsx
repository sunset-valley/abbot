import { useQuery } from "@tanstack/react-query";
import { ArrowDown } from "lucide-react";
import { Fragment, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Spinner } from "@/components/ui/spinner";
import { t } from "@/i18n";
import { formatDay, sameDay } from "./format";
import { useReadAdvancer } from "./live-events";
import { MessageItem } from "./message-item";
import { fetchRoomEvents, useRoomLive, useRoomMessages } from "./queries";
import {
  historyFromPages,
  mergeTimeline,
  unreadAnchor,
  visibleMessages,
  type Message,
} from "./timeline";

const GROUP_WINDOW_MS = 5 * 60 * 1000;
const BOTTOM_SLACK_PX = 80;
const MAX_ANCHOR_EVENT_PAGES = 5;
const MAX_ANCHOR_HISTORY_PAGES = 10;

/**
 * Where the reader stopped: the first Message created after their cursor as
 * it was when the Room opened. Read once; the divider does not move while
 * the cursor advances during this visit.
 */
function useUnreadAnchor(
  roomId: string,
  readThrough: number | undefined,
  latestSeq: number | undefined,
) {
  const needed =
    readThrough !== undefined &&
    latestSeq !== undefined &&
    latestSeq > readThrough;
  return useQuery({
    queryKey: ["room", roomId, "unread-anchor", readThrough],
    enabled: needed,
    staleTime: Number.POSITIVE_INFINITY,
    gcTime: 0,
    queryFn: async () => {
      let after = readThrough ?? 0;
      let seqByMessageId: Record<string, number> = {};
      for (let page = 0; page < MAX_ANCHOR_EVENT_PAGES; page++) {
        const events = await fetchRoomEvents(roomId, after);
        const found = unreadAnchor(events.items, readThrough ?? 0);
        seqByMessageId = { ...seqByMessageId, ...found.seqByMessageId };
        if (found.messageId)
          return { messageId: found.messageId, seqByMessageId };
        const last = events.items.at(-1);
        if (!events.has_more || !last) break;
        after = last.room_seq;
      }
      return { messageId: undefined, seqByMessageId };
    },
  });
}

function groupedWith(previous: Message | undefined, message: Message) {
  if (!previous) return false;
  if (previous.author.id !== message.author.id) return false;
  if (previous.message_kind === "room_notice" || previous.notice) return false;
  return (
    new Date(message.created_at).getTime() -
      new Date(previous.created_at).getTime() <
    GROUP_WINDOW_MS
  );
}

export function TimelineView({
  roomId,
  tenantId,
  readThrough,
  latestSeq,
  selfIds,
  scrollToBottomSignal,
}: {
  roomId: string;
  tenantId: string;
  readThrough: number | undefined;
  latestSeq: number | undefined;
  selfIds: ReadonlySet<string>;
  /** Changes when the Human sends, to bring the newest Message into view. */
  scrollToBottomSignal: number;
}) {
  const messages = useRoomMessages(roomId);
  const live = useRoomLive(roomId);
  const anchor = useUnreadAnchor(roomId, readThrough, latestSeq);
  const advance = useReadAdvancer(tenantId, roomId, readThrough ?? 0);

  const scroller = useRef<HTMLDivElement>(null);
  const topSentinel = useRef<HTMLDivElement>(null);
  const bottomSentinel = useRef<HTMLDivElement>(null);
  const [positioned, setPositioned] = useState(false);
  const [atBottom, setAtBottom] = useState(true);
  const atBottomRef = useRef(true);
  const prepend = useRef<{ height: number; top: number } | undefined>(
    undefined,
  );
  const anchorHistoryPages = useRef(0);

  const pages = messages.data?.pages ?? [];
  const items = visibleMessages(
    mergeTimeline(historyFromPages(pages), live?.messages ?? []),
  );
  const seqs = { ...anchor.data?.seqByMessageId, ...live?.seqByMessageId };
  const latestKnownSeq = Math.max(
    live?.appliedSeq ?? 0,
    pages[0]?.snapshot_room_seq ?? 0,
  );
  const latestKnownSeqRef = useRef(latestKnownSeq);
  const anchorId = anchor.data?.messageId;
  const firstId = items[0]?.id;
  const lastId = items.at(-1)?.id;
  const ready =
    messages.isSuccess && (anchor.isSuccess || anchor.fetchStatus === "idle");

  const scrollToBottom = () => {
    const element = scroller.current;
    if (element) element.scrollTop = element.scrollHeight;
  };

  // Initial position: the read marker if there is one, else the newest Message.
  useLayoutEffect(() => {
    if (positioned || !ready) return;
    const element = scroller.current;
    if (!element) return;
    if (anchorId) {
      const target = element.querySelector<HTMLElement>(
        `[data-message-id="${CSS.escape(anchorId)}"]`,
      );
      if (target) {
        element.scrollTop = Math.max(target.offsetTop - 96, 0);
      } else if (
        messages.hasNextPage &&
        anchorHistoryPages.current < MAX_ANCHOR_HISTORY_PAGES
      ) {
        if (!messages.isFetchingNextPage) {
          anchorHistoryPages.current += 1;
          void messages.fetchNextPage();
        }
        return;
      } else {
        element.scrollTop = 0;
      }
    } else {
      element.scrollTop = element.scrollHeight;
    }
    // Measure before the follow-bottom and read effects run on this position.
    const bottom =
      element.scrollHeight - element.scrollTop - element.clientHeight <
      BOTTOM_SLACK_PX;
    atBottomRef.current = bottom;
    setAtBottom(bottom);
    setPositioned(true);
  }, [positioned, ready, anchorId, messages, items.length]);

  // Keep the reading position when older Messages are prepended.
  useLayoutEffect(() => {
    const element = scroller.current;
    const saved = prepend.current;
    if (!element || !saved) return;
    prepend.current = undefined;
    element.scrollTop = saved.top + (element.scrollHeight - saved.height);
  }, [firstId]);

  // Follow new Messages while the reader is at the bottom.
  useLayoutEffect(() => {
    if (positioned && atBottomRef.current) scrollToBottom();
  }, [lastId, positioned]);

  useLayoutEffect(() => {
    if (scrollToBottomSignal > 0) scrollToBottom();
  }, [scrollToBottomSignal]);

  // Load older Messages when the top comes into view.
  useEffect(() => {
    const element = scroller.current;
    const sentinel = topSentinel.current;
    if (!positioned || !element || !sentinel) return;
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (
          !entry?.isIntersecting ||
          !messages.hasNextPage ||
          messages.isFetchingNextPage
        )
          return;
        prepend.current = {
          height: element.scrollHeight,
          top: element.scrollTop,
        };
        void messages.fetchNextPage();
      },
      { root: element, rootMargin: "200px 0px 0px 0px" },
    );
    observer.observe(sentinel);
    return () => observer.disconnect();
  }, [positioned, messages]);

  // Advance the read cursor over Messages the reader actually sees.
  useEffect(() => {
    latestKnownSeqRef.current = latestKnownSeq;
    if (
      positioned &&
      atBottomRef.current &&
      document.visibilityState === "visible"
    )
      advance(latestKnownSeq);
  }, [advance, latestKnownSeq, positioned]);

  useEffect(() => {
    const element = scroller.current;
    if (!positioned || !element) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (document.visibilityState !== "visible") return;
        for (const entry of entries) {
          if (!entry.isIntersecting) continue;
          const target = entry.target as HTMLElement;
          if (target === bottomSentinel.current)
            advance(latestKnownSeqRef.current);
          else if (target.dataset.seq) advance(Number(target.dataset.seq));
        }
      },
      { root: element, threshold: 0.6 },
    );
    for (const row of element.querySelectorAll("[data-seq]"))
      observer.observe(row);
    if (bottomSentinel.current) observer.observe(bottomSentinel.current);
    const onVisible = () => {
      if (document.visibilityState === "visible" && atBottomRef.current)
        advance(latestKnownSeqRef.current);
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      observer.disconnect();
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [advance, positioned, items.length]);

  const onScroll = () => {
    const element = scroller.current;
    if (!element) return;
    const bottom =
      element.scrollHeight - element.scrollTop - element.clientHeight <
      BOTTOM_SLACK_PX;
    atBottomRef.current = bottom;
    setAtBottom(bottom);
  };

  if (messages.isPending)
    return (
      <div className="grid flex-1 place-items-center text-faint">
        <Spinner />
      </div>
    );

  return (
    <div className="relative min-h-0 flex-1">
      <div
        ref={scroller}
        onScroll={onScroll}
        className="h-full overflow-y-auto px-2 py-4"
        style={{ visibility: positioned ? "visible" : "hidden" }}
      >
        <div ref={topSentinel} />
        {messages.isFetchingNextPage ? (
          <div className="grid place-items-center py-3 text-faint">
            <Spinner className="size-4" />
          </div>
        ) : (
          !messages.hasNextPage && (
            <p className="px-3 pt-6 pb-4 text-center text-[13px] text-faint">
              {t("chat.beginning")}
            </p>
          )
        )}
        {items.map((message, index) => {
          const previous = items[index - 1];
          const newDay =
            !previous || !sameDay(previous.created_at, message.created_at);
          const isAnchor = message.id === anchorId;
          return (
            <Fragment key={message.id}>
              {newDay && (
                <div className="my-3 flex items-center gap-3 px-3 text-[11.5px] font-medium text-faint">
                  <span className="h-px flex-1 bg-line" />
                  {formatDay(message.created_at)}
                  <span className="h-px flex-1 bg-line" />
                </div>
              )}
              {isAnchor && (
                <div
                  role="separator"
                  className="my-2 flex items-center gap-3 px-3 text-[11.5px] font-semibold text-marker"
                >
                  <span className="h-px flex-1 bg-marker" />
                  <span className="rounded-full bg-marker-soft px-2 py-0.5">
                    {t("chat.lastRead")}
                  </span>
                  <span className="h-px flex-1 bg-marker" />
                </div>
              )}
              <MessageItem
                message={message}
                grouped={!newDay && !isAnchor && groupedWith(previous, message)}
                selfIds={selfIds}
                seq={seqs[message.id]}
              />
            </Fragment>
          );
        })}
        <div ref={bottomSentinel} className="h-px" />
      </div>
      {positioned && !atBottom && (
        <button
          type="button"
          onClick={scrollToBottom}
          className="absolute right-6 bottom-3 flex h-8 items-center gap-1.5 rounded-full border border-line bg-raised px-3 text-[12.5px] font-medium text-muted shadow-pop hover:text-ink"
        >
          <ArrowDown className="size-3.5" />
          {t("chat.jumpToLatest")}
        </button>
      )}
    </div>
  );
}

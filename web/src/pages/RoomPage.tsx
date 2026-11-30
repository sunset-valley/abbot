import { useCallback, useEffect, useRef, useState } from "react";
import { api, errorMessage, type Agent, type Message } from "../api";
import { Composer } from "../components/Composer";
import { FilePreview } from "../components/FilePreview";
import { MessageView } from "../components/MessageView";
import { RoomFiles } from "../components/RoomFiles";
import { RoomContext } from "../components/RoomContext";
import { RoomMembers } from "../components/RoomMembers";
import { RoomMemory } from "../components/RoomMemory";
import { RoomNotes } from "../components/RoomNotes";
import { RoomTasks } from "../components/RoomTasks";
import { RoomRoutines } from "../components/RoomRoutines";
import { useData } from "../data";
import { subscribe } from "../events";
import { promptDialog } from "../components/Dialog";

const PAGE = 100;

export function RoomPage({ roomId }: { roomId: string }) {
  const { rooms, setRooms } = useData();
  const room = rooms.find((r) => r.id === roomId);
  const [messages, setMessages] = useState<Message[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [members, setMembers] = useState<Agent[]>([]);
  const [tools, setTools] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const [preview, setPreview] = useState<string | null>(() =>
    new URLSearchParams(window.location.search).get("file"),
  );
  const [panelOpen, setPanelOpen] = useState(false);
  const listRef = useRef<HTMLDivElement>(null);
  const stickToBottom = useRef(true);

  const load = useCallback(async () => {
    try {
      const [msgs, agents] = await Promise.all([
        api.messages(roomId),
        api.roomAgents(roomId),
      ]);
      setMessages(msgs);
      setHasMore(msgs.length === PAGE);
      setMembers(agents);
    } catch (err) {
      setError(errorMessage(err));
    }
  }, [roomId]);

  useEffect(() => {
    void load();
    return subscribe((e) => {
      switch (e.type) {
        case "ready":
          void load();
          break;
        case "message.created":
          if (e.data.room_id !== roomId) return;
          setMessages((ms) =>
            ms.some((m) => m.id === e.data.id) ? ms : [...ms, e.data],
          );
          break;
        case "message.updated":
          if (e.data.room_id !== roomId) return;
          setMessages((ms) => ms.map((m) => (m.id === e.data.id ? e.data : m)));
          setTools((t) => {
            const { [e.data.id]: _, ...rest } = t;
            return rest;
          });
          break;
        case "message.delta":
          if (e.data.room_id !== roomId) return;
          setMessages((ms) =>
            ms.map((m) =>
              m.id === e.data.id ? { ...m, body: m.body + e.data.delta } : m,
            ),
          );
          break;
        case "turn.tool":
          if (e.data.room_id !== roomId) return;
          setTools((t) => ({
            ...t,
            [e.data.message_id]: e.data.state === "start" ? e.data.name : "",
          }));
          break;
      }
    });
  }, [roomId, load]);

  // Follow new output until the reader scrolls up; scrolling back to the
  // bottom resumes following. Content growing under an automatic scroll must
  // not count as the reader leaving the bottom.
  const lastAutoTop = useRef(0);
  useEffect(() => {
    const el = listRef.current;
    if (el && stickToBottom.current) {
      el.scrollTop = el.scrollHeight;
      lastAutoTop.current = el.scrollTop;
    }
  }, [messages, tools]);

  async function loadEarlier() {
    const first = messages[0];
    if (!first) return;
    const older = await api.messages(roomId, first.seq);
    setHasMore(older.length === PAGE);
    stickToBottom.current = false;
    setMessages((ms) => [...older, ...ms]);
  }

  async function send(body: string) {
    stickToBottom.current = true;
    const m = await api.postMessage(roomId, body);
    setMessages((ms) => (ms.some((x) => x.id === m.id) ? ms : [...ms, m]));
  }

  async function rename() {
    if (!room) return;
    const name = (await promptDialog("Room name", room.name))?.trim();
    if (!name || name === room.name) return;
    const updated = await api.updateRoom(room.id, { name });
    setRooms((rs) => rs.map((r) => (r.id === updated.id ? updated : r)));
  }

  async function toggleArchive() {
    if (!room) return;
    const updated = await api.updateRoom(room.id, { archived: !room.archived });
    setRooms((rs) => rs.map((r) => (r.id === updated.id ? updated : r)));
  }

  if (!room) {
    return <p className="center muted">{error || "Room not found."}</p>;
  }
  const dm = room.kind === "dm";

  return (
    <div className="room">
      <header className="room-head">
        <h2>
          {dm && members[0]?.avatar && (
            <span className="avatar">{members[0].avatar}</span>
          )}
          {room.name}
          {dm && <span className="muted small"> · direct message</span>}
          {!dm && room.brief && (
            <span className="room-brief muted small" title={room.brief}>
              {room.brief}
            </span>
          )}
        </h2>
        <div className="actions">
          <button
            className="link panel-toggle"
            onClick={() => setPanelOpen((v) => !v)}
            aria-expanded={panelOpen}
          >
            {panelOpen ? "Chat" : dm ? "Agent & files" : "Agents & files"}
          </button>
          {!dm && (
            <>
              <button className="link" onClick={() => void rename()}>
                Rename
              </button>
              <button className="link" onClick={() => void toggleArchive()}>
                {room.archived ? "Unarchive" : "Archive"}
              </button>
            </>
          )}
        </div>
      </header>
      <div className="room-body">
        <div className="conversation">
          <div
            className="messages"
            ref={listRef}
            onScroll={(e) => {
              const el = e.currentTarget;
              if (el.scrollHeight - el.scrollTop - el.clientHeight < 40) {
                stickToBottom.current = true;
              } else if (el.scrollTop < lastAutoTop.current - 4) {
                stickToBottom.current = false;
              }
            }}
          >
            {hasMore && (
              <button
                className="link load-earlier"
                onClick={() => void loadEarlier()}
              >
                Load earlier messages
              </button>
            )}
            {messages.length === 0 && (
              <p className="muted center">
                {dm
                  ? `No messages yet. Write to ${room.name}; every message gets a reply.`
                  : "No messages yet. Add agents on the right, then write @name to ask one."}
              </p>
            )}
            {messages.map((m) => (
              <MessageView
                key={m.id}
                message={m}
                tool={tools[m.id]}
                onOpenFile={setPreview}
              />
            ))}
          </div>
          {error && <p className="error">{error}</p>}
          {room.archived ? (
            <p className="muted composer-note">
              This room is archived. Unarchive it to post.
            </p>
          ) : (
            <Composer agents={members} onSend={send} dm={dm} />
          )}
        </div>
        <aside className={`side-panel ${panelOpen ? "open" : ""}`}>
          <RoomMembers
            roomId={roomId}
            members={members}
            onChange={setMembers}
            fixed={dm}
          />
          {!dm && <RoomTasks roomId={roomId} members={members} />}
          {!dm && <RoomNotes room={room} />}
          <RoomRoutines roomId={roomId} />
          <RoomContext roomId={roomId} members={members} />
          <RoomMemory roomId={roomId} />
          <RoomFiles roomId={roomId} onOpen={setPreview} />
        </aside>
      </div>
      {preview && (
        <FilePreview
          roomId={roomId}
          path={preview}
          onClose={() => setPreview(null)}
        />
      )}
    </div>
  );
}

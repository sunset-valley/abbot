import { useCallback, useEffect, useRef, useState } from "react";
import { api, errorMessage, type Agent, type Message } from "../api";
import { Composer } from "../components/Composer";
import { MessageView } from "../components/MessageView";
import { RoomMembers } from "../components/RoomMembers";
import { useData } from "../data";
import { subscribe } from "../events";

const PAGE = 100;

export function RoomPage({ roomId }: { roomId: string }) {
  const { rooms, setRooms } = useData();
  const room = rooms.find((r) => r.id === roomId);
  const [messages, setMessages] = useState<Message[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [members, setMembers] = useState<Agent[]>([]);
  const [tools, setTools] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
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

  // Follow new output only while the reader is at the bottom.
  useEffect(() => {
    const el = listRef.current;
    if (el && stickToBottom.current) el.scrollTop = el.scrollHeight;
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
    const name = window.prompt("Room name", room.name)?.trim();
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

  return (
    <div className="room">
      <header className="room-head">
        <h2>{room.name}</h2>
        <div className="actions">
          <button className="link" onClick={() => void rename()}>
            Rename
          </button>
          <button className="link" onClick={() => void toggleArchive()}>
            {room.archived ? "Unarchive" : "Archive"}
          </button>
        </div>
      </header>
      <div className="room-body">
        <div className="conversation">
          <div
            className="messages"
            ref={listRef}
            onScroll={(e) => {
              const el = e.currentTarget;
              stickToBottom.current =
                el.scrollHeight - el.scrollTop - el.clientHeight < 40;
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
                No messages yet. Add agents on the right, then write @name to
                ask one.
              </p>
            )}
            {messages.map((m) => (
              <MessageView key={m.id} message={m} tool={tools[m.id]} />
            ))}
          </div>
          {error && <p className="error">{error}</p>}
          {room.archived ? (
            <p className="muted composer-note">
              This room is archived. Unarchive it to post.
            </p>
          ) : (
            <Composer agents={members} onSend={send} />
          )}
        </div>
        <RoomMembers roomId={roomId} members={members} onChange={setMembers} />
      </div>
    </div>
  );
}

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
} from "react";
import { api, type Agent, type Computer, type Room } from "./api";
import { subscribe } from "./events";

// App-wide lists that several screens share: rooms, agents and computers.

interface Data {
  rooms: Room[];
  agents: Agent[];
  computers: Computer[];
  loaded: boolean;
  refresh: () => Promise<void>;
  setRooms: React.Dispatch<React.SetStateAction<Room[]>>;
}

const DataContext = createContext<Data | null>(null);

export function DataProvider({ children }: { children: React.ReactNode }) {
  const [rooms, setRooms] = useState<Room[]>([]);
  const [agents, setAgents] = useState<Agent[]>([]);
  const [computers, setComputers] = useState<Computer[]>([]);
  const [loaded, setLoaded] = useState(false);

  const refresh = useCallback(async () => {
    const [r, a, c] = await Promise.all([
      api.rooms(),
      api.agents(),
      api.computers(),
    ]);
    setRooms(r);
    setAgents(a);
    setComputers(c);
    setLoaded(true);
  }, []);

  useEffect(() => {
    // The first load can fail while the server starts; keep trying until it
    // works, so the app does not sit empty saying nothing exists.
    let retry: ReturnType<typeof setTimeout> | undefined;
    const load = () => {
      refresh().catch(() => {
        retry = setTimeout(load, 2000);
      });
    };
    load();
    const unsubscribe = subscribe((e) => {
      if (e.type === "ready") void refresh();
      // Keep each room's preview of its newest message current.
      if (e.type === "message.created" || e.type === "message.updated") {
        const m = e.data;
        // A quiet routine run ("nothing new") is not a conversation's
        // preview; the server's list skips it and has the one before.
        if (m.quiet) {
          void refresh();
          return;
        }
        setRooms((rs) =>
          rs.map((r) => {
            const last = r.last_message;
            if (r.id !== m.room_id) return r;
            if (
              e.type === "message.updated" &&
              last &&
              last.created_at > m.created_at
            )
              return r;
            return {
              ...r,
              last_message: {
                seq: m.seq,
                author_kind: m.author_kind,
                author_name: m.author_name,
                body: m.body.slice(0, 200),
                status: m.status,
                created_at: m.created_at,
              },
            };
          }),
        );
      }
      if (e.type === "room.deleted") {
        setRooms((rs) => rs.filter((r) => r.id !== e.data.room_id));
      }
      if (e.type === "computer.updated") {
        // Online state flips locally; provider details need a refetch.
        setComputers((cs) =>
          cs.map((c) =>
            c.id === e.data.id ? { ...c, online: e.data.online } : c,
          ),
        );
        void api.computers().then(setComputers);
      }
    });
    return () => {
      clearTimeout(retry);
      unsubscribe();
    };
  }, [refresh]);

  const value = useMemo(
    () => ({ rooms, agents, computers, loaded, refresh, setRooms }),
    [rooms, agents, computers, loaded, refresh],
  );
  return <DataContext.Provider value={value}>{children}</DataContext.Provider>;
}

export function useData(): Data {
  const d = useContext(DataContext);
  if (!d) throw new Error("useData outside DataProvider");
  return d;
}

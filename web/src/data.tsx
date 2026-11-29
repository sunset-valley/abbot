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
    void refresh();
    return subscribe((e) => {
      if (e.type === "ready") void refresh();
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

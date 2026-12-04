import { useCallback, useEffect, useState } from "react";
import { api, type Routine } from "./api";
import { subscribe } from "./events";

/** The room's routines, reloaded when they change or the stream reconnects. */
export function useRoomRoutines(roomId: string) {
  const [routines, setRoutines] = useState<Routine[]>([]);

  const load = useCallback(() => {
    api.routines(roomId).then(
      (l) => setRoutines(l.routines),
      () => undefined,
    );
  }, [roomId]);

  useEffect(() => {
    setRoutines([]);
    load();
    return subscribe((e) => {
      if (
        (e.type === "routines.changed" && e.data.room_id === roomId) ||
        e.type === "ready"
      )
        load();
    });
  }, [roomId, load]);

  return { routines, reload: load };
}

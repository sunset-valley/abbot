package dispatch

import (
	"strings"

	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/protocol"
)

// EventRoomDeleted tells clients a room is gone.
const EventRoomDeleted = "room.deleted"

// RoomDeleted forgets a room whose row was just deleted: its running replies
// and routine runs are stopped and dropped without writing results (their
// rows went with the room), waiting wakes are discarded, and every connected
// botd is told to remove its local copy of the room.
//
// A librarian job reading the room is left to finish: what it files lands in
// the wiki, which outlives the room.
func (d *Dispatcher) RoomDeleted(roomID string) {
	suffix := "|" + roomID
	d.mu.Lock()
	type stop struct {
		turnID string
		conn   Conn
	}
	var stops []stop
	var tasks []string
	for id, t := range d.byID {
		if t.roomID != roomID || t.wikiJob != "" {
			continue
		}
		delete(d.byID, id)
		if d.running[t.key] == t {
			delete(d.running, t.key)
		}
		tasks = append(tasks, t.tasks...)
		if c := d.conns[t.computerID]; c != nil {
			stops = append(stops, stop{id, c})
		}
	}
	for k, w := range d.pending {
		if strings.HasSuffix(k, suffix) {
			tasks = append(tasks, w.tasks...)
			delete(d.pending, k)
		}
	}
	delete(d.wikiFailedAt, roomID)
	conns := make([]Conn, 0, len(d.conns))
	for _, c := range d.conns {
		conns = append(conns, c)
	}
	d.mu.Unlock()
	d.unqueue(tasks)

	for _, s := range stops {
		s.conn.Send(protocol.TypeTurnCancel, protocol.TurnCancel{TurnID: s.turnID})
	}
	for _, c := range conns {
		c.Send(protocol.TypeRoomDeleted, protocol.RoomDeleted{RoomID: roomID})
	}
	d.hub.Publish(hub.Event{Type: EventRoomDeleted, Data: map[string]string{"room_id": roomID}})
}

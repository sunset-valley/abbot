package dispatch

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sunset-valley/abbot/server/internal/ids"
	"github.com/sunset-valley/abbot/server/internal/protocol"
)

// ErrOffline means the computer's daemon is not connected.
var ErrOffline = errors.New("the computer is offline")

type browserWait struct {
	computerID string
	ch         chan protocol.BrowserDone
}

// Browser sends a browser request to a computer and waits for its answer.
func (d *Dispatcher) Browser(ctx context.Context, computerID, action, agentID string) (protocol.BrowserDone, error) {
	id := ids.New("br")
	w := browserWait{computerID: computerID, ch: make(chan protocol.BrowserDone, 1)}
	d.mu.Lock()
	conn := d.conns[computerID]
	if conn != nil {
		d.browserWaits[id] = w
	}
	d.mu.Unlock()
	if conn == nil {
		return protocol.BrowserDone{}, ErrOffline
	}
	defer func() {
		d.mu.Lock()
		delete(d.browserWaits, id)
		d.mu.Unlock()
	}()
	if err := conn.Send(protocol.TypeBrowser, protocol.Browser{RequestID: id, Action: action, AgentID: agentID}); err != nil {
		return protocol.BrowserDone{}, ErrOffline
	}
	select {
	case res := <-w.ch:
		return res, nil
	case <-ctx.Done():
		return protocol.BrowserDone{}, ctx.Err()
	}
}

func (d *Dispatcher) browserDone(computerID string, data json.RawMessage) {
	var m protocol.BrowserDone
	if json.Unmarshal(data, &m) != nil {
		return
	}
	d.mu.Lock()
	w, ok := d.browserWaits[m.RequestID]
	d.mu.Unlock()
	if !ok || w.computerID != computerID {
		return // only the asked computer may answer
	}
	select {
	case w.ch <- m:
	default:
	}
}

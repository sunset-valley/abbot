// Package browser gives agents a real Chrome: one shared profile per
// computer (so every agent sees the owner's signed-in sites), one window per
// agent, driven over the Chrome DevTools Protocol.
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/coder/websocket"
)

// cdp is a minimal DevTools Protocol client over the browser WebSocket. It
// uses flattened sessions: page commands carry the session ID of the target
// they are for.
type cdp struct {
	ws *websocket.Conn

	mu      sync.Mutex
	next    int64
	pending map[int64]chan cdpReply
	err     error
}

type cdpReply struct {
	Result json.RawMessage
	Err    error
}

type cdpFrame struct {
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func dialCDP(ctx context.Context, url string) (*cdp, error) {
	ws, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		return nil, fmt.Errorf("connect to Chrome: %w", err)
	}
	// Screenshots and snapshots are far larger than the 32 KB default.
	ws.SetReadLimit(-1)
	c := &cdp{ws: ws, pending: map[int64]chan cdpReply{}}
	go c.readLoop()
	return c, nil
}

func (c *cdp) readLoop() {
	for {
		_, data, err := c.ws.Read(context.Background())
		if err != nil {
			c.mu.Lock()
			c.err = errors.New("the connection to Chrome closed")
			for id, ch := range c.pending {
				ch <- cdpReply{Err: c.err}
				delete(c.pending, id)
			}
			c.mu.Unlock()
			return
		}
		var f cdpFrame
		if json.Unmarshal(data, &f) != nil || f.ID == 0 {
			continue // events are not used
		}
		c.mu.Lock()
		ch := c.pending[f.ID]
		delete(c.pending, f.ID)
		c.mu.Unlock()
		if ch == nil {
			continue
		}
		if f.Error != nil {
			ch <- cdpReply{Err: errors.New(f.Error.Message)}
		} else {
			ch <- cdpReply{Result: f.Result}
		}
	}
}

// call sends one command and decodes its result into out (which may be nil).
// session is empty for browser-level commands.
func (c *cdp) call(ctx context.Context, session, method string, params, out any) error {
	if params == nil {
		params = struct{}{}
	}
	ch := make(chan cdpReply, 1)
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return c.err
	}
	c.next++
	id := c.next
	c.pending[id] = ch
	c.mu.Unlock()

	msg := map[string]any{"id": id, "method": method, "params": params}
	if session != "" {
		msg["sessionId"] = session
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if err := c.ws.Write(ctx, websocket.MessageText, data); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return err
	}
	select {
	case r := <-ch:
		if r.Err != nil {
			return fmt.Errorf("%s: %w", method, r.Err)
		}
		if out != nil {
			return json.Unmarshal(r.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return fmt.Errorf("%s: %w", method, ctx.Err())
	}
}

func (c *cdp) close() { c.ws.Close(websocket.StatusNormalClosure, "") }

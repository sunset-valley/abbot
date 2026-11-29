// Package hub fans server events out to subscribers (the SSE streams).
package hub

import (
	"encoding/json"
	"sync"
)

// Event is one server event; Data is sent as JSON.
type Event struct {
	Type string
	Data any
}

// Hub broadcasts events. A subscriber that falls behind is dropped (its
// channel is closed); clients reconnect and refetch.
type Hub struct {
	mu   sync.Mutex
	subs map[chan Frame]struct{}
}

// Frame is an encoded event ready to write.
type Frame struct {
	Type string
	JSON []byte
}

// New returns an empty hub.
func New() *Hub {
	return &Hub{subs: map[chan Frame]struct{}{}}
}

// Publish sends an event to every subscriber.
func (h *Hub) Publish(e Event) {
	b, err := json.Marshal(e.Data)
	if err != nil {
		return
	}
	f := Frame{Type: e.Type, JSON: b}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- f:
		default:
			delete(h.subs, ch)
			close(ch)
		}
	}
}

// Subscribe returns a channel of frames and a function that unsubscribes.
func (h *Hub) Subscribe() (<-chan Frame, func()) {
	ch := make(chan Frame, 256)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
	}
}

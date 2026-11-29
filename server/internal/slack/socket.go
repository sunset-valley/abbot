package slack

import (
	"context"
	"encoding/json"
	"time"

	"github.com/coder/websocket"
)

// Envelope is one Socket Mode frame from Slack.
type Envelope struct {
	EnvelopeID string          `json:"envelope_id"`
	Type       string          `json:"type"` // hello, events_api, slash_commands, disconnect
	Payload    json.RawMessage `json:"payload"`
}

// socket keeps a Socket Mode connection up and hands envelopes to handle.
// handle's return value is sent back in the acknowledgement (a slash
// command's reply); nil acknowledges with no payload.
func (b *Bridge) socket(ctx context.Context, handle func(context.Context, Envelope) any) {
	backoff := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := b.socketOnce(ctx, handle)
		b.setConnected(false)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > time.Minute {
			backoff = time.Second
		}
		b.Logger.Warn("slack.disconnected", "error", err, "retry_in_s", backoff.Seconds())
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, time.Minute)
	}
}

func (b *Bridge) socketOnce(ctx context.Context, handle func(context.Context, Envelope) any) error {
	url, err := b.Client.OpenConnection(ctx)
	if err != nil {
		return err
	}
	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	conn, _, err := websocket.Dial(dialCtx, url, nil)
	cancel()
	if err != nil {
		return err
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	conn.SetReadLimit(4 << 20)
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		var env Envelope
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		switch env.Type {
		case "hello":
			b.setConnected(true)
			b.Logger.Info("slack.connected")
			continue
		case "disconnect":
			return nil // Slack is rotating the connection; reconnect
		}
		if env.EnvelopeID == "" {
			continue
		}
		// Slack wants an acknowledgement within 3 seconds, so handle must be
		// quick: slash commands answer in it, events are queued.
		var ack any = map[string]string{"envelope_id": env.EnvelopeID}
		if reply := handle(ctx, env); reply != nil {
			ack = map[string]any{"envelope_id": env.EnvelopeID, "payload": reply}
		}
		frame, _ := json.Marshal(ack)
		wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
		err = conn.Write(wctx, websocket.MessageText, frame)
		wcancel()
		if err != nil {
			return err
		}
	}
}

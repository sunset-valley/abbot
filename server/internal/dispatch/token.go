package dispatch

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sunset-valley/abbot/server/internal/ids"
	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

type tokenWait struct {
	computerID string
	ch         chan protocol.TokenSaved
}

// RotateToken gives an online computer a new token. The new token works as
// soon as it is staged, so botd can reconnect with it even if this call is
// interrupted; the old one stops working once botd confirms it saved the new.
func (d *Dispatcher) RotateToken(ctx context.Context, computerID string) error {
	token := ids.Secret(32)
	if err := d.store.StageComputerToken(ctx, computerID, token); err != nil {
		return err
	}
	id := ids.New("tok")
	w := tokenWait{computerID: computerID, ch: make(chan protocol.TokenSaved, 1)}
	d.mu.Lock()
	conn := d.conns[computerID]
	if conn != nil {
		d.tokenWaits[id] = w
	}
	d.mu.Unlock()
	if conn == nil {
		return ErrOffline
	}
	defer func() {
		d.mu.Lock()
		delete(d.tokenWaits, id)
		d.mu.Unlock()
	}()
	if err := conn.Send(protocol.TypeToken, protocol.Token{RequestID: id, Token: token}); err != nil {
		return ErrOffline
	}
	select {
	case res := <-w.ch:
		if res.Error != "" {
			return errors.New("botd could not save the token: " + res.Error)
		}
		err := d.store.CommitComputerToken(ctx, computerID)
		if errors.Is(err, store.ErrNotFound) {
			return nil // botd already used the new token, which promoted it
		}
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *Dispatcher) tokenSaved(computerID string, data json.RawMessage) {
	var m protocol.TokenSaved
	if json.Unmarshal(data, &m) != nil {
		return
	}
	d.mu.Lock()
	w, ok := d.tokenWaits[m.RequestID]
	d.mu.Unlock()
	if ok && w.computerID == computerID {
		select {
		case w.ch <- m:
		default:
		}
	}
}

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/sunset-valley/abbot/server/internal/ids"
	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

func newToken() string { return ids.Secret(32) }

func fmtSscan(s string, v *int64) (int, error) { return fmt.Sscan(s, v) }

// pair exchanges a pairing code from the web app for a computer token. It is
// the only unauthenticated write: the code itself is the credential.
func (s *server) pair(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 80 {
		writeError(w, http.StatusBadRequest, "INVALID_NAME", "computer name must be 1 to 80 characters")
		return
	}
	c, token, err := s.Store.RedeemPairingCode(r.Context(), strings.TrimSpace(req.Code), name)
	if errors.Is(err, store.ErrNotFound) {
		time.Sleep(500 * time.Millisecond)
		writeError(w, http.StatusUnauthorized, "INVALID_CODE", "the pairing code is wrong or expired")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.Logger.Info("daemon.paired", "computer_id", c.ID, "name", c.Name)
	writeJSON(w, http.StatusCreated, map[string]string{"computer_id": c.ID, "token": token})
}

// wsConn serializes writes to one daemon WebSocket.
type wsConn struct {
	mu sync.Mutex
	c  *websocket.Conn
}

func (w *wsConn) Send(typ string, data any) error {
	frame, err := protocol.Encode(typ, data)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return w.c.Write(ctx, websocket.MessageText, frame)
}

// daemonConnect upgrades an authenticated botd to the WebSocket that carries
// turns. The token arrives as a bearer header.
func (s *server) daemonConnect(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing computer token")
		return
	}
	computer, err := s.Store.ComputerByToken(r.Context(), token)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "UNKNOWN_COMPUTER", "the computer token is not valid; pair again")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	c.SetReadLimit(4 << 20)
	conn := &wsConn{c: c}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	s.Dispatcher.Connect(computer.ID, conn)
	s.Logger.Info("daemon.connected", "computer_id", computer.ID)
	defer func() {
		s.Dispatcher.Disconnect(computer.ID, conn)
		c.Close(websocket.StatusNormalClosure, "")
		s.Logger.Info("daemon.disconnected", "computer_id", computer.ID)
	}()

	// Pings detect a half-open connection (a sleeping laptop) within a minute.
	go func() {
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				pctx, pcancel := context.WithTimeout(ctx, 15*time.Second)
				err := c.Ping(pctx)
				pcancel()
				if err != nil {
					cancel()
					return
				}
				s.Store.TouchComputer(context.Background(), computer.ID)
			}
		}
	}()

	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		var env protocol.Envelope
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		s.Dispatcher.HandleFrame(computer.ID, env)
	}
}

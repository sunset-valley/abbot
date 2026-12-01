package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/mcpremote"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// An ezBookkeeping connection passes its server's MCP tools through to the
// agents granted it, named ezbk_<tool>. Agents with read access get only the
// tools that read.

const ezbkPrefix = "ezbk_"

// mcpToolsTTL is how long a connection's tool list is reused.
const mcpToolsTTL = 10 * time.Minute

// ezbkNote heads every ezBookkeeping tool's description.
const ezbkNote = "ezBookkeeping, the owner's bookkeeping. Add or change records only when the owner asked for that or confirmed it. "

type mcpToolList struct {
	tools []mcpremote.Tool
	at    time.Time
}

// remoteTools returns a connection's tools, from the cache when fresh. A
// refused token marks the connection for reconnecting.
func (d *Dispatcher) remoteTools(ctx context.Context, c store.AgentConnection) ([]mcpremote.Tool, error) {
	d.mu.Lock()
	cached, ok := d.mcpTools[c.ID]
	d.mu.Unlock()
	if ok && time.Since(cached.at) < mcpToolsTTL {
		return cached.tools, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tools, err := d.MCP.ListTools(ctx, c.Account, c.AccessToken)
	if err != nil {
		d.remoteFailed(ctx, c.ID, err)
		return nil, err
	}
	d.mu.Lock()
	d.mcpTools[c.ID] = mcpToolList{tools: tools, at: time.Now()}
	d.mu.Unlock()
	return tools, nil
}

func (d *Dispatcher) remoteFailed(ctx context.Context, connID string, err error) {
	if errors.Is(err, mcpremote.ErrUnauthorized) {
		_ = d.store.SetConnectionStatus(context.WithoutCancel(ctx), connID, store.ConnReconnect)
	}
	d.logger.Warn("mcp.remote_failed", "connection", connID, "error", err)
}

// ForgetRemoteTools drops a connection's cached tools, after its token or
// grants change.
func (d *Dispatcher) ForgetRemoteTools(connID string) {
	d.mu.Lock()
	delete(d.mcpTools, connID)
	d.mu.Unlock()
}

// ezbkConn returns the ezBookkeeping connection a turn uses: the first one
// granted, preferring one it may write to.
func ezbkConn(conns []store.AgentConnection) (store.AgentConnection, bool) {
	conns = ofKind(conns, store.ConnEzbk)
	if len(conns) == 0 {
		return store.AgentConnection{}, false
	}
	for _, c := range conns {
		if c.Access == store.AccessWrite {
			return c, true
		}
	}
	return conns[0], true
}

// ezbkTools lists the ezBookkeeping tools a turn gets. A server that can't be
// reached gives none, so the turn still runs.
func (d *Dispatcher) ezbkTools(ctx context.Context, conns []store.AgentConnection) []Tool {
	c, ok := ezbkConn(conns)
	if !ok || c.Status != store.ConnOK {
		return nil
	}
	tools, err := d.remoteTools(ctx, c)
	if err != nil {
		return nil
	}
	var out []Tool
	for _, t := range tools {
		if c.Access != store.AccessWrite && !t.ReadOnly() {
			continue
		}
		in := t.InputSchema
		if in == nil {
			in = schema(map[string]any{})
		}
		out = append(out, Tool{Name: ezbkPrefix + t.Name, Description: ezbkNote + t.Description, InputSchema: in})
	}
	return out
}

func (d *Dispatcher) ezbkTool(ctx context.Context, conns []store.AgentConnection, name string, args json.RawMessage) (string, error) {
	c, ok := ezbkConn(conns)
	if !ok {
		return "", fmt.Errorf("unknown tool %q", name)
	}
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	out, err := d.MCP.CallTool(ctx, c.Account, c.AccessToken, strings.TrimPrefix(name, ezbkPrefix), args)
	if errors.Is(err, mcpremote.ErrUnauthorized) {
		d.remoteFailed(ctx, c.ID, err)
		d.ForgetRemoteTools(c.ID)
		return "", errors.New("ezBookkeeping refused the token; the owner must update it in Settings")
	}
	return out, err
}

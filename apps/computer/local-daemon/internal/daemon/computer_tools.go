package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/simplexai-labs/linger/apps/computer/local-daemon/internal/linger/transport"
	"github.com/simplexai-labs/linger/apps/computer/local-daemon/internal/protocol"
	wire "github.com/simplexai-labs/linger/contracts-go/runnergateway"
)

func (d *Daemon) handleComputerTool(ctx context.Context, stream transport.Stream, command protocol.Command) error {
	var request struct {
		Server     string          `json:"server"`
		Name       string          `json:"tool_name"`
		Arguments  json.RawMessage `json:"arguments"`
		DeadlineMS int64           `json:"deadline_ms"`
	}
	if json.Unmarshal(command.Payload, &request) != nil || request.DeadlineMS < 1000 || request.DeadlineMS > 120000 {
		return errors.New("invalid Computer tool command")
	}
	// Uses the bounded Context dispatcher. Its connection context cancels all
	// outstanding actions on disconnect and the dispatcher drains before update.
	result := map[string]any{"status": "unavailable"}
	d.admissionMu.Lock()
	draining := d.draining
	d.admissionMu.Unlock()
	d.activeMu.Lock()
	stopped := d.locallyStopped[command.AgentID]
	d.activeMu.Unlock()
	authorized := !draining && !stopped && d.ownedBy(command.TenantID, command.OwnerActorID) && command.RunnerID == d.computerID
	if authorized && d.assignments != nil {
		rows, err := d.assignments.List(ctx)
		if err != nil {
			return err
		}
		authorized = false
		for _, row := range rows {
			if row.TenantID == command.TenantID && row.AgentID == command.AgentID && row.State == "ready" {
				authorized = true
				break
			}
		}
	} else {
		authorized = false
	}
	if !authorized {
		result = map[string]any{"status": "forbidden"}
	} else {
		callCtx, cancel := context.WithTimeout(ctx, time.Duration(request.DeadlineMS)*time.Millisecond)
		defer cancel()
		// Only Feishu mail is served. An older TeamHub may still ask for the
		// retired Live voice servers ("browser", "playground"); they stay
		// unavailable.
		if request.Server == "feishu_mail" && d.feishuMail != nil {
			result = d.feishuMail.Call(callCtx, request.Name, request.Arguments)
		}
	}
	encodedResult, err := json.Marshal(result)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(wire.ComputerToolResult{
		Type: wire.TypeExecuted, Kind: wire.KindComputerTool, ProtocolVersion: protocol.Version,
		CommandID: command.CommandID, RunnerID: command.RunnerID, ConnectionEpoch: command.ConnectionEpoch,
		TenantID: command.TenantID, OwnerActorID: command.OwnerActorID, AgentID: command.AgentID, Result: encodedResult,
	})
	if err != nil {
		return err
	}
	return stream.Send(ctx, protocol.Event{Type: protocol.EventComputerToolResult, ProtocolVersion: protocol.Version, CommandID: command.CommandID, RunnerID: command.RunnerID, Payload: payload})
}

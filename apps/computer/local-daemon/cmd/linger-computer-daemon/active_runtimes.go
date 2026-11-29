package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"

	"github.com/simplexai-labs/linger/apps/computer/local-daemon/internal/linger/assignment"
)

// assignedRuntimeTypes returns the Runtime types of the Agent Runners the
// Gateway ensured on this Daemon, sorted and without duplicates. // Runners do not count. A store error yields an empty list, so the monitor
// skips periodic probes rather than probing every Runtime.
func assignedRuntimeTypes(ctx context.Context, store assignment.Store) []string {
	records, err := store.List(ctx)
	if err != nil {
		slog.Warn("runtime_monitor.assignments_unavailable", "error", err)
		return []string{}
	}
	types := []string{}
	for _, record := range records {
		if record.State != "ready" || len(record.Runtime) == 0 {
			continue
		}
		var runtime struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(record.Runtime, &runtime) != nil || runtime.Type == "" {
			continue
		}
		if !slices.Contains(types, runtime.Type) {
			types = append(types, runtime.Type)
		}
	}
	slices.Sort(types)
	return types
}

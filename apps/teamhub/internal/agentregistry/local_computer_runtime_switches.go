package agentregistry

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/agentruntimestate"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/store"
	httpapi "github.com/simplexai-labs/linger/contracts-go/teamhubpublic"
)

var (
	// ErrLocalComputerNotOwned reports a Computer that does not exist, was
	// removed, or belongs to another Human or Tenant.
	ErrLocalComputerNotOwned = errors.New("Local Computer was not found")
	// ErrUnsupportedLocalRuntime reports a Runtime type TeamHub does not run.
	ErrUnsupportedLocalRuntime = errors.New("Runtime is not supported")
)

// RuntimeInUseError refuses to turn a Runtime off while active Agents run on
// it, so no Agent loses its Runtime without its owner moving it first.
type RuntimeInUseError struct {
	Agents []store.ListActiveAgentsOnLocalComputerRuntimeRow
}

func (e *RuntimeInUseError) Error() string { return "Runtime has active Agents" }

// SetLocalComputerRuntimeEnabled turns one Runtime of the owner's Computer on
// or off and returns the Computer as the owner now sees it. It holds the
// Computer row lock that Agent placement takes, so an Agent cannot be placed
// on the Runtime while it is being turned off.
func (s *Service) SetLocalComputerRuntimeEnabled(ctx context.Context, tenantID, ownerActorID, computerID, runtimeType string, enabled bool) (httpapi.LocalComputer, error) {
	if !agentruntimestate.IsSupportedLocalRuntimeType(runtimeType) {
		return httpapi.LocalComputer{}, ErrUnsupportedLocalRuntime
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return httpapi.LocalComputer{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	queries := s.queries.WithTx(tx)
	computer, err := queries.LockAgentRuntimeLocalComputer(ctx, computerID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (computer.Status == "removed" ||
		computer.OwnerTenantID != tenantID || computer.OwnerActorID != ownerActorID)) {
		return httpapi.LocalComputer{}, ErrLocalComputerNotOwned
	}
	if err != nil {
		return httpapi.LocalComputer{}, err
	}
	if enabled {
		err = queries.EnableLocalComputerRuntime(ctx, store.EnableLocalComputerRuntimeParams{
			ComputerID: computerID, RuntimeType: runtimeType,
		})
	} else {
		agents, listErr := queries.ListActiveAgentsOnLocalComputerRuntime(ctx, store.ListActiveAgentsOnLocalComputerRuntimeParams{
			TenantID: tenantID, ComputerID: computerID, RuntimeType: runtimeType,
		})
		if listErr != nil {
			return httpapi.LocalComputer{}, listErr
		}
		if len(agents) > 0 {
			return httpapi.LocalComputer{}, &RuntimeInUseError{Agents: agents}
		}
		err = queries.DisableLocalComputerRuntime(ctx, store.DisableLocalComputerRuntimeParams{
			ComputerID: computerID, RuntimeType: runtimeType,
		})
	}
	if err != nil {
		return httpapi.LocalComputer{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return httpapi.LocalComputer{}, err
	}
	items, err := listOwnedLocalComputers(ctx, s.queries, tenantID, ownerActorID, time.Now())
	if err != nil {
		return httpapi.LocalComputer{}, err
	}
	for _, item := range items {
		if item.ComputerId == computerID {
			return item, nil
		}
	}
	// Unlisted Computers (no workspace grant yet) still answer with their state.
	projected, err := projectStoredLocalComputerForPlacement(computer, tenantID, time.Now())
	if err != nil {
		return httpapi.LocalComputer{}, err
	}
	computers := []httpapi.LocalComputer{projected}
	if err := applyRuntimeSwitches(ctx, s.queries, computers); err != nil {
		return httpapi.LocalComputer{}, err
	}
	return computers[0], nil
}

// applyRuntimeSwitches sets the enabled flag on every Runtime of computers.
func applyRuntimeSwitches(ctx context.Context, queries *store.Queries, computers []httpapi.LocalComputer) error {
	if len(computers) == 0 {
		return nil
	}
	disabled, err := disabledRuntimesByComputer(ctx, queries, computers)
	if err != nil {
		return err
	}
	for i := range computers {
		for j := range computers[i].Runtimes {
			runtime := &computers[i].Runtimes[j]
			on := !slices.Contains(disabled[computers[i].ComputerId], string(runtime.Type))
			runtime.Enabled = &on
		}
	}
	return nil
}

// withoutDisabledRuntimes drops the Runtimes the owner turned off, so Another
// Me placement never chooses one.
func withoutDisabledRuntimes(ctx context.Context, queries *store.Queries, computers []httpapi.LocalComputer) ([]httpapi.LocalComputer, error) {
	disabled, err := disabledRuntimesByComputer(ctx, queries, computers)
	if err != nil {
		return nil, err
	}
	for i := range computers {
		off := disabled[computers[i].ComputerId]
		computers[i].Runtimes = slices.DeleteFunc(slices.Clone(computers[i].Runtimes), func(runtime httpapi.LocalComputerRuntime) bool {
			return slices.Contains(off, string(runtime.Type))
		})
	}
	return computers, nil
}

func disabledRuntimesByComputer(ctx context.Context, queries *store.Queries, computers []httpapi.LocalComputer) (map[string][]string, error) {
	ids := make([]string, 0, len(computers))
	for _, computer := range computers {
		ids = append(ids, computer.ComputerId)
	}
	rows, err := queries.ListDisabledLocalComputerRuntimes(ctx, ids)
	if err != nil {
		return nil, err
	}
	disabled := make(map[string][]string, len(rows))
	for _, row := range rows {
		disabled[row.ComputerID] = append(disabled[row.ComputerID], row.RuntimeType)
	}
	return disabled, nil
}

// requireEnabledRuntime refuses a placement on a Runtime its owner turned off.
func requireEnabledRuntime(ctx context.Context, queries *store.Queries, computerID, runtimeType string) error {
	disabled, err := queries.IsLocalComputerRuntimeDisabled(ctx, store.IsLocalComputerRuntimeDisabledParams{
		ComputerID: computerID, RuntimeType: runtimeType,
	})
	if err != nil {
		return err
	}
	if disabled {
		return ErrAgentPlacementTargetUnavailable
	}
	return nil
}

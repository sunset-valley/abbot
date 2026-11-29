package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/simplexai-labs/linger/apps/computer/local-daemon/internal/linger/assignment"
)

type fakeAssignments struct {
	records []assignment.Record
	err     error
}

func (f fakeAssignments) Apply(context.Context, assignment.Command, int) (assignment.Record, error) {
	return assignment.Record{}, errors.New("unused")
}

func (f fakeAssignments) List(context.Context) ([]assignment.Record, error) {
	return f.records, f.err
}

func TestAssignedRuntimeTypes(t *testing.T) {
	record := func(state, runtime string) assignment.Record {
		return assignment.Record{State: state, Runtime: json.RawMessage(runtime)}
	}
	store := fakeAssignments{records: []assignment.Record{
		record("ready", `{"type":"codex","model":"m"}`),
		record("ready", `{"type":"antigravity"}`),
		record("ready", `{"type":"codex"}`),
		record("removed", `{"type":"claude"}`),
		record("ready", ``),
		record("ready", `not json`),
	}}
	got := assignedRuntimeTypes(context.Background(), store)
	if want := []string{"antigravity", "codex"}; !slices.Equal(got, want) {
		t.Fatalf("assignedRuntimeTypes = %v, want %v", got, want)
	}
}

func TestAssignedRuntimeTypesStoreErrorProbesNothing(t *testing.T) {
	got := assignedRuntimeTypes(context.Background(), fakeAssignments{err: errors.New("boom")})
	if got == nil || len(got) != 0 {
		t.Fatalf("assignedRuntimeTypes = %#v, want an empty non-nil slice", got)
	}
}

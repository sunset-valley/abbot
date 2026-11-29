package localmodels

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestPiProvisioner(t *testing.T, fake *fakeTool, nodePath string, wanted *atomic.Bool, changes *atomic.Int32) *PiProvisioner {
	t.Helper()
	provisioner := NewPiProvisioner(PiProvisionerOptions{
		Tool:          &fake.tool,
		Environment:   map[string]string{"LOCALMODELS_FAKE_TOOL": "1", "HOME": t.TempDir(), "PATH": os.Getenv("PATH")},
		NodePath:      nodePath,
		Wanted:        wanted.Load,
		Changed:       func() { changes.Add(1) },
		RetryInterval: 20 * time.Millisecond,
	})
	t.Cleanup(provisioner.Close)
	return provisioner
}

func harnessPlanCalls(fake *fakeTool) int {
	count := 0
	for _, call := range fake.calls() {
		if strings.HasPrefix(call, "harness plan ") {
			count++
		}
	}
	return count
}

func TestPiProvisionerInstallsPiOnlyWhileWantedWithAHarnessDirectory(t *testing.T) {
	fake := newFakeTool(t)
	harnessDir := filepath.Join(filepath.Dir(fake.state), "harness")
	nodePath := filepath.Join(t.TempDir(), "node")
	if err := os.WriteFile(nodePath, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	var wanted atomic.Bool
	var changes atomic.Int32
	provisioner := newTestPiProvisioner(t, fake, nodePath, &wanted, &changes)

	provisioner.SetHarnessDirectory(harnessDir)
	provisioner.SetHarnessDirectory("")
	wanted.Store(true)
	provisioner.SetHarnessDirectory("")
	time.Sleep(50 * time.Millisecond)
	if provisioner.Executable() != "" || slices.ContainsFunc(fake.calls(), func(c string) bool { return strings.HasPrefix(c, "harness ") }) {
		t.Fatalf("provisioned without both a harness directory and a wanted Pi: %q %v", provisioner.Executable(), fake.calls())
	}

	provisioner.SetHarnessDirectory(harnessDir)
	want := filepath.Join(harnessDir, "tools", "pi", "1.3.0", "pi")
	waitFor(t, "Pi provisioned and discovery asked to rerun", func() bool {
		return provisioner.Executable() == want && changes.Load() == 1
	})
	if !slices.ContainsFunc(fake.calls(), func(c string) bool {
		return strings.HasPrefix(c, "harness plan ") && strings.Contains(c, "--node "+nodePath)
	}) {
		t.Fatalf("expected harness plan with --node in %v", fake.calls())
	}

	// A second provisioner finds the installed Pi without planning again.
	plans := harnessPlanCalls(fake)
	var reusedChanges atomic.Int32
	reused := newTestPiProvisioner(t, fake, "", &wanted, &reusedChanges)
	reused.SetHarnessDirectory(harnessDir)
	waitFor(t, "installed Pi reused", func() bool { return reused.Executable() == want && reusedChanges.Load() == 1 })
	if got := harnessPlanCalls(fake); got != plans {
		t.Fatalf("expected InspectPi to reuse the installed Pi, harness plans %d -> %d", plans, got)
	}
}

func TestPiProvisionerReportsFailureAndRetriesAfterBackoff(t *testing.T) {
	fake := newFakeTool(t)
	failMarker := filepath.Join(fake.state, "harness-plan-fail")
	if err := os.WriteFile(failMarker, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	harnessDir := filepath.Join(filepath.Dir(fake.state), "harness")
	var wanted atomic.Bool
	wanted.Store(true)
	var changes atomic.Int32
	provisioner := newTestPiProvisioner(t, fake, "", &wanted, &changes)

	provisioner.SetHarnessDirectory(harnessDir)
	waitFor(t, "first failure reported", func() bool { return provisioner.Failed() && changes.Load() == 1 })
	waitFor(t, "failed install retried on its own", func() bool { return harnessPlanCalls(fake) >= 2 })
	if changes.Load() != 1 {
		t.Fatalf("a repeated failure asked for discovery again: %d", changes.Load())
	}

	if err := os.Remove(failMarker); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(harnessDir, "tools", "pi", "1.3.0", "pi")
	waitFor(t, "retry succeeds once the harness recovers", func() bool {
		return provisioner.Executable() == want && !provisioner.Failed() && changes.Load() == 2
	})
}

func TestPiProvisionerReportsNoFailureOncePiIsNoLongerWanted(t *testing.T) {
	fake := newFakeTool(t)
	if err := os.WriteFile(filepath.Join(fake.state, "harness-plan-fail"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	var wanted atomic.Bool
	wanted.Store(true)
	var changes atomic.Int32
	provisioner := newTestPiProvisioner(t, fake, "", &wanted, &changes)

	provisioner.SetHarnessDirectory(filepath.Join(filepath.Dir(fake.state), "harness"))
	waitFor(t, "first failure reported", provisioner.Failed)
	wanted.Store(false)
	if provisioner.Failed() {
		t.Fatal("a provisioner whose Pi is no longer wanted still reported a failure")
	}
}

func TestPiProvisionerWithoutTheToolDoesNothing(t *testing.T) {
	provisioner := NewPiProvisioner(PiProvisionerOptions{})
	provisioner.SetHarnessDirectory(t.TempDir())
	provisioner.Close()
	if provisioner.Executable() != "" || provisioner.Failed() {
		t.Fatalf("provisioner without a tool reported %q failed=%v", provisioner.Executable(), provisioner.Failed())
	}
}

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstalledTeamHubCLIBinUsesPlatformLauncher(t *testing.T) {
	release := filepath.Join(t.TempDir(), "release with spaces")
	directory := filepath.Join(release, "cli")
	executable := filepath.Join(release, "bin", "linger-computer-daemon")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := installedTeamHubCLIBinAt(executable); got != "" {
		t.Fatalf("missing CLI was published: %q", got)
	}
	launcher := "teamhub"
	mode := os.FileMode(0o700)
	path := filepath.Join(directory, launcher)
	if err := os.WriteFile(path, []byte("platform launcher fixture"), mode); err != nil {
		t.Fatal(err)
	}
	if got := installedTeamHubCLIBinAt(executable); got != directory {
		t.Fatalf("installed CLI directory = %q, want %q", got, directory)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := installedTeamHubCLIBinAt(executable); got != "" {
		t.Fatalf("non-executable Unix CLI was published: %q", got)
	}
}

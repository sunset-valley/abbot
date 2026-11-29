package provider

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestExecutableCandidatesSearchTheDefaultInstallFolders(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	environment := map[string]string{"PATH": bin + string(filepath.ListSeparator) + "relative", "HOME": home}
	candidates := ExecutableCandidates("lark-cli", environment)
	want := []string{filepath.Join(bin, "lark-cli"), filepath.Join(home, ".local", "bin", "lark-cli")}
	for _, path := range want {
		if !slices.Contains(candidates, path) {
			t.Errorf("candidates %v miss %s", candidates, path)
		}
	}
	for _, path := range candidates {
		if !filepath.IsAbs(path) {
			t.Errorf("relative PATH entry searched: %s", path)
		}
	}
}

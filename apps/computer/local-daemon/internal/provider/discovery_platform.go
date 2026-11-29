package provider

import "path/filepath"

func executableDirectories(pathValue string, environment map[string]string) []string {
	directories := filepath.SplitList(pathValue)
	if home := environment["HOME"]; home != "" {
		directories = append(directories,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".claude", "local"),
			filepath.Join(home, ".npm-global", "bin"),
		)
	}
	return directories
}

// ExecutableCandidates lists, in search order, where Runtime discovery looks
// for name in environment: PATH, then the default install folders a CLI
// installed after the Daemon started lands in (~/.local/bin, ~/.claude/local,
// and ~/.npm-global/bin). Local tools that run
// another CLI find it the same way.
func ExecutableCandidates(name string, environment map[string]string) []string {
	return executableCandidates(name, environment["PATH"], environment)
}

func executableCandidates(name, path string, environment map[string]string) []string {
	var candidates []string
	for _, directory := range executableDirectories(path, environment) {
		if !filepath.IsAbs(directory) {
			continue
		}
		candidates = append(candidates, filepath.Join(directory, name))
	}
	return candidates
}

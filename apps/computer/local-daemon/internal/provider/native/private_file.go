package native

import (
	"io/fs"
	"os"
)

// privateModeMatches requires the permission bits to equal want exactly.
func privateModeMatches(info fs.FileInfo, want fs.FileMode) bool {
	return info.Mode().Perm() == want
}

// syncDirectory makes a completed rename durable.
func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

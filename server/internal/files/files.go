// Package files stores each room's shared files on disk. The server's copy is
// the source of truth; botd mirrors it into a local workspace for each turn.
//
// Layout under the data directory:
//
//	rooms/<room-id>/files/<path>                       current files
//	rooms/<room-id>/revisions/<path>/<time>-<sha8>     replaced versions
package files

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// MaxFileSize caps one file; larger uploads are rejected.
const MaxFileSize = 50 << 20

// ErrInvalidPath reports a path that is absolute, escapes the room, or names
// a hidden file.
var ErrInvalidPath = errors.New("invalid file path")

// ErrNotFound reports a missing file.
var ErrNotFound = errors.New("file not found")

// File describes one stored file.
type File struct {
	Path     string    `json:"path"`
	Size     int64     `json:"size"`
	SHA256   string    `json:"sha256"`
	Modified time.Time `json:"modified"`
}

// Store reads and writes room files under a data directory.
type Store struct {
	root string // <data>/rooms
}

// New returns a store rooted at dataDir.
func New(dataDir string) *Store {
	return &Store{root: filepath.Join(dataDir, "rooms")}
}

// CleanPath validates a slash-separated relative path and returns its clean
// form. Hidden segments (".git", ".DS_Store") are refused: they are tool
// state, not shared documents.
func CleanPath(p string) (string, error) {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if p == "" || strings.HasPrefix(p, "/") || strings.ContainsRune(p, 0) {
		return "", ErrInvalidPath
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", ErrInvalidPath
	}
	for _, seg := range strings.Split(clean, "/") {
		if strings.HasPrefix(seg, ".") || len(seg) > 255 {
			return "", ErrInvalidPath
		}
	}
	if len(clean) > 1024 {
		return "", ErrInvalidPath
	}
	return clean, nil
}

func (s *Store) filesDir(roomID string) string { return filepath.Join(s.root, roomID, "files") }

func (s *Store) abs(roomID, p string) (string, string, error) {
	clean, err := CleanPath(p)
	if err != nil {
		return "", "", err
	}
	return filepath.Join(s.filesDir(roomID), filepath.FromSlash(clean)), clean, nil
}

// List returns every file in a room, sorted by path.
func (s *Store) List(roomID string) ([]File, error) {
	dir := s.filesDir(roomID)
	out := []File{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		f, err := describe(p, filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		out = append(out, f)
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, err
}

func describe(abs, rel string) (File, error) {
	fh, err := os.Open(abs)
	if err != nil {
		return File{}, err
	}
	defer fh.Close()
	info, err := fh.Stat()
	if err != nil {
		return File{}, err
	}
	h := sha256.New()
	if _, err := io.Copy(h, fh); err != nil {
		return File{}, err
	}
	return File{Path: rel, Size: info.Size(), SHA256: hex.EncodeToString(h.Sum(nil)), Modified: info.ModTime().UTC()}, nil
}

// Open opens a file for reading.
func (s *Store) Open(roomID, p string) (*os.File, File, error) {
	abs, clean, err := s.abs(roomID, p)
	if err != nil {
		return nil, File{}, err
	}
	f, err := describe(abs, clean)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, File{}, ErrNotFound
	}
	if err != nil {
		return nil, File{}, err
	}
	fh, err := os.Open(abs)
	return fh, f, err
}

// Write stores r as the file's new content. If a different version existed it
// is kept as a revision, so a concurrent writer never silently loses work.
func (s *Store) Write(roomID, p string, r io.Reader) (File, error) {
	abs, clean, err := s.abs(roomID, p)
	if err != nil {
		return File{}, err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return File{}, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(abs), ".upload-*")
	if err != nil {
		return File{}, err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r, MaxFileSize+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return File{}, err
	}
	if n > MaxFileSize {
		return File{}, fmt.Errorf("file is larger than %d MB", MaxFileSize>>20)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if old, err := describe(abs, clean); err == nil {
		if old.SHA256 == sum {
			return old, nil
		}
		if err := s.keepRevision(roomID, clean, abs, old.SHA256); err != nil {
			return File{}, err
		}
	}
	if err := os.Rename(tmp.Name(), abs); err != nil {
		return File{}, err
	}
	return describe(abs, clean)
}

// RemoveRoom deletes a room's whole folder, files and revisions, for a room
// that is gone.
func (s *Store) RemoveRoom(roomID string) error {
	if roomID == "" || strings.ContainsAny(roomID, `/\.`) {
		return ErrInvalidPath
	}
	return os.RemoveAll(filepath.Join(s.root, roomID))
}

// Delete removes a file, keeping its last content as a revision.
func (s *Store) Delete(roomID, p string) error {
	abs, clean, err := s.abs(roomID, p)
	if err != nil {
		return err
	}
	old, err := describe(abs, clean)
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	// Moving the file into revisions is the deletion.
	if err := s.keepRevision(roomID, clean, abs, old.SHA256); err != nil {
		return err
	}
	// Drop directories the deletion left empty, up to the room's files dir.
	dir := filepath.Dir(abs)
	for dir != s.filesDir(roomID) && os.Remove(dir) == nil {
		dir = filepath.Dir(dir)
	}
	return nil
}

func (s *Store) keepRevision(roomID, clean, abs, sum string) error {
	dir := filepath.Join(s.root, roomID, "revisions", filepath.FromSlash(clean))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name := time.Now().UTC().Format("20060102T150405.000000000Z") + "-" + sum[:8]
	return os.Rename(abs, filepath.Join(dir, name))
}

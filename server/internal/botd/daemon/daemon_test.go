package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func writeMemory(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestMemoryLineSmall: a small memory is inlined whole, index.md first, so
// the agent sees a saved preference without reading anything.
func TestMemoryLineSmall(t *testing.T) {
	dir := writeMemory(t, map[string]string{
		"index.md":             "- [owner-preferences.md](owner-preferences.md): how the owner wants answers\n",
		"owner-preferences.md": "The owner prefers answers in Chinese with bullet points.\n",
		".hidden.md":           "not memory",
		"notes.txt":            "not markdown",
	})
	line := memoryLine(dir)
	for _, want := range []string{
		"at " + dir + ".",
		"All its pages are below; apply them without being asked.",
		"keep index.md listing every page",
		"<memory-page path=\"index.md\">",
		"<memory-page path=\"owner-preferences.md\">\nThe owner prefers answers in Chinese with bullet points.\n</memory-page>",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %q in:\n%s", want, line)
		}
	}
	if strings.Index(line, `path="index.md"`) > strings.Index(line, `path="owner-preferences.md"`) {
		t.Error("index.md should come first")
	}
	if strings.Contains(line, "not memory") || strings.Contains(line, "not markdown") {
		t.Errorf("hidden or non-Markdown file inlined:\n%s", line)
	}
}

// TestMemoryLineIndexOnly: when the pages do not all fit, only the index is
// inlined, and the agent is told to read the pages.
func TestMemoryLineIndexOnly(t *testing.T) {
	dir := writeMemory(t, map[string]string{
		"index.md":   "- [big.md](sub/big.md): a long page\n",
		"sub/big.md": strings.Repeat("long detail\n", 400),
		"another.md": "short\n",
	})
	line := memoryLine(dir)
	if !strings.Contains(line, "Its index.md is below") || !strings.Contains(line, "read the pages it lists") {
		t.Errorf("index-only wording missing:\n%s", line)
	}
	if strings.Contains(line, "long detail") || strings.Contains(line, `path="another.md"`) {
		t.Errorf("pages inlined though they do not fit:\n%s", line)
	}
	if strings.Contains(line, "longer than") {
		t.Errorf("short index reported as truncated:\n%s", line)
	}
}

// TestMemoryLineTruncated: a long index is cut at memoryInline, and the
// prompt says so.
func TestMemoryLineTruncated(t *testing.T) {
	dir := writeMemory(t, map[string]string{"index.md": strings.Repeat("- [页面](p.md): 一行说明\n", 400)})
	line := memoryLine(dir)
	if !strings.Contains(line, "longer than the 4 KB shown, so read index.md for the rest") {
		t.Errorf("truncation not stated:\n%.300s", line)
	}
	if len(line) > memoryInline+1500 {
		t.Errorf("prompt line is %d bytes", len(line))
	}
	if !utf8.ValidString(line) {
		t.Error("cut inside a character")
	}
}

// TestMemoryLineEmpty: nothing is inlined without an index.
func TestMemoryLineEmpty(t *testing.T) {
	for _, files := range []map[string]string{nil, {"index.md": "  \n"}, {"other.md": "x"}} {
		dir := writeMemory(t, files)
		line := memoryLine(dir)
		if strings.Contains(line, "<memory-page") || !strings.Contains(line, "index.md is empty so far") {
			t.Errorf("files %v: %s", files, line)
		}
	}
	if line := memoryLine(filepath.Join(t.TempDir(), "missing")); strings.Contains(line, "<memory-page") {
		t.Errorf("missing folder: %s", line)
	}
}

func TestTruncate(t *testing.T) {
	if s, cut := truncate("abc", 3); s != "abc" || cut {
		t.Errorf("got %q %v", s, cut)
	}
	if s, cut := truncate("aaaa\nbbbb\ncc", 11); s != "aaaa\nbbbb" || !cut {
		t.Errorf("got %q %v", s, cut)
	}
	if s, _ := truncate("ab界", 4); s != "ab" {
		t.Errorf("got %q", s)
	}
}

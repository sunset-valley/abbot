// Package workspace mirrors a room's shared files between the server and the
// local folder an agent works in. The server's copy is the source of truth:
// Pull brings the folder up to date before a turn, Push uploads what the
// turn changed.
package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// maxFileSize matches the server's limit; larger local files are not synced.
const maxFileSize = 50 << 20

// Client calls the server's daemon file API.
type Client struct {
	ServerURL string
	Token     string
	HTTP      *http.Client
}

type remoteFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// retryDelays spaces the retries of a request that failed on the way to the
// server (a TLS handshake timeout, a reset connection, a 502 from the proxy
// while the server restarts): such blips are common on a home network and
// pass in seconds, and failing the whole turn for one is worse than waiting.
var retryDelays = []time.Duration{time.Second, 3 * time.Second, 8 * time.Second}

func (c *Client) do(ctx context.Context, method, base, suffix string, body io.Reader) (*http.Response, error) {
	// Every file API call is idempotent (GET, PUT of a whole file, DELETE),
	// so it can be sent again as long as its body can be rewound.
	seeker, _ := body.(io.Seeker)
	start := int64(0)
	if seeker != nil {
		start, _ = seeker.Seek(0, io.SeekCurrent)
	}
	for attempt := 0; ; attempt++ {
		res, transient, err := c.once(ctx, method, base, suffix, body)
		if err == nil || !transient || attempt >= len(retryDelays) || (body != nil && seeker == nil) {
			return res, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(retryDelays[attempt]):
		}
		if seeker != nil {
			if _, serr := seeker.Seek(start, io.SeekStart); serr != nil {
				return nil, err
			}
		}
	}
}

// once sends one request; transient reports whether the failure is worth
// another try.
func (c *Client) once(ctx context.Context, method, base, suffix string, body io.Reader) (*http.Response, bool, error) {
	u := strings.TrimRight(c.ServerURL, "/") + base + suffix
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, ctx.Err() == nil, err
	}
	if res.StatusCode >= 300 && !(method == http.MethodDelete && res.StatusCode == http.StatusNotFound) {
		defer res.Body.Close()
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		transient := res.StatusCode == http.StatusBadGateway || res.StatusCode == http.StatusServiceUnavailable || res.StatusCode == http.StatusGatewayTimeout
		return nil, transient, fmt.Errorf("%s %s: %s %s", method, suffix, res.Status, strings.TrimSpace(string(msg)))
	}
	return res, false, nil
}

// GetJSON reads a JSON document from the daemon API.
func (c *Client) GetJSON(ctx context.Context, path string, out any) error {
	res, err := c.do(ctx, http.MethodGet, path, "", nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(res.Body).Decode(out)
}

// WriteFiles makes dir hold exactly files (path -> text), for a folder botd
// renders from the server (a room's memory). Writes go through a temporary
// file so a reader never sees half a file.
func WriteFiles(dir string, files map[string]string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if _, keep := files[e.Name()]; !keep && !e.IsDir() {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	for name, text := range files {
		if name != filepath.Base(name) || strings.HasPrefix(name, ".") {
			continue // flat, visible files only
		}
		tmp, err := os.CreateTemp(dir, ".write-*")
		if err != nil {
			return err
		}
		_, werr := tmp.WriteString(text)
		cerr := tmp.Close()
		if werr != nil || cerr != nil {
			os.Remove(tmp.Name())
			return errors.Join(werr, cerr)
		}
		if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
			os.Remove(tmp.Name())
			return err
		}
	}
	return nil
}

func contentSuffix(p string) string { return "/content?path=" + url.QueryEscape(p) }

// Workspace is one room's local folder plus what was last synced.
type Workspace struct {
	Client *Client
	RoomID string
	Dir    string // the folder agents work in
	State  string // JSON file recording path -> sha256 at the last sync
	// Endpoint overrides the server path of the file API, for the wiki
	// (/api/daemon/wiki/files). Empty means the room's files.
	Endpoint string
	// KeepLocal makes Pull leave alone local files changed since the last
	// sync, for a folder that several turns write at once (an agent's
	// memory): another turn's edit is uploaded by its own Push instead of
	// being overwritten with the server's copy.
	KeepLocal bool
}

func (w *Workspace) base() string {
	if w.Endpoint != "" {
		return w.Endpoint
	}
	return "/api/daemon/rooms/" + url.PathEscape(w.RoomID) + "/files"
}

// Locks serializes syncs per room on this computer, since agents of the same
// computer in one room share the folder.
var locks sync.Map

func (w *Workspace) lock() func() {
	m, _ := locks.LoadOrStore(w.Dir, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (w *Workspace) loadState() map[string]string {
	st := map[string]string{}
	if b, err := os.ReadFile(w.State); err == nil {
		json.Unmarshal(b, &st)
	}
	return st
}

func (w *Workspace) saveState(st map[string]string) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return os.WriteFile(w.State, b, 0o600)
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (w *Workspace) local(rel string) string { return filepath.Join(w.Dir, filepath.FromSlash(rel)) }

// Pull makes the folder match the server: downloads new and changed files
// and removes files the server deleted since the last sync.
func (w *Workspace) Pull(ctx context.Context) error {
	defer w.lock()()
	if err := os.MkdirAll(w.Dir, 0o755); err != nil {
		return err
	}
	res, err := w.Client.do(ctx, http.MethodGet, w.base(), "", nil)
	if err != nil {
		return err
	}
	var remote []remoteFile
	err = json.NewDecoder(res.Body).Decode(&remote)
	res.Body.Close()
	if err != nil {
		return err
	}
	prev := w.loadState()
	next := map[string]string{}
	for _, f := range remote {
		next[f.Path] = f.SHA256
		sum, err := hashFile(w.local(f.Path))
		if err == nil && sum == f.SHA256 {
			continue
		}
		if w.KeepLocal && err == nil && sum != prev[f.Path] {
			continue // changed here and not uploaded yet
		}
		if err := w.download(ctx, f.Path); err != nil {
			return err
		}
	}
	for p := range prev {
		if _, still := next[p]; still {
			continue
		}
		if w.KeepLocal {
			if sum, err := hashFile(w.local(p)); err == nil && sum != prev[p] {
				continue // changed here since; its Push uploads it again
			}
		}
		os.Remove(w.local(p))
	}
	return w.saveState(next)
}

func (w *Workspace) download(ctx context.Context, rel string) error {
	res, err := w.Client.do(ctx, http.MethodGet, w.base(), contentSuffix(rel), nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	dest := w.local(rel)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, res.Body); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dest)
}

// Push uploads files created or changed since the last sync and deletes on
// the server the files removed locally. It returns the changed paths.
func (w *Workspace) Push(ctx context.Context) ([]string, error) {
	defer w.lock()()
	prev := w.loadState()
	next := map[string]string{}
	var changed []string
	err := filepath.WalkDir(w.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		name := d.Name()
		if p != w.Dir && strings.HasPrefix(name, ".") {
			// Hidden files are tool state (.git, .DS_Store, temp files).
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > maxFileSize {
			return nil
		}
		rel, err := filepath.Rel(w.Dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		sum, err := hashFile(p)
		if err != nil {
			return err
		}
		next[rel] = sum
		if prev[rel] == sum {
			return nil
		}
		if err := w.upload(ctx, rel, p); err != nil {
			return err
		}
		changed = append(changed, rel)
		return nil
	})
	if err != nil {
		return changed, err
	}
	for p := range prev {
		if _, ok := next[p]; ok {
			continue
		}
		res, err := w.Client.do(ctx, http.MethodDelete, w.base(), contentSuffix(p), nil)
		if err != nil {
			return changed, err
		}
		res.Body.Close()
		changed = append(changed, p)
	}
	sort.Strings(changed)
	return changed, w.saveState(next)
}

func (w *Workspace) upload(ctx context.Context, rel, p string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	res, err := w.Client.do(ctx, http.MethodPut, w.base(), contentSuffix(rel), f)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

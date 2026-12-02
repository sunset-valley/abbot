package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
)

// Wiki authors.
const (
	WikiLibrarian = "librarian"
	WikiOwner     = "owner"
	WikiAgent     = "agent" // an agent writing its own memory
)

// ScopeWiki is the shared wiki. Each agent's own memory is stored in the same
// table under AgentScope(id).
const ScopeWiki = ""

// AgentScope is the revision scope of one agent's memory.
func AgentScope(agentID string) string { return "agent:" + agentID }

// WikiSource is the room messages a revision was written from.
type WikiSource struct {
	RoomID  string `json:"room_id"`
	FromSeq int64  `json:"from_seq"`
	ToSeq   int64  `json:"to_seq"`
}

// WikiRevision is one saved version of a page.
type WikiRevision struct {
	ID        int64        `json:"id"`
	Scope     string       `json:"scope,omitempty"`
	Path      string       `json:"path"`
	Body      string       `json:"body,omitempty"`
	Deleted   bool         `json:"deleted"`
	Author    string       `json:"author"`
	Note      string       `json:"note"`
	Sources   []WikiSource `json:"sources"`
	JobID     string       `json:"job_id,omitempty"`
	CreatedAt time.Time    `json:"created_at"`
}

// WikiPage is the current version of a page, as listed.
type WikiPage struct {
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	Author    string    `json:"author"`
	UpdatedAt time.Time `json:"updated_at"`
}

func sum(body string) string {
	h := sha256.Sum256([]byte(body))
	return hex.EncodeToString(h[:])
}

const revisionColumns = `id, scope, path, body, deleted, author, note, sources, COALESCE(job_id, ''), created_at`

func scanRevision(scan func(...any) error) (WikiRevision, error) {
	var r WikiRevision
	var sources, created string
	if err := scan(&r.ID, &r.Scope, &r.Path, &r.Body, &r.Deleted, &r.Author, &r.Note, &sources, &r.JobID, &created); err != nil {
		return WikiRevision{}, notFound(err)
	}
	r.CreatedAt = parseTime(created)
	if json.Unmarshal([]byte(sources), &r.Sources) != nil || r.Sources == nil {
		r.Sources = []WikiSource{}
	}
	return r, nil
}

// latest selects the newest revision of every path in one scope (the first
// argument).
const latest = `SELECT ` + revisionColumns + ` FROM wiki_revisions WHERE id IN (SELECT MAX(id) FROM wiki_revisions WHERE scope = ? GROUP BY path)`

// WikiPages lists the current pages of a scope by path.
func (s *Store) WikiPages(ctx context.Context, scope string) ([]WikiPage, error) {
	revs, err := s.queryRevisions(ctx, latest+` AND deleted = 0 ORDER BY path`, scope)
	if err != nil {
		return nil, err
	}
	out := make([]WikiPage, len(revs))
	for i, r := range revs {
		out[i] = WikiPage{Path: r.Path, Size: int64(len(r.Body)), SHA256: sum(r.Body), Author: r.Author, UpdatedAt: r.CreatedAt}
	}
	return out, nil
}

func (s *Store) queryRevisions(ctx context.Context, q string, args ...any) ([]WikiRevision, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WikiRevision{}
	for rows.Next() {
		r, err := scanRevision(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// WikiPageRevision returns a page's current revision; ErrNotFound if it does
// not exist or was deleted.
func (s *Store) WikiPageRevision(ctx context.Context, scope, path string) (WikiRevision, error) {
	r, err := scanRevision(s.DB.QueryRowContext(ctx, `SELECT `+revisionColumns+` FROM wiki_revisions WHERE scope = ? AND path = ? ORDER BY id DESC LIMIT 1`, scope, path).Scan)
	if err == nil && r.Deleted {
		return WikiRevision{}, ErrNotFound
	}
	return r, err
}

// GetWikiRevision returns one revision of a scope by ID.
func (s *Store) GetWikiRevision(ctx context.Context, scope string, id int64) (WikiRevision, error) {
	return scanRevision(s.DB.QueryRowContext(ctx, `SELECT `+revisionColumns+` FROM wiki_revisions WHERE scope = ? AND id = ?`, scope, id).Scan)
}

// WikiHistory lists a page's revisions, newest first, without bodies.
func (s *Store) WikiHistory(ctx context.Context, scope, path string) ([]WikiRevision, error) {
	revs, err := s.queryRevisions(ctx, `SELECT `+revisionColumns+` FROM wiki_revisions WHERE scope = ? AND path = ? ORDER BY id DESC LIMIT 200`, scope, path)
	for i := range revs {
		revs[i].Body = ""
	}
	return revs, err
}

// SaveWikiPage records a new revision in r.Scope; deleted marks the page
// removed. A revision identical to the current one is not saved, and changed
// is false.
func (s *Store) SaveWikiPage(ctx context.Context, r WikiRevision) (rev WikiRevision, changed bool, err error) {
	cur, err := scanRevision(s.DB.QueryRowContext(ctx, `SELECT `+revisionColumns+` FROM wiki_revisions WHERE scope = ? AND path = ? ORDER BY id DESC LIMIT 1`, r.Scope, r.Path).Scan)
	switch {
	case err == nil && cur.Deleted == r.Deleted && (r.Deleted || cur.Body == r.Body):
		return cur, false, nil
	case err == ErrNotFound && r.Deleted:
		return WikiRevision{}, false, ErrNotFound
	case err != nil && err != ErrNotFound:
		return WikiRevision{}, false, err
	}
	if r.Sources == nil {
		r.Sources = []WikiSource{}
	}
	if r.Deleted {
		r.Body = ""
	}
	sources, _ := json.Marshal(r.Sources)
	r.CreatedAt = time.Now().UTC()
	var job any
	if r.JobID != "" {
		job = r.JobID
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO wiki_revisions (scope, path, body, deleted, author, note, sources, job_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Scope, r.Path, r.Body, r.Deleted, r.Author, r.Note, string(sources), job, formatTime(r.CreatedAt))
	if err != nil {
		return WikiRevision{}, false, err
	}
	r.ID, err = res.LastInsertId()
	return r, true, err
}

// WikiHit is a search result.
type WikiHit struct {
	Path    string `json:"path"`
	Snippet string `json:"snippet"`
}

// SearchWiki finds current pages of a scope whose path or text contains every
// word of q.
func (s *Store) SearchWiki(ctx context.Context, scope, q string) ([]WikiHit, error) {
	words := strings.Fields(strings.ToLower(q))
	if len(words) == 0 {
		return []WikiHit{}, nil
	}
	revs, err := s.queryRevisions(ctx, latest+` AND deleted = 0 ORDER BY path`, scope)
	if err != nil {
		return nil, err
	}
	out := []WikiHit{}
	for _, r := range revs {
		text := strings.ToLower(r.Path + "\n" + r.Body)
		ok := true
		for _, w := range words {
			if !strings.Contains(text, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, WikiHit{Path: r.Path, Snippet: snippet(r.Body, words[0])})
		}
	}
	return out, nil
}

func snippet(body, word string) string {
	lower := strings.ToLower(body)
	i := strings.Index(lower, word)
	if i < 0 {
		i = 0
	}
	start := max(0, i-60)
	end := min(len(body), i+100)
	for start > 0 && !utf8Start(body[start]) {
		start--
	}
	for end < len(body) && !utf8Start(body[end]) {
		end++
	}
	return strings.Join(strings.Fields(body[start:end]), " ")
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// OwnerWikiPages lists shared wiki pages whose current revision the owner
// wrote.
func (s *Store) OwnerWikiPages(ctx context.Context) ([]string, error) {
	revs, err := s.queryRevisions(ctx, latest+` AND deleted = 0 AND author = ? ORDER BY path`, ScopeWiki, WikiOwner)
	out := make([]string, len(revs))
	for i, r := range revs {
		out[i] = r.Path
	}
	return out, err
}

// ---- Checkpoints and jobs ----

// WikiCheckpoint is the last message seq of a room the librarian has read.
func (s *Store) WikiCheckpoint(ctx context.Context, roomID string) (int64, error) {
	var seq int64
	err := s.DB.QueryRowContext(ctx, `SELECT last_seq FROM wiki_checkpoints WHERE room_id = ?`, roomID).Scan(&seq)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return seq, err
}

// SetWikiCheckpoint moves a room's checkpoint.
func (s *Store) SetWikiCheckpoint(ctx context.Context, roomID string, seq int64) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO wiki_checkpoints (room_id, last_seq, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(room_id) DO UPDATE SET last_seq = excluded.last_seq, updated_at = excluded.updated_at`,
		roomID, seq, formatTime(time.Now().UTC()))
	return err
}

// WikiBacklog is a room with messages the librarian has not read.
type WikiBacklog struct {
	RoomID   string
	FromSeq  int64 // checkpoint
	LastSeq  int64
	Count    int
	LastAt   time.Time
	Streamed bool // a reply is still streaming
}

// WikiBacklogs lists rooms with memory on and new complete messages after
// their checkpoint. Mail discussions are never read: each is about one
// email only, and stays out of the shared memory.
func (s *Store) WikiBacklogs(ctx context.Context) ([]WikiBacklog, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT r.id, COALESCE(c.last_seq, 0),
			MAX(m.seq), COUNT(*), MAX(m.created_at),
			EXISTS (SELECT 1 FROM messages s WHERE s.room_id = r.id AND s.status = 'streaming')
		FROM rooms r
		LEFT JOIN wiki_checkpoints c ON c.room_id = r.id
		JOIN messages m ON m.room_id = r.id AND m.seq > COALESCE(c.last_seq, 0) AND m.status = 'complete'
		WHERE r.memory = 1 AND r.mail_thread_id = ''
		GROUP BY r.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WikiBacklog
	for rows.Next() {
		var b WikiBacklog
		var last string
		if err := rows.Scan(&b.RoomID, &b.FromSeq, &b.LastSeq, &b.Count, &last, &b.Streamed); err != nil {
			return nil, err
		}
		b.LastAt = parseTime(last)
		out = append(out, b)
	}
	return out, rows.Err()
}

// Wiki job kinds.
const (
	WikiIngest = "ingest" // fold one room's new messages into the wiki
	WikiTidy   = "tidy"   // reorganize the pages changed since the last tidy-up
)

// WikiJob is one librarian run.
type WikiJob struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	RoomID     string     `json:"room_id"` // empty for a tidy-up
	AgentID    string     `json:"agent_id"`
	FromSeq    int64      `json:"from_seq"`
	ToSeq      int64      `json:"to_seq"`
	Status     string     `json:"status"`
	Error      string     `json:"error"`
	Summary    string     `json:"summary"`
	Changed    []string   `json:"changed"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

// CreateWikiJob records a running job.
func (s *Store) CreateWikiJob(ctx context.Context, j WikiJob) error {
	if j.Kind == "" {
		j.Kind = WikiIngest
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO wiki_jobs (id, kind, room_id, agent_id, from_seq, to_seq, status, created_at) VALUES (?, ?, ?, ?, ?, ?, 'running', ?)`,
		j.ID, j.Kind, nullable(j.RoomID), j.AgentID, j.FromSeq, j.ToSeq, formatTime(time.Now().UTC()))
	return err
}

// FinishWikiJob records a job's outcome.
func (s *Store) FinishWikiJob(ctx context.Context, id, status, errText, summary string, changed []string) error {
	if changed == nil {
		changed = []string{}
	}
	c, _ := json.Marshal(changed)
	_, err := s.DB.ExecContext(ctx, `UPDATE wiki_jobs SET status = ?, error = ?, summary = ?, changed = ?, finished_at = ? WHERE id = ?`,
		status, errText, summary, string(c), formatTime(time.Now().UTC()), id)
	return err
}

// WikiJobs lists recent jobs, newest first.
func (s *Store) WikiJobs(ctx context.Context, limit int) ([]WikiJob, error) {
	return s.wikiJobsWhere(ctx, "", limit)
}

func (s *Store) wikiJobsWhere(ctx context.Context, where string, limit int, args ...any) ([]WikiJob, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, kind, COALESCE(room_id, ''), COALESCE(agent_id, ''), from_seq, to_seq, status, error, summary, changed, created_at, finished_at
		FROM wiki_jobs `+where+` ORDER BY created_at DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WikiJob{}
	for rows.Next() {
		var j WikiJob
		var changed, created string
		var finished sql.NullString
		if err := rows.Scan(&j.ID, &j.Kind, &j.RoomID, &j.AgentID, &j.FromSeq, &j.ToSeq, &j.Status, &j.Error, &j.Summary, &changed, &created, &finished); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(changed), &j.Changed)
		if j.Changed == nil {
			j.Changed = []string{}
		}
		j.CreatedAt = parseTime(created)
		if finished.Valid {
			t := parseTime(finished.String)
			j.FinishedAt = &t
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// LastTidyJob returns the latest tidy-up job, or ErrNotFound.
func (s *Store) LastTidyJob(ctx context.Context) (WikiJob, error) {
	jobs, err := s.wikiJobsWhere(ctx, `WHERE kind = 'tidy'`, 1)
	if err != nil {
		return WikiJob{}, err
	}
	if len(jobs) == 0 {
		return WikiJob{}, ErrNotFound
	}
	return jobs[0], nil
}

// WikiTidyBacklog lists the shared wiki's pages changed after revision
// afterID by anything but a tidy-up, oldest change first, with the ID of
// each page's first such change; deleted pages are left out. newest is the
// newest such revision (afterID if none).
func (s *Store) WikiTidyBacklog(ctx context.Context, afterID int64) (pages []TidyPage, newest int64, err error) {
	const changes = `FROM wiki_revisions WHERE scope = '' AND id > ?
		AND (job_id IS NULL OR job_id NOT IN (SELECT id FROM wiki_jobs WHERE kind = 'tidy'))`
	if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), ?) `+changes, afterID, afterID).Scan(&newest); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT c.path, c.first FROM (SELECT path, MIN(id) AS first `+changes+` GROUP BY path) c
		WHERE (SELECT deleted FROM wiki_revisions x WHERE x.scope = '' AND x.path = c.path ORDER BY x.id DESC LIMIT 1) = 0
		ORDER BY c.first`, afterID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	pages = []TidyPage{}
	for rows.Next() {
		var p TidyPage
		if err := rows.Scan(&p.Path, &p.First); err != nil {
			return nil, 0, err
		}
		pages = append(pages, p)
	}
	return pages, newest, rows.Err()
}

// TidyPage is a page waiting for a tidy-up.
type TidyPage struct {
	Path  string
	First int64 // its first revision after the checkpoint
}

// SetMessageMemory includes or excludes a message from memory.
func (s *Store) SetMessageMemory(ctx context.Context, id string, memory bool) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE messages SET memory = ? WHERE id = ?`, memory, id))
}

// GetMeta reads a server setting; empty if unset.
func (s *Store) GetMeta(ctx context.Context, key string) (string, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

// SetMeta writes a server setting.
func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// LastWikiJob returns the room's latest librarian job, or ErrNotFound.
func (s *Store) LastWikiJob(ctx context.Context, roomID string) (WikiJob, error) {
	jobs, err := s.wikiJobsWhere(ctx, `WHERE room_id = ?`, 1, roomID)
	if err != nil {
		return WikiJob{}, err
	}
	if len(jobs) == 0 {
		return WikiJob{}, ErrNotFound
	}
	return jobs[0], nil
}

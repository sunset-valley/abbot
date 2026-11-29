package integration_test

import (
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/app"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/config"
)

func TestRetentionDeletesExpiredRows(t *testing.T) {
	allowParallelIntegrationTest(t)
	ctx := t.Context()
	databaseURL := newIntegrationDatabase(t)
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cfg := config.ForTest(func(c *config.Config) {
		c.ArtifactStorageRoot = integrationArtifactRoot(t)
		c.DatabaseURL = databaseURL
		c.SessionTTL = time.Hour
		c.CookieName = "teamhub_session"
	})
	exec := func(sql string, arguments ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, arguments...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(sql string, arguments ...any) int {
		t.Helper()
		var rows int
		if err := pool.QueryRow(ctx, sql, arguments...).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}

	// Prepare the rows with River off, then start a second App whose retention
	// job runs on start.
	prepared, err := newIntegrationApp(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(prepared.Handler())
	env := &testEnv{t: t, databaseURL: databaseURL, pool: pool, server: server}
	alice := env.login("alice", alicePassword)
	suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
	roomID := env.createRoom(alice, acmeTenant, "Retention "+suffix, "retention-room-"+suffix)
	env.createMessage(alice, roomID, "old one", "retention-old-one-"+suffix)
	env.createMessage(alice, roomID, "old two", "retention-old-two-"+suffix)

	env.createMessage(alice, roomID, "fresh", "retention-fresh-"+suffix)
	server.Close()
	prepared.Close()

	exec(`INSERT INTO auth_sessions(id,account_id,token_hash,created_at,expires_at,revoked_at,revoked_reason) VALUES
		($1,'account_alice',sha256(convert_to($1,'UTF8')),now()-interval '2 days',now()-interval '1 day',NULL,NULL),
		($2,'account_alice',sha256(convert_to($2,'UTF8')),now(),now()+interval '1 hour',now(),'logout')`,
		"retention-expired-"+suffix, "retention-revoked-"+suffix)
	exec(`INSERT INTO room_reminders(
			id,tenant_id,room_id,created_by_actor_id,instruction,name,timezone,
			cadence_kind,run_at,hour,minute,enabled,next_run_at,updated_at
		) VALUES
		($1,$4,$5,'actor_acme_alice','Done','Done','UTC','once',now()-interval '8 days',NULL,NULL,false,NULL,now()-interval '8 days'),
		($2,$4,$5,'actor_acme_alice','Recent','Recent','UTC','once',now()-interval '1 day',NULL,NULL,false,NULL,now()-interval '1 day'),
		($3,$4,$5,'actor_acme_alice','Daily','Daily','UTC','daily',NULL,9,0,false,NULL,now()-interval '8 days')`,
		"retention-once-done-"+suffix, "retention-once-recent-"+suffix, "retention-daily-"+suffix, acmeTenant, roomID)
	exec(`INSERT INTO routine_event_deliveries(routine_id,source,upstream_event_id,created_at) VALUES
		($1,'gmail','old',now()-interval '31 days'),($1,'gmail','recent',now()-interval '1 day')`,
		"retention-daily-"+suffix)
	// Memory: a revoked Agent's memory goes while an active Agent's stays.
	revokedAgentID, activeAgentID := "retention-revoked-agent-"+suffix, "retention-active-agent-"+suffix
	insertRuntimeRegistrationFixture(t, pool, revokedAgentID, "revoked")
	insertRuntimeRegistrationFixture(t, pool, activeAgentID, "active")
	exec(`INSERT INTO agent_memories(agent_id,revision,document) VALUES($1,1,'{}'),($2,1,'{}')`, revokedAgentID, activeAgentID)
	swept, err := newIntegrationApp(ctx, cfg, starting(app.JobQueue))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(swept.Close)
	server = httptest.NewServer(swept.Handler())
	registerIntegrationServerCleanup(t, server)
	env.server = server

	// Every rule must run cleanly, including the ones this test does not seed.
	deadline := time.Now().Add(15 * time.Second)
	for {
		var state, jobErrors string
		err := pool.QueryRow(ctx, `
			SELECT state::text, coalesce(errors::text,'') FROM river_job
			WHERE kind='maintenance.retention' ORDER BY id DESC LIMIT 1`).Scan(&state, &jobErrors)
		if err == nil && state == "completed" {
			break
		}
		if err == nil && jobErrors != "" {
			t.Fatalf("retention job state=%s errors=%s", state, jobErrors)
		}
		if time.Now().After(deadline) {
			t.Fatalf("retention job did not complete: state=%q err=%v", state, err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	for _, check := range []struct {
		name string
		sql  string
		args []any
		want int
	}{
		{"expired and revoked Sessions", `SELECT count(*) FROM auth_sessions WHERE id IN ($1,$2)`,
			[]any{"retention-expired-" + suffix, "retention-revoked-" + suffix}, 0},
		{"finished one-shot Routine", `SELECT count(*) FROM room_reminders WHERE id=$1`,
			[]any{"retention-once-done-" + suffix}, 0},
		{"recent one-shot and disabled daily Routines", `SELECT count(*) FROM room_reminders WHERE id IN ($1,$2)`,
			[]any{"retention-once-recent-" + suffix, "retention-daily-" + suffix}, 2},
		{"Routine event deliveries", `SELECT count(*) FROM routine_event_deliveries WHERE routine_id=$1`,
			[]any{"retention-daily-" + suffix}, 1},
		{"memory of the revoked Agent", `SELECT count(*) FROM agent_memories WHERE agent_id=$1`,
			[]any{revokedAgentID}, 0},
		{"memory of the active Agent", `SELECT count(*) FROM agent_memories WHERE agent_id=$1`,
			[]any{activeAgentID}, 1},
	} {
		if got := count(check.sql, check.args...); got != check.want {
			t.Errorf("%s: %d rows, want %d", check.name, got, check.want)
		}
	}
}

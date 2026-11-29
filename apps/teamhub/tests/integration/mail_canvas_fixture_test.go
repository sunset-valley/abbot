package integration_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/config"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/document"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/roomdocument"
	nodeservicesinternal "github.com/simplexai-labs/linger/contracts-go/nodeservicesinternal"
)

// canvasRuntime is a Document Runtime whose state is the canvas Markdown
// itself: it imports Markdown as is and exports it, or its header and
// paragraphs as blocks. It applies no changes.
func canvasRuntime(t *testing.T) *httptest.Server {
	t.Helper()
	digest := func(data []byte) string {
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])
	}
	none := nodeservicesinternal.CompleteReferences{DocumentAssetIds: []string{}, DocumentThreadIds: []string{}}
	blocks := func(markdown string) []byte {
		parts := strings.SplitN(markdown, "```\n\n", 2)
		list := []map[string]any{{
			"id": "b1", "type": "codeBlock",
			"content": []map[string]string{{"type": "text", "text": strings.TrimSuffix(strings.TrimPrefix(parts[0], "```\n"), "\n")}},
		}}
		if len(parts) == 2 {
			for index, paragraph := range strings.Split(strings.TrimSpace(parts[1]), "\n\n") {
				list = append(list, map[string]any{
					"id": "b" + string(rune('2'+index)), "type": "paragraph",
					"content": []map[string]string{{"type": "text", "text": paragraph}},
				})
			}
		}
		encoded, _ := json.Marshal(map[string]any{"blocks": list})
		return encoded
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		write := func(value any) { _ = json.NewEncoder(w).Encode(value) }
		switch r.URL.Path {
		case "/internal/v1/documents/import":
			var request nodeservicesinternal.ImportDocumentRequest
			if json.NewDecoder(r.Body).Decode(&request) != nil || request.SourceBytes == nil {
				break
			}
			source, _ := base64.StdEncoding.DecodeString(*request.SourceBytes)
			write(nodeservicesinternal.ComputedDocumentState{
				BytesSha256: digest(source), StateHash: digest(source), StateHashVersion: 1,
				StateBytes: base64.StdEncoding.EncodeToString(source), StateVector: base64.StdEncoding.EncodeToString([]byte{1}),
				CompleteReferences: none, Warnings: []string{},
			})
			return
		case "/internal/v1/documents/export":
			var request nodeservicesinternal.ExportDocumentRequest
			if json.NewDecoder(r.Body).Decode(&request) != nil {
				break
			}
			state, _ := base64.StdEncoding.DecodeString(request.State.StateBytes)
			body, media := state, nodeservicesinternal.Textmarkdown
			if request.Format == "blocks" {
				body, media = blocks(string(state)), nodeservicesinternal.Applicationjson
			}
			write(nodeservicesinternal.ExportDocumentResult{
				Bytes: base64.StdEncoding.EncodeToString(body), SizeBytes: int64(len(body)), Sha256: digest(body),
				MediaType: media, CompleteReferences: none, Warnings: []string{},
			})
			return
		}
		http.Error(w, "unsupported canvas Runtime request", http.StatusBadRequest)
	}))
	registerIntegrationServerCleanup(t, server)
	return server
}

// newMailCanvasRoom starts TeamHub on the canvas Runtime that configure
// names and returns Alice's Room with the official Agent as a member, where
// openMailCanvas places email canvases.
func newMailCanvasRoom(t *testing.T, options []appOption, configure func(*config.Config)) (*testEnv, *http.Client, string) {
	t.Helper()
	databaseURL := newIntegrationDatabase(t)
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	appConfig := config.ForTest(func(c *config.Config) {
		c.DatabaseURL = databaseURL
		c.SessionTTL = time.Hour
		c.CookieName = "teamhub_session"
		c.TeamHubInternalToken = teamHubInternalToken
		c.NodeServicesInternalToken = nodeServicesInternalToken
		c.AgentRunTokenSecret = agentRunTokenSecret
		c.ArtifactStorageRoot = t.TempDir()
	})
	configure(&appConfig)
	application, err := newIntegrationApp(context.Background(), appConfig, options...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(application.Close)
	server := httptest.NewServer(application.Handler())
	registerIntegrationServerCleanup(t, server)
	env := &testEnv{t: t, databaseURL: databaseURL, pool: pool, server: server, application: application}
	alice := env.login("alice", alicePassword)
	roomID := env.createRoom(alice, acmeTenant, "Mail canvas", "mail-canvas-room")
	if code, body := putRoomMember(t, env, alice, roomID, "actor_acme_official", "member"); code != http.StatusOK {
		t.Fatalf("add Agent=%d %s", code, body)
	}
	return env, alice, roomID
}

// openMailCanvas creates an email canvas for target as the official Agent in
// roomID, the way the canvas Skill writes one, and returns its Document ID.
func openMailCanvas(t *testing.T, env *testEnv, runtimeURL, roomID, invocation, target, to, subject, body string) string {
	t.Helper()
	runtime, err := roomdocument.NewHTTPRuntime(runtimeURL, nodeServicesInternalToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	markdown := "```\ncanvas: " + target + "\nto: " + to + "\ncc:\nsubject: " + subject +
		"\nstatus: editing\nlink:\nexternal_id:\n```\n\n" + strings.TrimSpace(body) + "\n"
	created, err := document.NewWithRuntime(env.pool, runtime, nil).CreateAgentDocument(t.Context(), document.CreateAgentDocumentInput{
		Principal: issueAgentPrincipal(t, env.pool, acmeOfficialAgentManagementID), TargetKind: "room", TargetID: roomID,
		SourceInvocationID: "mail-canvas-" + invocation, Title: subject, Markdown: markdown,
	})
	if err != nil {
		t.Fatalf("open canvas %s: %v", invocation, err)
	}
	return created.DocumentID
}

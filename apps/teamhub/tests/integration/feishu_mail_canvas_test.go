package integration_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/simplexai-labs/linger/apps/teamhub/internal/app"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/config"
)

// With only Feishu Mail connected, the Human sends an email canvas for
// Feishu Mail from its card in the chat.
func TestFeishuMailCanvasIsSentFromTheCard(t *testing.T) {
	allowParallelIntegrationTest(t)
	runtime := canvasRuntime(t)
	fake := newFakeFeishu(t)
	env, alice, roomID := newMailCanvasRoom(t, []appOption{starting(app.JobQueue), withAgentManagement(&recordingAgentManagement{}), withFeishuComputer(fake)}, func(cfg *config.Config) {
		cfg.RoomDocument.RuntimeURL = runtime.URL
	})
	connectionID := authorizeFeishuMail(t, env, alice, fake, nil)
	if status, _, body := env.request(alice, http.MethodPut, "/v0/external-connections/"+connectionID+"/agent-grants/actor_acme_official", map[string]bool{"granted": true}, ""); status != http.StatusOK {
		t.Fatalf("grant status=%d body=%s", status, body)
	}
	state := func(documentID string) map[string]any {
		t.Helper()
		status, _, body := env.request(alice, http.MethodGet, "/v0/documents/"+documentID+"/mail", nil, "")
		var decoded map[string]any
		if status != http.StatusOK || json.Unmarshal(body, &decoded) != nil {
			t.Fatalf("mail state=%d %s", status, body)
		}
		return decoded
	}
	secondID := openMailCanvas(t, env, runtime.URL, roomID, "feishu-1", "feishu_mail", "bob@example.com", "Budget", "Hi Bob,\n\nBudget attached soon.")
	if state(secondID)["target"] != "feishu_mail" {
		t.Fatalf("canvas target=%v", state(secondID))
	}
	current := state(secondID)
	status, _, body := env.request(alice, http.MethodPost, "/v0/documents/"+secondID+"/mail", map[string]string{
		"connection_id": connectionID, "request_id": "request-feishu-000001", "source_digest": current["source_digest"].(string),
	}, "")
	if status != http.StatusAccepted {
		t.Fatalf("card send=%d %s", status, body)
	}
	deadline := time.Now().Add(20 * time.Second)
	for state(secondID)["status"] != "sent" {
		if time.Now().After(deadline) {
			t.Fatalf("card delivery=%v", state(secondID))
		}
		time.Sleep(100 * time.Millisecond)
	}
	if sent := fake.sentDrafts(); len(sent) != 1 {
		t.Fatalf("sent=%v", sent)
	}
}

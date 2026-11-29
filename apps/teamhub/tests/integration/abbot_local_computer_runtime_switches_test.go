package integration_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

// runtimeEnabled reads one Runtime's switch from a LocalComputer body.
func runtimeEnabled(t *testing.T, body []byte, runtimeType string) bool {
	t.Helper()
	var computer struct {
		Runtimes []struct {
			Type    string `json:"type"`
			Enabled *bool  `json:"enabled"`
		} `json:"runtimes"`
	}
	if err := json.Unmarshal(body, &computer); err != nil {
		t.Fatalf("decode Local Computer: %v body=%s", err, body)
	}
	for _, runtime := range computer.Runtimes {
		if runtime.Type == runtimeType {
			if runtime.Enabled == nil {
				t.Fatalf("Runtime %s has no enabled flag: %s", runtimeType, body)
			}
			return *runtime.Enabled
		}
	}
	t.Fatalf("Runtime %s missing: %s", runtimeType, body)
	return false
}

// The owner turns a Runtime off: no Agent can be placed on it until it is on
// again, and it cannot be turned off while an Agent runs on it.
func TestLocalComputerRuntimeSwitch(t *testing.T) {
	allowParallelIntegrationTest(t)
	env, alice := newAgentRegistrationEnv(t, &recordingAgentManagement{})
	switchPath := "/v0/tenants/" + acmeTenant + "/local-computers/" + fixtureComputerID + "/runtimes/"
	create := func(name string) (int, []byte) {
		status, _, body := env.request(alice, http.MethodPost, "/v0/tenants/"+acmeTenant+"/agents", map[string]any{
			"name": name, "instructions": "Review changes.", "runtime": fixtureRuntime("gpt-5.6-luna"), "agent_type": "general",
		}, "")
		return status, body
	}

	status, _, body := env.request(alice, http.MethodPut, switchPath+"codex", map[string]any{"enabled": false}, "")
	if status != http.StatusOK || runtimeEnabled(t, body, "codex") || !runtimeEnabled(t, body, "claude") {
		t.Fatalf("turn codex off status=%d body=%s", status, body)
	}
	status, _, body = env.request(alice, http.MethodGet, "/v0/tenants/"+acmeTenant+"/local-computers", nil, "")
	if status != http.StatusOK || !containsJSONText(body, `"enabled":false`) {
		t.Fatalf("list after turning codex off status=%d body=%s", status, body)
	}
	if status, body := create("Blocked Reviewer"); status != http.StatusConflict || !containsJSONText(body, "AGENT_PLACEMENT_TARGET_UNAVAILABLE") {
		t.Fatalf("create on a Runtime that is off status=%d body=%s", status, body)
	}

	status, _, body = env.request(alice, http.MethodPut, switchPath+"codex", map[string]any{"enabled": true}, "")
	if status != http.StatusOK || !runtimeEnabled(t, body, "codex") {
		t.Fatalf("turn codex on status=%d body=%s", status, body)
	}
	if status, body := create("Placed Reviewer"); status != http.StatusCreated {
		t.Fatalf("create on a Runtime that is on status=%d body=%s", status, body)
	}
	status, _, body = env.request(alice, http.MethodPut, switchPath+"codex", map[string]any{"enabled": false}, "")
	if status != http.StatusConflict || !containsJSONText(body, "LOCAL_COMPUTER_RUNTIME_IN_USE") || !containsJSONText(body, "Placed Reviewer") {
		t.Fatalf("turn codex off under an Agent status=%d body=%s", status, body)
	}

	if status, _, body := env.request(alice, http.MethodPut, switchPath+"gemini", map[string]any{"enabled": false}, ""); status != http.StatusBadRequest {
		t.Fatalf("unsupported Runtime status=%d body=%s", status, body)
	}
	if status, _, body := env.request(alice, http.MethodPut, "/v0/tenants/"+acmeTenant+"/local-computers/computer_missing/runtimes/codex",
		map[string]any{"enabled": false}, ""); status != http.StatusNotFound {
		t.Fatalf("missing Computer status=%d body=%s", status, body)
	}
}

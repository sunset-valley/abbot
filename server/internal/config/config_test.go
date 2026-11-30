package config

import "testing"

func TestLoadDefaults(t *testing.T) {
	cfg, err := load(func(k string) string {
		if k == "BOT_OWNER_PASSWORD" {
			return "pw"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != ":8091" || cfg.DataDir != "data" || cfg.WebDir != "" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadRejectsMissingWebDir(t *testing.T) {
	env := map[string]string{"BOT_WEB_DIR": t.TempDir() + "/missing", "BOT_OWNER_PASSWORD": "pw"}
	if _, err := load(func(k string) string { return env[k] }); err == nil {
		t.Fatal("expected an error for a missing web dir")
	}
}

func TestLoadRequiresOwnerPassword(t *testing.T) {
	if _, err := load(func(string) string { return "" }); err == nil {
		t.Fatal("expected an error without BOT_OWNER_PASSWORD")
	}
}

func TestLoadSlackNeedsAllSettings(t *testing.T) {
	env := map[string]string{"BOT_OWNER_PASSWORD": "pw", "BOT_SLACK_APP_TOKEN": "xapp-1"}
	if _, err := load(func(k string) string { return env[k] }); err == nil {
		t.Fatal("expected an error with only part of the Slack settings")
	}
	env["BOT_SLACK_BOT_TOKEN"], env["BOT_SLACK_OWNER_ID"] = "xoxb-1", "U1"
	cfg, err := load(func(k string) string { return env[k] })
	if err != nil || !cfg.SlackEnabled() {
		t.Fatalf("slack config: %v %+v", err, cfg)
	}
}

func TestLoadGoogleSettings(t *testing.T) {
	env := map[string]string{"BOT_OWNER_PASSWORD": "pw", "BOT_GOOGLE_CLIENT_ID": "id"}
	get := func(k string) string { return env[k] }
	if _, err := load(get); err == nil {
		t.Fatal("expected an error without the client secret")
	}
	env["BOT_GOOGLE_CLIENT_SECRET"] = "secret"
	if _, err := load(get); err == nil {
		t.Fatal("expected an error without BOT_PUBLIC_URL")
	}
	env["BOT_PUBLIC_URL"] = "https://bot.example.com/"
	cfg, err := load(get)
	if err != nil || !cfg.GoogleEnabled() || cfg.PublicURL != "https://bot.example.com" {
		t.Fatalf("google config: %v %+v", err, cfg)
	}
	env["BOT_PUBLIC_URL"] = "bot.example.com"
	if _, err := load(get); err == nil {
		t.Fatal("expected an error for a URL without a scheme")
	}
}

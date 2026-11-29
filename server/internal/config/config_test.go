package config

import "testing"

func TestLoadDefaults(t *testing.T) {
	cfg, err := load(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != ":8091" || cfg.DataDir != "data" || cfg.WebDir != "" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadRejectsMissingWebDir(t *testing.T) {
	env := map[string]string{"BOT_WEB_DIR": t.TempDir() + "/missing"}
	if _, err := load(func(k string) string { return env[k] }); err == nil {
		t.Fatal("expected an error for a missing web dir")
	}
}

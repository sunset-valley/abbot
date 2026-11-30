// Package config holds botd's settings: where its home directory is and the
// pairing saved there. No other botd package reads the environment.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Pairing is what `botd pair` saves.
type Pairing struct {
	ServerURL  string `json:"server_url"`
	ComputerID string `json:"computer_id"`
	Token      string `json:"token"`
}

// Home is botd's directory: $BOTD_HOME, or ~/.bot.
func Home() (string, error) {
	if h := os.Getenv("BOTD_HOME"); h != "" {
		return h, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".bot"), nil
}

// ShellPath is the PATH botd was started with; `botd install` records it so
// the launchd job finds the same provider CLIs.
func ShellPath() string { return os.Getenv("PATH") }

// AgyMode is how botd runs agy: "acp" (`agy acp`) or "print" (`agy -p`, the
// default), as set by `botd agy-mode`.
func AgyMode(home string) string {
	data, err := os.ReadFile(filepath.Join(home, "agy-mode"))
	if err == nil && strings.TrimSpace(string(data)) == "acp" {
		return "acp"
	}
	return "print"
}

// SetAgyMode saves the agy mode.
func SetAgyMode(home, mode string) error {
	if mode != "acp" && mode != "print" {
		return fmt.Errorf("unknown agy mode %q; use acp or print", mode)
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(home, "agy-mode"), []byte(mode+"\n"), 0o600)
}

func pairingPath(home string) string { return filepath.Join(home, "botd.json") }

// ErrNotPaired means `botd pair` has not run on this computer.
var ErrNotPaired = errors.New("this computer is not paired; run `botd pair <server-url> <code>` first")

// LoadPairing reads the saved pairing.
func LoadPairing(home string) (Pairing, error) {
	b, err := os.ReadFile(pairingPath(home))
	if errors.Is(err, os.ErrNotExist) {
		return Pairing{}, ErrNotPaired
	}
	if err != nil {
		return Pairing{}, err
	}
	var p Pairing
	if err := json.Unmarshal(b, &p); err != nil {
		return Pairing{}, fmt.Errorf("read %s: %w", pairingPath(home), err)
	}
	if p.ServerURL == "" || p.Token == "" {
		return Pairing{}, ErrNotPaired
	}
	return p, nil
}

// SavePairing writes the pairing readable only by the owner, since the token
// lets anyone act as this computer.
func SavePairing(home string, p Pairing) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := pairingPath(home) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, pairingPath(home))
}

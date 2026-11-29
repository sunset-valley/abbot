// Package launchd installs botd as a macOS launchd user agent, so it starts
// at login and restarts if it exits.
package launchd

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Label identifies the botd job.
const Label = "cc.ihugo.bot.botd"

// Job describes the launchd job.
type Job struct {
	Executable string // absolute path to botd
	Home       string // BOTD_HOME
	Path       string // PATH for provider CLIs; launchd's default is minimal
	LogDir     string
}

func esc(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// Plist renders the job's property list.
func Plist(j Job) string {
	log := filepath.Join(j.LogDir, "botd.log")
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + Label + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + esc(j.Executable) + `</string>
		<string>run</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>BOTD_HOME</key>
		<string>` + esc(j.Home) + `</string>
		<key>PATH</key>
		<string>` + esc(j.Path) + `</string>
	</dict>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>10</integer>
	<key>ProcessType</key>
	<string>Interactive</string>
	<key>StandardOutPath</key>
	<string>` + esc(log) + `</string>
	<key>StandardErrorPath</key>
	<string>` + esc(log) + `</string>
</dict>
</plist>
`
}

// PlistPath is where the user agent's plist lives.
func PlistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", Label+".plist"), nil
}

// LogDir is where botd's log goes.
func LogDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Logs", "botd"), nil
}

func domain() string { return "gui/" + strconv.Itoa(os.Getuid()) }

func supported() error {
	if runtime.GOOS != "darwin" {
		return errors.New("botd install manages a macOS launchd agent; on other systems run `botd run` under your service manager")
	}
	return nil
}

// Install writes the plist and (re)loads the job.
func Install(j Job) error {
	if err := supported(); err != nil {
		return err
	}
	path, err := PlistPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(j.LogDir, 0o755); err != nil {
		return err
	}
	// Replacing a loaded job requires unloading it first; ignore "not loaded".
	exec.Command("launchctl", "bootout", domain()+"/"+Label).Run()
	if err := os.WriteFile(path, []byte(Plist(j)), 0o644); err != nil {
		return err
	}
	if out, err := exec.Command("launchctl", "bootstrap", domain(), path).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl bootstrap: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Uninstall unloads the job and removes the plist.
func Uninstall() error {
	if err := supported(); err != nil {
		return err
	}
	path, err := PlistPath()
	if err != nil {
		return err
	}
	exec.Command("launchctl", "bootout", domain()+"/"+Label).Run()
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Status reports whether the job is loaded and its launchctl description.
func Status() (bool, string) {
	out, err := exec.Command("launchctl", "print", domain()+"/"+Label).CombinedOutput()
	return err == nil, string(out)
}

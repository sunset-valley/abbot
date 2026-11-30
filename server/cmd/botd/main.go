// Command botd is the daemon that runs agents on a computer. It dials out to
// the server and runs provider CLIs locally.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/sunset-valley/abbot/server/internal/botd/botmcp"
	"github.com/sunset-valley/abbot/server/internal/botd/browser"
	"github.com/sunset-valley/abbot/server/internal/botd/config"
	"github.com/sunset-valley/abbot/server/internal/botd/daemon"
	"github.com/sunset-valley/abbot/server/internal/botd/launchd"
	"github.com/sunset-valley/abbot/server/internal/botd/provider"
	"github.com/sunset-valley/abbot/server/internal/version"
)

const usage = `usage: botd <command>

commands:
  pair <server-url> <code> [--name NAME]   pair this computer with a server
  run                                      connect and run agent turns
  install                                  run botd at login (macOS launchd)
  uninstall                                remove the launchd job
  status                                   show pairing and launchd status
  browser                                  open the agent browser to sign in to sites
  agy-browser on|off                       give agy agents the browser (edits agy's MCP config)
  agy-mcp on|off                           give agy agents the bot tools: room notes, tasks, routines (edits agy's MCP config)
  version                                  print the botd version
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "pair":
		err = pair(os.Args[2:])
	case "run":
		err = run()
	case "install":
		err = install()
	case "uninstall":
		err = launchd.Uninstall()
		if err == nil {
			fmt.Println("Removed the botd launchd job.")
		}
	case "status":
		err = status()
	case "browser":
		err = browser.OpenWindow(context.Background(), browser.Chrome{Home: mustHome()})
		if err == nil {
			fmt.Println("Opened a window of the agent browser. Sign in to sites there; every agent on this computer shares those sessions.")
		}
	case "browser-mcp":
		err = browserMCP(os.Args[2:])
	case "agy-browser":
		err = agyBrowser(os.Args[2:])
	case "mcp":
		err = botMCP(os.Args[2:])
	case "agy-mcp":
		err = agyMCP(os.Args[2:])
	case "version":
		fmt.Println(version.Version)
	default:
		fmt.Fprintf(os.Stderr, "botd: unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "botd:", err)
		os.Exit(1)
	}
}

func pair(args []string) error {
	fs := flag.NewFlagSet("pair", flag.ContinueOnError)
	name := fs.String("name", defaultComputerName(), "computer name shown in the web app")
	// Accept flags before or after the positional arguments.
	var positional []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return err
		}
		args = fs.Args()
		if len(args) > 0 {
			positional = append(positional, args[0])
			args = args[1:]
		}
	}
	if len(positional) != 2 {
		return errors.New("usage: botd pair <server-url> <code> [--name NAME]")
	}
	server := strings.TrimRight(positional[0], "/")
	body, _ := json.Marshal(map[string]string{"code": positional[1], "name": *name})
	client := &http.Client{Timeout: 15 * time.Second}
	res, err := client.Post(server+"/api/daemon/pair", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var out struct {
		ComputerID string `json:"computer_id"`
		Token      string `json:"token"`
		Error      struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != http.StatusCreated {
		if out.Error.Message != "" {
			return errors.New(out.Error.Message)
		}
		return fmt.Errorf("pairing failed: %s", res.Status)
	}
	home, err := config.Home()
	if err != nil {
		return err
	}
	if err := config.SavePairing(home, config.Pairing{ServerURL: server, ComputerID: out.ComputerID, Token: out.Token}); err != nil {
		return err
	}
	fmt.Printf("Paired as %q (%s). Start it with: botd run\n", *name, out.ComputerID)
	return nil
}

// defaultComputerName prefers the macOS computer name ("Ana's Mac mini") over
// the network host name, which is often a DHCP or cloud-assigned label.
func defaultComputerName() string {
	if out, err := exec.Command("scutil", "--get", "ComputerName").Output(); err == nil {
		if n := strings.TrimSpace(string(out)); n != "" {
			return n
		}
	}
	host, _ := os.Hostname()
	return strings.TrimSuffix(host, ".local")
}

func install() error {
	home, err := config.Home()
	if err != nil {
		return err
	}
	if home, err = filepath.Abs(home); err != nil {
		return err
	}
	if _, err := config.LoadPairing(home); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	if strings.Contains(exe, "go-build") {
		return errors.New("botd is running from `go run`; build it first (make build) and run bin/botd install")
	}
	logDir, err := launchd.LogDir()
	if err != nil {
		return err
	}
	if err := launchd.Install(launchd.Job{Executable: exe, Home: home, Path: config.ShellPath(), LogDir: logDir}); err != nil {
		return err
	}
	fmt.Printf("botd now runs at login from %s.\nLogs: %s\n", exe, filepath.Join(logDir, "botd.log"))
	return nil
}

func status() error {
	home, err := config.Home()
	if err != nil {
		return err
	}
	p, err := config.LoadPairing(home)
	if err != nil {
		fmt.Println("Pairing: not paired")
	} else {
		fmt.Printf("Pairing: %s as %s\n", p.ServerURL, p.ComputerID)
	}
	if loaded, _ := launchd.Status(); loaded {
		fmt.Println("launchd: installed and loaded")
	} else {
		fmt.Println("launchd: not installed")
	}
	return nil
}

func run() error {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	home, err := config.Home()
	if err != nil {
		return err
	}
	pairing, err := config.LoadPairing(home)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil || strings.Contains(exe, "go-build") {
		exe = "" // `go run` binaries vanish; run without the browser
	}
	d := &daemon.Daemon{
		Pairing:    pairing,
		Home:       home,
		Version:    version.Version,
		Providers:  []provider.Provider{provider.Agy{}, provider.Claude{}, provider.Codex{}, provider.OpenCode{}},
		Logger:     logger,
		Executable: exe,
	}
	logger.Info("botd.started", "version", version.Version, "home", home, "computer_id", pairing.ComputerID)
	return d.Run(ctx)
}

func mustHome() string {
	home, err := config.Home()
	if err != nil {
		fmt.Fprintln(os.Stderr, "botd:", err)
		os.Exit(1)
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		return home
	}
	return abs
}

// browserMCP is the stdio MCP server a provider CLI starts during a turn: a
// launcher for Chrome DevTools MCP attached to the agent Chrome.
// Codex and Claude pass the agent and room as flags; agy, whose MCP config is
// global, passes them in the environment it inherits from botd.
func browserMCP(args []string) error {
	fs := flag.NewFlagSet("browser-mcp", flag.ContinueOnError)
	agent := fs.String("agent", os.Getenv(browser.EnvAgent), "agent ID")
	dir := fs.String("dir", os.Getenv(browser.EnvDir), "room working directory")
	home := fs.String("home", "", "botd home (default: BOTD_HOME or ~/.bot)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *home == "" {
		*home = mustHome()
	}
	return browser.Launch(context.Background(), browser.Chrome{Home: *home}, *agent, *dir, version.Version, os.Stderr)
}

// botMCP is the bot MCP server a provider CLI starts during a turn. Codex,
// Claude and OpenCode pass the turn as a flag; agy, whose MCP config is
// global, passes it in the environment it inherits from botd.
func botMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	turn := fs.String("turn", os.Getenv(botmcp.EnvTurn), "turn ID")
	home := fs.String("home", os.Getenv(browser.EnvHome), "botd home (default: BOTD_HOME or ~/.bot)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *home == "" {
		*home = mustHome()
	}
	srv := &botmcp.Server{TurnID: *turn, Version: version.Version}
	if p, err := config.LoadPairing(*home); err == nil {
		srv.ServerURL, srv.Token = p.ServerURL, p.Token
	} else {
		srv.TurnID = "" // not paired: serve no tools
	}
	return srv.Serve(context.Background(), os.Stdin, os.Stdout)
}

// agyMCP registers botd's bot MCP server with agy.
func agyMCP(args []string) error {
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		return errors.New("usage: botd agy-mcp on|off")
	}
	if err := agyRegister(args[0] == "on", botmcp.ServerName, "mcp"); err != nil {
		return err
	}
	if args[0] == "on" {
		fmt.Println("agy agents now get the bot tools. Outside bot turns the server offers no tools.")
	}
	return nil
}

// agyRegister adds or removes one of botd's MCP servers in agy's global
// config.
func agyRegister(on bool, name, command string) error {
	agy, err := exec.LookPath("agy")
	if err != nil {
		return errors.New("agy is not installed on this computer")
	}
	var cmd *exec.Cmd
	if on {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if exe, err = filepath.EvalSymlinks(exe); err != nil {
			return err
		}
		cmd = exec.Command(agy, "mcp", "add", name, exe, command)
	} else {
		cmd = exec.Command(agy, "mcp", "remove", name)
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// agyBrowser registers botd's browser MCP server with agy, which only reads
// MCP servers from its global config.
func agyBrowser(args []string) error {
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		return errors.New("usage: botd agy-browser on|off")
	}
	agy, err := exec.LookPath("agy")
	if err != nil {
		return errors.New("agy is not installed on this computer")
	}
	var cmd *exec.Cmd
	if args[0] == "on" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if exe, err = filepath.EvalSymlinks(exe); err != nil {
			return err
		}
		cmd = exec.Command(agy, "mcp", "add", browser.ServerName, exe, "browser-mcp")
	} else {
		cmd = exec.Command(agy, "mcp", "remove", browser.ServerName)
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	if args[0] == "on" {
		fmt.Println("agy agents now get the browser. Outside bot turns the server offers no tools.")
	}
	return nil
}

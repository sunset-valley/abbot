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
  browser import-cookies <domain>...       copy sites' logins from your own Chrome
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
		if len(os.Args) > 2 && os.Args[2] == "import-cookies" {
			err = importCookies(os.Args[3:])
			break
		}
		err = browser.OpenWindow(context.Background(), browser.Chrome{Home: mustHome()})
		if err == nil {
			fmt.Println("Opened a window of the agent browser. Sign in to sites there; every agent on this computer shares those sessions.")
		}
	case "browser-mcp":
		err = browserMCP(os.Args[2:])
	case "mcp":
		err = botMCP(os.Args[2:])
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

// importCookies copies sites' logins from the owner's own Chrome into the
// agent browser, for sites that refuse to sign in inside it.
func importCookies(args []string) error {
	domains, err := browser.NormalizeDomains(args)
	if err != nil {
		return fmt.Errorf("%w\nusage: botd browser import-cookies <domain>...", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), browser.ImportTimeout)
	defer cancel()
	fmt.Println("Connecting to your Chrome. If it asks to allow remote debugging, click Allow.")
	n, err := browser.ImportCookies(ctx, browser.Chrome{Home: mustHome()}, domains)
	if err != nil {
		return err
	}
	fmt.Printf("Copied %d cookies for %s into the agent browser. Every agent on this computer now shares that login.\n", n, strings.Join(domains, ", "))
	return nil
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
		Providers:  []provider.Provider{provider.OpenCode{}, provider.Agy{Home: home}},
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
// launcher for Chrome DevTools MCP attached to the agent Chrome, told the
// agent and room by flags.
func browserMCP(args []string) error {
	fs := flag.NewFlagSet("browser-mcp", flag.ContinueOnError)
	agent := fs.String("agent", "", "agent ID")
	dir := fs.String("dir", "", "room working directory")
	home := fs.String("home", "", "botd home (default: BOTD_HOME or ~/.bot)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *home == "" {
		*home = mustHome()
	}
	return browser.Launch(context.Background(), browser.Chrome{Home: *home}, *agent, *dir, version.Version, os.Stderr)
}

// botMCP is the bot MCP server a provider CLI starts during a turn, told the
// turn by a flag.
func botMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	turn := fs.String("turn", "", "turn ID")
	home := fs.String("home", "", "botd home (default: BOTD_HOME or ~/.bot)")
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

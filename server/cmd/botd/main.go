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
	"strings"
	"syscall"
	"time"

	"github.com/sunset-valley/abbot/server/internal/botd/config"
	"github.com/sunset-valley/abbot/server/internal/botd/daemon"
	"github.com/sunset-valley/abbot/server/internal/botd/provider"
	"github.com/sunset-valley/abbot/server/internal/version"
)

const usage = `usage: botd <command>

commands:
  pair <server-url> <code> [--name NAME]   pair this computer with a server
  run                                      connect and run agent turns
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
	d := &daemon.Daemon{
		Pairing:   pairing,
		Home:      home,
		Version:   version.Version,
		Providers: []provider.Provider{provider.Agy{}},
		Logger:    logger,
	}
	logger.Info("botd.started", "version", version.Version, "home", home, "computer_id", pairing.ComputerID)
	return d.Run(ctx)
}

package computercli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/simplexai-labs/linger/apps/computer/local-daemon/internal/computerconfig"
	"github.com/simplexai-labs/linger/apps/computer/local-daemon/internal/linger/control"
	"github.com/simplexai-labs/linger/apps/computer/local-daemon/internal/platform/privatefs"
)

const (
	// daemonStartTimeout bounds initialization and control calls.
	daemonStartTimeout  = 30 * time.Second
	controlPollInterval = 50 * time.Millisecond
)

// daemonExecutable is the Go Daemon of this installation. Source development
// names its build with LINGER_GO_LOCAL_DAEMON_PATH.
func daemonExecutable(environment map[string]string) (string, error) {
	if explicit := strings.TrimSpace(environment["LINGER_GO_LOCAL_DAEMON_PATH"]); explicit != "" {
		if !filepath.IsAbs(explicit) {
			return "", errors.New("LINGER_GO_LOCAL_DAEMON_PATH must be absolute")
		}
		return explicit, nil
	}
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	daemon := filepath.Join(filepath.Dir(filepath.Dir(executable)), "daemon", "linger-computer-daemon")
	if _, err := os.Stat(daemon); err != nil {
		return "", errors.New("LINGER_GO_LOCAL_DAEMON_PATH is required for source development")
	}
	return daemon, nil
}

func loadFullConfig(configPath string, environment map[string]string) (computerconfig.Config, error) {
	config, err := computerconfig.Load(configPath, environment)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return config, &configError{message: err.Error()}
	}
	return config, err
}

// startDetachedDaemon starts the Daemon in its own session and waits until its
// control endpoint answers with this launch's nonce.
func startDetachedDaemon(ctx context.Context, configPath string, environment map[string]string, commandName string) (resultErr error) {
	config, err := loadFullConfig(configPath, environment)
	if err != nil {
		return err
	}
	if err := privatefs.EnsureDir(config.StateDirectory); err != nil {
		return err
	}
	rotateDaemonLog(config.StateDirectory)
	log, err := privatefs.OpenLog(filepath.Join(config.StateDirectory, "daemon.log"))
	if err != nil {
		return err
	}
	defer log.Close()
	daemon, err := daemonExecutable(environment)
	if err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	absoluteConfig, err := filepath.Abs(configPath)
	if err != nil {
		return err
	}
	encodedServiceCommand, err := json.Marshal([]string{executable, "--config", absoluteConfig})
	if err != nil {
		return err
	}
	launchNonce := uuid.NewString()
	child, err := startDetached(func() *exec.Cmd {
		command := exec.Command(daemon, "--config", configPath)
		command.Env = append(os.Environ(), "LINGER_DAEMON_LAUNCH_NONCE="+launchNonce, "LINGER_COMPUTER_SERVICE_COMMAND="+string(encodedServiceCommand))
		command.Stdout, command.Stderr = log, log
		return command
	})
	if err != nil {
		return err
	}
	// done closes before exited receives the code, so once the readiness wait
	// has seen the exit, termination never acts on the reaped child.
	exited := make(chan string, 1)
	done := make(chan struct{})
	go func() {
		err := child.Wait()
		close(done)
		var exit *exec.ExitError
		switch {
		case errors.As(err, &exit) && exit.ExitCode() >= 0:
			exited <- fmt.Sprint(exit.ExitCode())
		case errors.As(err, &exit):
			exited <- exit.String()
		case err != nil:
			exited <- "unknown"
		default:
			exited <- "0"
		}
	}()
	defer func() {
		if resultErr != nil {
			resultErr = errors.Join(resultErr, terminateSpawnedDaemon(child, done))
		}
	}()
	return waitUntilReachableOrExit(ctx, newDaemonClient(config.StateDirectory), launchNonce, exited, daemonStartTimeout, commandName)
}

// rotateDaemonLog keeps the previous run's log as daemon.log.1. A running
// Daemon still writes to the file it started with, so the log stays while its
// lease marker exists. A log another process holds open is appended to.
func rotateDaemonLog(stateDirectory string) {
	if _, err := os.Lstat(filepath.Join(stateDirectory, "daemon.lock")); !errors.Is(err, os.ErrNotExist) {
		return
	}
	logPath := filepath.Join(stateDirectory, "daemon.log")
	_ = os.Rename(logPath, logPath+".1")
}

var errExistingDaemon = errors.New("Computer daemon is already running")

func waitUntilReachableOrExit(ctx context.Context, client controlClient, launchNonce string, exited <-chan string, timeout time.Duration, commandName string) error {
	deadline := time.Now().Add(timeout)
	for {
		select {
		case code := <-exited:
			return newError(categoryDaemonLifecycle, "Computer daemon exited before becoming ready ("+code+")")
		default:
		}
		status, err := client.Status(ctx)
		if err == nil {
			if nonce, _ := status.string("launch_nonce"); nonce != launchNonce {
				return errExistingDaemon
			}
			return nil
		}
		if !time.Now().Before(deadline) {
			return wrapError(categoryDaemonLifecycle, "Computer daemon did not become ready; inspect "+commandName+" daemon logs", err)
		}
		if err := sleep(ctx, controlPollInterval); err != nil {
			return err
		}
	}
}

func sleep(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// waitUntilDaemonStops waits until the control endpoint closes and the Daemon
// process has exited.
func waitUntilDaemonStops(ctx context.Context, client controlClient, pid int) error {
	deadline := time.Now().Add(10 * time.Second)
	controlStopped := false
	for {
		if !controlStopped {
			if _, err := client.Status(ctx); err != nil {
				controlStopped = true
			}
		}
		if controlStopped && !processExists(pid) {
			return nil
		}
		if !time.Now().Before(deadline) {
			return newError(categoryDaemonLifecycle, "Computer daemon did not stop")
		}
		if err := sleep(ctx, controlPollInterval); err != nil {
			return err
		}
	}
}

// stopUnreachableDaemon stops the recorded Daemon generation when its control
// endpoint no longer answers.
func stopUnreachableDaemon(ctx context.Context, configPath string, environment map[string]string) (bool, error) {
	config, err := loadFullConfig(configPath, environment)
	if err != nil {
		return false, err
	}
	return control.StopOwner(ctx, config.StateDirectory)
}

// confirmDaemonStopped proves from the private state alone that no Daemon owns
// this Computer.
func confirmDaemonStopped(ctx context.Context, configPath string) (bool, error) {
	stateDirectory, err := loadStateDirectory(configPath)
	if err != nil {
		return false, err
	}
	if err := privatefs.CheckPath(stateDirectory, "directory", false); err != nil {
		return false, errors.New("Computer state directory is unsafe")
	}
	return control.OwnerStopped(ctx, stateDirectory)
}

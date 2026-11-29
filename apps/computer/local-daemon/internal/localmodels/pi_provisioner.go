package localmodels

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"time"
)

const (
	defaultPiProvisionTimeout       = 24 * time.Minute
	defaultPiProvisionRetryInterval = 30 * time.Second
	maxPiProvisionRetryInterval     = 5 * time.Minute
)

// PiProvisionerOptions configures a PiProvisioner.
type PiProvisionerOptions struct {
	Tool        *Tool
	Environment map[string]string
	// NodePath is an optional local Node executable passed via --node to
	// harness plan, so the harness needs no Node download of its own.
	NodePath string
	// Wanted reports whether this Computer's Agents need Pi now. Pi is
	// provisioned only while it holds, so a Computer that never runs Pi
	// downloads nothing.
	Wanted func() bool
	// Changed is told when the managed Pi executable appears or provisioning
	// first fails, so Runtime discovery runs again.
	Changed       func()
	Timeout       time.Duration
	RetryInterval time.Duration
}

// PiProvisioner installs the pinned Pi runtime through the localmodels harness
// on a Computer whose Runtime discovery found no Pi while its model source runs
// Agents on Pi. It retries a failed install with exponential backoff.
type PiProvisioner struct {
	tool          *Tool
	environment   map[string]string
	nodePath      string
	wanted        func() bool
	changed       func()
	timeout       time.Duration
	retryInterval time.Duration
	ctx           context.Context
	stop          context.CancelFunc
	wg            sync.WaitGroup

	mu               sync.Mutex
	closed           bool
	harnessDirectory string
	executable       string
	ensuring         bool
	failures         int
	retryTimer       *time.Timer
}

// NewPiProvisioner returns an idle provisioner; SetHarnessDirectory starts it.
func NewPiProvisioner(options PiProvisionerOptions) *PiProvisioner {
	ctx, stop := context.WithCancel(context.Background())
	provisioner := &PiProvisioner{
		tool: options.Tool, environment: maps.Clone(options.Environment), nodePath: options.NodePath,
		wanted: options.Wanted, changed: options.Changed,
		timeout: options.Timeout, retryInterval: options.RetryInterval,
		ctx: ctx, stop: stop,
	}
	if provisioner.wanted == nil {
		provisioner.wanted = func() bool { return true }
	}
	if provisioner.changed == nil {
		provisioner.changed = func() {}
	}
	if provisioner.timeout <= 0 {
		provisioner.timeout = defaultPiProvisionTimeout
	}
	if provisioner.retryInterval <= 0 {
		provisioner.retryInterval = defaultPiProvisionRetryInterval
	}
	return provisioner
}

// Executable returns the managed Pi executable provisioned so far, or an empty
// string when none has been resolved.
func (p *PiProvisioner) Executable() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.executable
}

// Failed reports whether automatic Pi setup has failed and not yet recovered
// while Pi is still wanted, so Runtime diagnostics can surface an error instead
// of leaving Pi in not_installed indefinitely. A Computer whose model source
// moved off Pi reports no failure.
func (p *PiProvisioner) Failed() bool {
	p.mu.Lock()
	failed := p.executable == "" && !p.ensuring && p.failures > 0
	p.mu.Unlock()
	// Wanted reads the model-source file; keep it outside the lock.
	return failed && p.wanted()
}

// SetHarnessDirectory names the harness directory Pi is installed under; an
// empty one means discovery already found Pi or Pi is disabled. A non-empty
// directory schedules provisioning when Wanted holds.
func (p *PiProvisioner) SetHarnessDirectory(dir string) {
	p.mu.Lock()
	p.harnessDirectory = dir
	p.mu.Unlock()
	p.schedule()
}

// Close stops provisioning and waits for a running install to return.
func (p *PiProvisioner) Close() {
	p.mu.Lock()
	p.closed = true
	if p.retryTimer != nil {
		p.retryTimer.Stop()
	}
	p.mu.Unlock()
	p.stop()
	p.wg.Wait()
}

func (p *PiProvisioner) schedule() {
	if p.tool == nil || !p.tool.installed() {
		return
	}
	p.mu.Lock()
	harnessDir := p.harnessDirectory
	if harnessDir == "" || p.closed || p.executable != "" || p.ensuring || p.retryTimer != nil {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	// Wanted reads the model-source file; keep it outside the lock.
	if !p.wanted() {
		return
	}
	p.mu.Lock()
	if p.closed || p.executable != "" || p.ensuring || p.retryTimer != nil || p.harnessDirectory != harnessDir {
		p.mu.Unlock()
		return
	}
	p.ensuring = true
	p.wg.Add(1)
	p.mu.Unlock()

	go func() {
		defer p.wg.Done()
		ctx, cancel := context.WithTimeout(p.ctx, p.timeout)
		executable, err := p.tool.EnsurePi(ctx, p.environment, harnessDir, p.nodePath)
		cancel()

		p.mu.Lock()
		p.ensuring = false
		if p.closed {
			p.mu.Unlock()
			return
		}
		if err == nil && executable != "" {
			p.executable = executable
			p.failures = 0
			p.mu.Unlock()
			slog.Info("pi_provisioner.ready", "executable", executable)
			p.changed()
			return
		}
		p.failures++
		firstFailure := p.failures == 1
		backoff := min(p.retryInterval<<min(p.failures-1, 4), maxPiProvisionRetryInterval)
		p.retryTimer = time.AfterFunc(backoff, func() {
			p.mu.Lock()
			p.retryTimer = nil
			p.mu.Unlock()
			p.schedule()
		})
		p.mu.Unlock()
		if err != nil {
			slog.Warn("pi_provisioner.install_failed", "error", err, "retry_in", backoff)
		}
		if firstFailure {
			p.changed()
		}
	}()
}

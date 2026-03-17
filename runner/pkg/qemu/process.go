package qemu

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"sync"
)

// Process represents a running QEMU VM process.
type Process struct {
	cmd       *exec.Cmd
	AgentPort int
	VNCPort   int
	NoVNCPort int
	cancel    context.CancelFunc
	mu        sync.Mutex
	stopped   bool
}

// StartProcess launches a QEMU VM and returns a handle to manage it.
func StartProcess(ctx context.Context, cfg VMConfig) (*Process, error) {
	vmCtx, cancel := context.WithCancel(context.Background())

	binary := QEMUBinary()
	args := BuildArgs(cfg)

	cmd := exec.CommandContext(vmCtx, binary, args...)

	slog.Info("starting QEMU", "binary", binary, "name", cfg.Name, "agent_port", cfg.AgentPort)

	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("failed to start QEMU: %w", err)
	}

	proc := &Process{
		cmd:       cmd,
		AgentPort: cfg.AgentPort,
		VNCPort:   cfg.VNCPort,
		NoVNCPort: cfg.NoVNCPort,
		cancel:    cancel,
	}

	// Monitor process in background
	go func() {
		err := cmd.Wait()
		if err != nil {
			slog.Warn("QEMU process exited", "name", cfg.Name, "error", err)
		} else {
			slog.Info("QEMU process exited normally", "name", cfg.Name)
		}
	}()

	return proc, nil
}

// Stop terminates the QEMU process.
func (p *Process) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.stopped {
		return
	}
	p.stopped = true
	p.cancel()

	if p.cmd.Process != nil {
		p.cmd.Process.Kill()
	}
}

// IsRunning checks if the QEMU process is still running.
func (p *Process) IsRunning() bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.stopped {
		return false
	}
	if p.cmd.ProcessState != nil {
		return false
	}
	return true
}

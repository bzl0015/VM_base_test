// Package qemu provides cross-platform QEMU command construction and VM lifecycle management.
package qemu

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
)

// Accelerator returns the best available hardware accelerator for the current platform.
func Accelerator() string {
	switch runtime.GOOS {
	case "linux":
		return "kvm"
	case "darwin":
		return "hvf"
	case "windows":
		return "whpx"
	default:
		return "tcg" // software emulation fallback
	}
}

// VMConfig defines parameters for launching a QEMU VM.
type VMConfig struct {
	Name         string
	ImagePath    string
	MemoryMB     int
	CPUs         int
	AgentPort    int    // Host port mapped to VM agent port (9090)
	SSHPort      int    // Host port mapped to VM SSH port (22), optional
	VNCPort      int    // Host port for VNC access (maps to VM display via websockify/noVNC)
	NoVNCPort    int    // Host port for noVNC web access
	Accelerator  string // Override auto-detected accelerator
	ExtraArgs    []string
}

// BuildArgs constructs the QEMU command-line arguments for launching a VM.
func BuildArgs(cfg VMConfig) []string {
	accel := cfg.Accelerator
	if accel == "" {
		accel = Accelerator()
	}

	mem := cfg.MemoryMB
	if mem == 0 {
		mem = 2048
	}
	cpus := cfg.CPUs
	if cpus == 0 {
		cpus = 2
	}

	args := []string{
		"-name", cfg.Name,
		"-machine", fmt.Sprintf("accel=%s", accel),
		"-m", fmt.Sprintf("%d", mem),
		"-smp", fmt.Sprintf("%d", cpus),
		"-drive", fmt.Sprintf("file=%s,format=qcow2,if=virtio", cfg.ImagePath),
	}

	// VNC display: QEMU exposes VNC on 5900+display_number
	// We use "-vnc :N" where N is derived from VNCPort
	if cfg.VNCPort > 0 {
		displayNum := cfg.VNCPort - 5900
		if displayNum < 0 {
			displayNum = 0
		}
		args = append(args, "-vnc", fmt.Sprintf(":%d", displayNum))
		// Enable a virtual GPU for display
		args = append(args, "-device", "virtio-gpu-pci")
	} else {
		args = append(args, "-nographic")
	}

	// Port forwarding for agent + SSH + noVNC websockify
	netdev := fmt.Sprintf("user,id=net0,hostfwd=tcp::%d-:9090", cfg.AgentPort)
	if cfg.SSHPort > 0 {
		netdev += fmt.Sprintf(",hostfwd=tcp::%d-:22", cfg.SSHPort)
	}
	if cfg.NoVNCPort > 0 {
		netdev += fmt.Sprintf(",hostfwd=tcp::%d-:6080", cfg.NoVNCPort)
	}
	args = append(args, "-netdev", netdev, "-device", "virtio-net-pci,netdev=net0")

	args = append(args, cfg.ExtraArgs...)
	return args
}

// QEMUBinary returns the appropriate QEMU binary name for the host architecture.
func QEMUBinary() string {
	switch runtime.GOARCH {
	case "arm64":
		return "qemu-system-aarch64"
	default:
		return "qemu-system-x86_64"
	}
}

// Start launches a QEMU VM with the given configuration.
func Start(ctx context.Context, cfg VMConfig) (*exec.Cmd, error) {
	binary := QEMUBinary()
	args := BuildArgs(cfg)

	cmd := exec.CommandContext(ctx, binary, args...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start QEMU: %w", err)
	}
	return cmd, nil
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/bzl0015/VM_base_test/runner/pkg/protocol"
)

type jobEntry struct {
	JobID      string
	State      string
	ExitCode   *int
	Stdout     []byte
	Stderr     []byte
	Cancel     context.CancelFunc
	StartedAt  time.Time
	FinishedAt *time.Time
}

type agent struct {
	mu         sync.RWMutex
	instanceID string
	jobs       map[string]*jobEntry
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	instanceID := os.Getenv("INSTANCE_ID")
	if instanceID == "" {
		instanceID = "unknown"
	}

	a := &agent{
		instanceID: instanceID,
		jobs:       make(map[string]*jobEntry),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /heartbeat", a.handleHeartbeat)
	mux.HandleFunc("POST /execute", a.handleExecute)
	mux.HandleFunc("GET /jobs/{id}", a.handleJobStatus)
	mux.HandleFunc("POST /jobs/{id}/cancel", a.handleJobCancel)
	mux.HandleFunc("POST /workspace/cleanup", a.handleCleanup)

	addr := envOrDefault("AGENT_ADDR", ":9090")
	srv := &http.Server{Addr: addr, Handler: mux}

	go func() {
		slog.Info("vm-agent starting", "addr", addr, "instance_id", instanceID)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("agent server failed", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	slog.Info("shutting down vm-agent")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	srv.Shutdown(shutdownCtx)
}

func (a *agent) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	activeCount := 0
	for _, j := range a.jobs {
		if j.State == "running" {
			activeCount++
		}
	}
	a.mu.RUnlock()

	resp := protocol.HeartbeatResponse{OK: true}
	writeJSON(w, http.StatusOK, resp)
}

func (a *agent) handleExecute(w http.ResponseWriter, r *http.Request) {
	var req protocol.ExecuteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}

	a.mu.Lock()
	if _, exists := a.jobs[req.JobID]; exists {
		a.mu.Unlock()
		writeJSON(w, http.StatusConflict, protocol.ExecuteResponse{
			JobID: req.JobID, Accepted: false, Message: "job already exists",
		})
		return
	}

	jobCtx, jobCancel := context.WithTimeout(context.Background(), time.Duration(req.TimeoutSec)*time.Second)
	entry := &jobEntry{
		JobID:     req.JobID,
		State:     "running",
		Cancel:    jobCancel,
		StartedAt: time.Now(),
	}
	a.jobs[req.JobID] = entry
	a.mu.Unlock()

	writeJSON(w, http.StatusAccepted, protocol.ExecuteResponse{
		JobID: req.JobID, Accepted: true,
	})

	go a.runJob(jobCtx, entry, &req)
}

func (a *agent) runJob(ctx context.Context, entry *jobEntry, req *protocol.ExecuteRequest) {
	defer entry.Cancel()

	// Run setup if provided
	if req.Setup != nil && *req.Setup != "" {
		exitCode, stdout, stderr, err := a.execCommand(ctx, *req.Setup, req.Env)
		if err != nil || (exitCode != nil && *exitCode != 0) {
			a.mu.Lock()
			entry.State = "failed"
			entry.ExitCode = exitCode
			entry.Stdout = stdout
			entry.Stderr = stderr
			now := time.Now()
			entry.FinishedAt = &now
			a.mu.Unlock()
			return
		}
	}

	// Run entrypoint
	exitCode, stdout, stderr, _ := a.execCommand(ctx, req.Entrypoint, req.Env)

	a.mu.Lock()
	entry.Stdout = stdout
	entry.Stderr = stderr
	entry.ExitCode = exitCode
	now := time.Now()
	entry.FinishedAt = &now
	if ctx.Err() == context.DeadlineExceeded {
		entry.State = "timed_out"
	} else if ctx.Err() == context.Canceled {
		entry.State = "cancelled"
	} else if exitCode != nil && *exitCode == 0 {
		entry.State = "succeeded"
	} else {
		entry.State = "failed"
	}
	a.mu.Unlock()
}

func (a *agent) execCommand(ctx context.Context, command string, env map[string]string) (*int, []byte, []byte, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	for k, v := range env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
	}
	// Inherit base environment
	cmd.Env = append(os.Environ(), cmd.Env...)

	stdout, err := cmd.Output()
	var stderr []byte
	if exitErr, ok := err.(*exec.ExitError); ok {
		stderr = exitErr.Stderr
		code := exitErr.ExitCode()
		return &code, stdout, stderr, err
	}
	if err != nil {
		return nil, stdout, stderr, err
	}
	code := 0
	return &code, stdout, stderr, nil
}

func (a *agent) handleJobStatus(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("id")

	a.mu.RLock()
	entry, ok := a.jobs[jobID]
	a.mu.RUnlock()

	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "job not found"})
		return
	}

	a.mu.RLock()
	resp := protocol.JobStatusResponse{
		JobID:    entry.JobID,
		State:    entry.State,
		ExitCode: entry.ExitCode,
	}
	if len(entry.Stdout) > 0 {
		tail := entry.Stdout
		if len(tail) > 4096 {
			tail = tail[len(tail)-4096:]
		}
		resp.StdoutTail = string(tail)
	}
	if len(entry.Stderr) > 0 {
		tail := entry.Stderr
		if len(tail) > 4096 {
			tail = tail[len(tail)-4096:]
		}
		resp.StderrTail = string(tail)
	}
	a.mu.RUnlock()

	writeJSON(w, http.StatusOK, resp)
}

func (a *agent) handleJobCancel(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("id")

	a.mu.RLock()
	entry, ok := a.jobs[jobID]
	a.mu.RUnlock()

	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "job not found"})
		return
	}

	entry.Cancel()
	writeJSON(w, http.StatusOK, protocol.CancelResponse{
		JobID: jobID, Cancelled: true,
	})
}

func (a *agent) handleCleanup(w http.ResponseWriter, r *http.Request) {
	var req protocol.CleanupRequest
	json.NewDecoder(r.Body).Decode(&req)

	// Cancel all running jobs
	a.mu.Lock()
	for _, entry := range a.jobs {
		if entry.State == "running" {
			entry.Cancel()
		}
	}
	a.jobs = make(map[string]*jobEntry)
	a.mu.Unlock()

	writeJSON(w, http.StatusOK, protocol.CleanupResponse{OK: true})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func envOrDefault(key, defaultVal string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultVal
}

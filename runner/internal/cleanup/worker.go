package cleanup

import (
	"context"
	"log/slog"
	"time"

	"github.com/bzl0015/VM_base_test/runner/internal/dispatch"
	"github.com/bzl0015/VM_base_test/runner/internal/job"
	"github.com/bzl0015/VM_base_test/runner/internal/lease"
	"github.com/bzl0015/VM_base_test/runner/internal/models"
	"github.com/bzl0015/VM_base_test/runner/internal/resource"
	"github.com/bzl0015/VM_base_test/runner/pkg/protocol"
)

// Worker runs periodic cleanup tasks.
type Worker struct {
	resourceMgr *resource.Manager
	leaseMgr    *lease.Manager
	jobMgr      *job.Manager
	dispatcher  *dispatch.Client

	leaseCheckInterval     time.Duration
	jobTimeoutInterval     time.Duration
	heartbeatCheckInterval time.Duration
	heartbeatThreshold     time.Duration
}

// Config contains configuration for the cleanup worker.
type Config struct {
	LeaseCheckInterval     time.Duration
	JobTimeoutInterval     time.Duration
	HeartbeatCheckInterval time.Duration
	HeartbeatThreshold     time.Duration
}

func DefaultConfig() Config {
	return Config{
		LeaseCheckInterval:     30 * time.Second,
		JobTimeoutInterval:     15 * time.Second,
		HeartbeatCheckInterval: 30 * time.Second,
		HeartbeatThreshold:     2 * time.Minute,
	}
}

func NewWorker(resourceMgr *resource.Manager, leaseMgr *lease.Manager, jobMgr *job.Manager, dispatcher *dispatch.Client, cfg Config) *Worker {
	return &Worker{
		resourceMgr:            resourceMgr,
		leaseMgr:               leaseMgr,
		jobMgr:                 jobMgr,
		dispatcher:             dispatcher,
		leaseCheckInterval:     cfg.LeaseCheckInterval,
		jobTimeoutInterval:     cfg.JobTimeoutInterval,
		heartbeatCheckInterval: cfg.HeartbeatCheckInterval,
		heartbeatThreshold:     cfg.HeartbeatThreshold,
	}
}

// Run starts all cleanup loops. Blocks until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	slog.Info("cleanup worker started")

	go w.runLoop(ctx, "lease-expiry", w.leaseCheckInterval, w.expireLeases)
	go w.runLoop(ctx, "job-timeout", w.jobTimeoutInterval, w.timeoutJobs)
	go w.runLoop(ctx, "heartbeat-check", w.heartbeatCheckInterval, w.checkHeartbeats)

	<-ctx.Done()
	slog.Info("cleanup worker stopped")
}

func (w *Worker) runLoop(ctx context.Context, name string, interval time.Duration, fn func(context.Context)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			fn(ctx)
		}
	}
}

// expireLeases finds and expires leases past their TTL.
func (w *Worker) expireLeases(ctx context.Context) {
	expired, err := w.leaseMgr.FindExpired(ctx)
	if err != nil {
		slog.Error("failed to find expired leases", "error", err)
		return
	}

	for _, l := range expired {
		slog.Info("expiring lease", "lease_id", l.LeaseID, "instance_id", l.InstanceID)

		// Try to cleanup the agent workspace
		agentAddr, err := w.resourceMgr.GetAgentAddr(ctx, l.InstanceID)
		if err == nil {
			w.dispatcher.Cleanup(ctx, agentAddr, &protocol.CleanupRequest{KillAll: true})
		}

		if err := w.leaseMgr.ExpireLease(ctx, l.LeaseID); err != nil {
			slog.Error("failed to expire lease", "lease_id", l.LeaseID, "error", err)
		}
	}
}

// timeoutJobs finds and cancels jobs that exceeded their timeout.
func (w *Worker) timeoutJobs(ctx context.Context) {
	timedOut, err := w.jobMgr.FindTimedOut(ctx)
	if err != nil {
		slog.Error("failed to find timed out jobs", "error", err)
		return
	}

	for _, j := range timedOut {
		slog.Info("timing out job", "job_id", j.JobID, "instance_id", j.InstanceID)

		agentAddr, err := w.resourceMgr.GetAgentAddr(ctx, j.InstanceID)
		if err == nil {
			w.dispatcher.CancelJob(ctx, agentAddr, j.JobID)
		}

		if err := w.jobMgr.Cancel(ctx, j.JobID); err != nil {
			slog.Error("failed to timeout job", "job_id", j.JobID, "error", err)
		}
	}
}

// checkHeartbeats detects instances with stale heartbeats and marks them broken.
func (w *Worker) checkHeartbeats(ctx context.Context) {
	stale, err := w.resourceMgr.FindStaleInstances(ctx, w.heartbeatThreshold)
	if err != nil {
		slog.Error("failed to find stale instances", "error", err)
		return
	}

	for _, inst := range stale {
		slog.Warn("instance heartbeat stale, marking broken",
			"instance_id", inst.InstanceID,
			"last_heartbeat", inst.LastHeartbeatAt,
		)

		if err := w.resourceMgr.TransitionState(ctx, inst.InstanceID, models.InstanceBroken); err != nil {
			slog.Error("failed to mark instance broken", "instance_id", inst.InstanceID, "error", err)
		}
	}
}

package job

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/bzl0015/VM_base_test/runner/internal/dispatch"
	"github.com/bzl0015/VM_base_test/runner/internal/models"
	"github.com/bzl0015/VM_base_test/runner/internal/resource"
	"github.com/bzl0015/VM_base_test/runner/pkg/protocol"
)

// Manager handles job lifecycle operations.
type Manager struct {
	db          *sql.DB
	resourceMgr *resource.Manager
	dispatcher  *dispatch.Client
}

func NewManager(db *sql.DB, resourceMgr *resource.Manager, dispatcher *dispatch.Client) *Manager {
	return &Manager{
		db:          db,
		resourceMgr: resourceMgr,
		dispatcher:  dispatcher,
	}
}

// CreateRequest contains parameters for creating a new job.
type CreateRequest struct {
	LeaseID    string
	Setup      *string
	Entrypoint string
	TimeoutSec int
	Env        map[string]string
}

// Create creates a new job under a lease and dispatches it to the agent.
func (m *Manager) Create(ctx context.Context, req CreateRequest) (*models.Job, error) {
	// Validate lease exists and is active
	var instanceID, leaseState string
	err := m.db.QueryRowContext(ctx,
		`SELECT instance_id, state FROM leases WHERE lease_id = $1`,
		req.LeaseID,
	).Scan(&instanceID, &leaseState)
	if err != nil {
		return nil, fmt.Errorf("lease not found: %w", err)
	}
	if leaseState != string(models.LeaseActive) {
		return nil, fmt.Errorf("lease is not active (state: %s)", leaseState)
	}

	jobID := generateID("job")
	now := time.Now()
	timeoutSec := req.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = 300
	}
	envJSON, _ := json.Marshal(req.Env)

	// Insert job record
	_, err = m.db.ExecContext(ctx,
		`INSERT INTO jobs (job_id, lease_id, instance_id, state, setup, entrypoint, timeout_sec, env, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		jobID, req.LeaseID, instanceID, string(models.JobCreated), req.Setup, req.Entrypoint, timeoutSec, envJSON, now,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create job: %w", err)
	}

	job := &models.Job{
		JobID:      jobID,
		LeaseID:    req.LeaseID,
		InstanceID: instanceID,
		State:      models.JobCreated,
		Setup:      req.Setup,
		Entrypoint: req.Entrypoint,
		TimeoutSec: timeoutSec,
		Env:        req.Env,
		CreatedAt:  now,
	}

	// Dispatch to agent asynchronously
	go m.dispatchJob(job)

	slog.Info("job created", "job_id", jobID, "lease_id", req.LeaseID, "instance_id", instanceID)
	return job, nil
}

func (m *Manager) dispatchJob(job *models.Job) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Transition to dispatching
	m.transitionState(ctx, job.JobID, models.JobDispatching)

	agentAddr, err := m.resourceMgr.GetAgentAddr(ctx, job.InstanceID)
	if err != nil {
		slog.Error("failed to get agent address", "job_id", job.JobID, "error", err)
		m.transitionState(ctx, job.JobID, models.JobFailed)
		return
	}

	execReq := &protocol.ExecuteRequest{
		JobID:      job.JobID,
		Setup:      job.Setup,
		Entrypoint: job.Entrypoint,
		TimeoutSec: job.TimeoutSec,
		Env:        job.Env,
	}

	resp, err := m.dispatcher.Execute(ctx, agentAddr, execReq)
	if err != nil {
		slog.Error("failed to dispatch job", "job_id", job.JobID, "error", err)
		m.transitionState(ctx, job.JobID, models.JobFailed)
		return
	}

	if !resp.Accepted {
		slog.Warn("job rejected by agent", "job_id", job.JobID, "message", resp.Message)
		m.transitionState(ctx, job.JobID, models.JobRejected)
		return
	}

	// Transition to running
	now := time.Now()
	m.db.ExecContext(ctx,
		`UPDATE jobs SET state = $1, started_at = $2 WHERE job_id = $3`,
		string(models.JobRunning), now, job.JobID,
	)

	slog.Info("job dispatched", "job_id", job.JobID, "instance_id", job.InstanceID)
}

// Get retrieves a job by ID, syncing state from agent if running.
func (m *Manager) Get(ctx context.Context, jobID string) (*models.Job, error) {
	job, err := m.getFromDB(ctx, jobID)
	if err != nil {
		return nil, err
	}

	// If job is running, poll agent for latest state
	if job.State == models.JobRunning || job.State == models.JobDispatching {
		m.syncJobState(ctx, job)
	}

	return job, nil
}

func (m *Manager) syncJobState(ctx context.Context, job *models.Job) {
	agentAddr, err := m.resourceMgr.GetAgentAddr(ctx, job.InstanceID)
	if err != nil {
		return
	}

	status, err := m.dispatcher.GetJobStatus(ctx, agentAddr, job.JobID)
	if err != nil {
		return
	}

	// Map agent state to job state
	var newState models.JobState
	switch status.State {
	case "running":
		newState = models.JobRunning
	case "succeeded":
		newState = models.JobSucceeded
	case "failed":
		newState = models.JobFailed
	case "cancelled":
		newState = models.JobCancelled
	case "timed_out":
		newState = models.JobTimedOut
	default:
		return
	}

	if newState != job.State {
		now := time.Now()
		updates := `UPDATE jobs SET state = $1`
		args := []any{string(newState)}
		argIdx := 2

		if newState.IsTerminal() {
			updates += fmt.Sprintf(`, finished_at = $%d`, argIdx)
			args = append(args, now)
			argIdx++
		}
		if status.ExitCode != nil {
			updates += fmt.Sprintf(`, exit_code = $%d`, argIdx)
			args = append(args, *status.ExitCode)
			argIdx++
		}

		updates += fmt.Sprintf(` WHERE job_id = $%d`, argIdx)
		args = append(args, job.JobID)

		m.db.ExecContext(ctx, updates, args...)

		job.State = newState
		job.ExitCode = status.ExitCode
		if newState.IsTerminal() {
			job.FinishedAt = &now
		}
	}
}

// Cancel sends a cancellation request.
func (m *Manager) Cancel(ctx context.Context, jobID string) error {
	job, err := m.getFromDB(ctx, jobID)
	if err != nil {
		return err
	}

	if job.IsTerminal() {
		return fmt.Errorf("job is already in terminal state: %s", job.State)
	}

	agentAddr, err := m.resourceMgr.GetAgentAddr(ctx, job.InstanceID)
	if err != nil {
		return err
	}

	_, err = m.dispatcher.CancelJob(ctx, agentAddr, jobID)
	if err != nil {
		return fmt.Errorf("failed to cancel job on agent: %w", err)
	}

	m.transitionState(ctx, jobID, models.JobCancelled)
	slog.Info("job cancelled", "job_id", jobID)
	return nil
}

// FindTimedOut returns running jobs that have exceeded their timeout.
func (m *Manager) FindTimedOut(ctx context.Context) ([]models.Job, error) {
	rows, err := m.db.QueryContext(ctx,
		`SELECT job_id, lease_id, instance_id, state, setup, entrypoint, timeout_sec, env, created_at, started_at, finished_at, exit_code
		 FROM jobs
		 WHERE state = 'running'
		   AND started_at IS NOT NULL
		   AND started_at + (timeout_sec || ' seconds')::interval < NOW()`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var jobs []models.Job
	for rows.Next() {
		j, err := scanJobFromRows(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, *j)
	}
	return jobs, rows.Err()
}

func (m *Manager) transitionState(ctx context.Context, jobID string, state models.JobState) {
	now := time.Now()
	if state.IsTerminal() {
		m.db.ExecContext(ctx,
			`UPDATE jobs SET state = $1, finished_at = $2 WHERE job_id = $3`,
			string(state), now, jobID,
		)
	} else {
		m.db.ExecContext(ctx,
			`UPDATE jobs SET state = $1 WHERE job_id = $2`,
			string(state), jobID,
		)
	}
}

func (m *Manager) getFromDB(ctx context.Context, jobID string) (*models.Job, error) {
	row := m.db.QueryRowContext(ctx,
		`SELECT job_id, lease_id, instance_id, state, setup, entrypoint, timeout_sec, env, created_at, started_at, finished_at, exit_code
		 FROM jobs WHERE job_id = $1`,
		jobID,
	)
	return scanJob(row)
}

func scanJob(row *sql.Row) (*models.Job, error) {
	var j models.Job
	var state string
	var setup sql.NullString
	var envJSON []byte
	var startedAt, finishedAt sql.NullTime
	var exitCode sql.NullInt32

	err := row.Scan(&j.JobID, &j.LeaseID, &j.InstanceID, &state, &setup,
		&j.Entrypoint, &j.TimeoutSec, &envJSON, &j.CreatedAt,
		&startedAt, &finishedAt, &exitCode,
	)
	if err != nil {
		return nil, err
	}

	j.State = models.JobState(state)
	if setup.Valid {
		j.Setup = &setup.String
	}
	if startedAt.Valid {
		j.StartedAt = &startedAt.Time
	}
	if finishedAt.Valid {
		j.FinishedAt = &finishedAt.Time
	}
	if exitCode.Valid {
		code := int(exitCode.Int32)
		j.ExitCode = &code
	}
	json.Unmarshal(envJSON, &j.Env)
	return &j, nil
}

func scanJobFromRows(rows *sql.Rows) (*models.Job, error) {
	var j models.Job
	var state string
	var setup sql.NullString
	var envJSON []byte
	var startedAt, finishedAt sql.NullTime
	var exitCode sql.NullInt32

	err := rows.Scan(&j.JobID, &j.LeaseID, &j.InstanceID, &state, &setup,
		&j.Entrypoint, &j.TimeoutSec, &envJSON, &j.CreatedAt,
		&startedAt, &finishedAt, &exitCode,
	)
	if err != nil {
		return nil, err
	}

	j.State = models.JobState(state)
	if setup.Valid {
		j.Setup = &setup.String
	}
	if startedAt.Valid {
		j.StartedAt = &startedAt.Time
	}
	if finishedAt.Valid {
		j.FinishedAt = &finishedAt.Time
	}
	if exitCode.Valid {
		code := int(exitCode.Int32)
		j.ExitCode = &code
	}
	json.Unmarshal(envJSON, &j.Env)
	return &j, nil
}

func generateID(prefix string) string {
	b := make([]byte, 12)
	rand.Read(b)
	return fmt.Sprintf("%s_%s", prefix, hex.EncodeToString(b))
}

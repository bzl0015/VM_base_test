package models

import "time"

type JobState string

const (
	JobCreated     JobState = "created"
	JobQueued      JobState = "queued"
	JobDispatching JobState = "dispatching"
	JobRunning     JobState = "running"
	JobSucceeded   JobState = "succeeded"
	JobFailed      JobState = "failed"
	JobCancelled   JobState = "cancelled"
	JobTimedOut    JobState = "timed_out"
	JobLost        JobState = "lost"
	JobRejected    JobState = "rejected"
)

type Job struct {
	JobID      string            `json:"job_id" db:"job_id"`
	LeaseID    string            `json:"lease_id" db:"lease_id"`
	InstanceID string            `json:"instance_id" db:"instance_id"`
	State      JobState          `json:"state" db:"state"`
	Setup      *string           `json:"setup,omitempty" db:"setup"`
	Entrypoint string            `json:"entrypoint" db:"entrypoint"`
	TimeoutSec int               `json:"timeout_sec" db:"timeout_sec"`
	Env        map[string]string `json:"env,omitempty" db:"env"`
	CreatedAt  time.Time         `json:"created_at" db:"created_at"`
	StartedAt  *time.Time        `json:"started_at,omitempty" db:"started_at"`
	FinishedAt *time.Time        `json:"finished_at,omitempty" db:"finished_at"`
	ExitCode   *int              `json:"exit_code,omitempty" db:"exit_code"`
}

var ValidJobTransitions = map[JobState][]JobState{
	JobCreated:     {JobQueued, JobRejected},
	JobQueued:      {JobDispatching, JobCancelled},
	JobDispatching: {JobRunning, JobFailed, JobRejected},
	JobRunning:     {JobSucceeded, JobFailed, JobCancelled, JobTimedOut, JobLost},
}

func (j *Job) CanTransitionTo(target JobState) bool {
	allowed, ok := ValidJobTransitions[j.State]
	if !ok {
		return false
	}
	for _, s := range allowed {
		if s == target {
			return true
		}
	}
	return false
}

func (j *Job) IsTerminal() bool {
	return j.State.IsTerminal()
}

func (s JobState) IsTerminal() bool {
	switch s {
	case JobSucceeded, JobFailed, JobCancelled, JobTimedOut, JobLost, JobRejected:
		return true
	}
	return false
}

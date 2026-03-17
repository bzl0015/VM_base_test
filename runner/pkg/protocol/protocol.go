// Package protocol defines the shared protocol between the runner service
// and the execution agent running inside each VM/container.
package protocol

// HeartbeatRequest is sent by the agent to report its status.
type HeartbeatRequest struct {
	InstanceID string `json:"instance_id"`
	Health     string `json:"health"`
	ActiveJobs int    `json:"active_jobs"`
}

// HeartbeatResponse is the runner's reply to a heartbeat.
type HeartbeatResponse struct {
	OK bool `json:"ok"`
}

// ExecuteRequest is sent by the runner to the agent to start a job.
type ExecuteRequest struct {
	JobID      string            `json:"job_id"`
	Setup      *string           `json:"setup,omitempty"`
	Entrypoint string            `json:"entrypoint"`
	TimeoutSec int               `json:"timeout_sec"`
	Env        map[string]string `json:"env,omitempty"`
	WorkDir    string            `json:"work_dir,omitempty"`
}

// ExecuteResponse is the agent's immediate reply to an execute request.
type ExecuteResponse struct {
	JobID    string `json:"job_id"`
	Accepted bool   `json:"accepted"`
	Message  string `json:"message,omitempty"`
}

// JobStatusResponse is the agent's report of a job's current state.
type JobStatusResponse struct {
	JobID      string  `json:"job_id"`
	State      string  `json:"state"`
	ExitCode   *int    `json:"exit_code,omitempty"`
	StdoutTail string  `json:"stdout_tail,omitempty"`
	StderrTail string  `json:"stderr_tail,omitempty"`
}

// CancelResponse is the agent's reply to a cancel request.
type CancelResponse struct {
	JobID   string `json:"job_id"`
	Cancelled bool `json:"cancelled"`
}

// CleanupRequest asks the agent to clean a workspace.
type CleanupRequest struct {
	WorkDir string `json:"work_dir,omitempty"`
	KillAll bool   `json:"kill_all"`
}

// CleanupResponse is the agent's reply to a cleanup request.
type CleanupResponse struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

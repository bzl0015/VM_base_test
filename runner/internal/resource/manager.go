package resource

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/bzl0015/VM_base_test/runner/internal/models"
	"github.com/bzl0015/VM_base_test/runner/pkg/qemu"
)

// Manager manages the pool of runner instances.
type Manager struct {
	db         *sql.DB
	mu         sync.Mutex
	processes  map[string]*qemu.Process // instance_id -> QEMU process
	agentAddrs map[string]string        // instance_id -> manual agent address override
	vncInfos   map[string]*VNCInfo      // instance_id -> manual VNC info override
}

func NewManager(db *sql.DB) *Manager {
	return &Manager{
		db:         db,
		processes:  make(map[string]*qemu.Process),
		agentAddrs: make(map[string]string),
		vncInfos:   make(map[string]*VNCInfo),
	}
}

// RegisterAgentAddr manually registers an agent address for an instance (useful for testing or external VMs).
func (m *Manager) RegisterAgentAddr(instanceID string, addr string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.agentAddrs[instanceID] = addr
}

// RegisterVNCInfo manually registers VNC info for an instance.
func (m *Manager) RegisterVNCInfo(instanceID string, info *VNCInfo) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.vncInfos[instanceID] = info
}

// Register creates a new instance record and starts the VM.
func (m *Manager) Register(ctx context.Context, instanceID string, template string, typ models.InstanceType, labels map[string]string, imagePath string, agentPort int) (*models.RunnerInstance, error) {
	labelsJSON, _ := json.Marshal(labels)
	now := time.Now()

	_, err := m.db.ExecContext(ctx,
		`INSERT INTO runner_instances (instance_id, type, template, state, health, labels, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		instanceID, string(typ), template, string(models.InstanceIdle), "unknown", labelsJSON, now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to register instance: %w", err)
	}

	// Start QEMU VM
	cfg := qemu.VMConfig{
		Name:      instanceID,
		ImagePath: imagePath,
		MemoryMB:  2048,
		CPUs:      2,
		AgentPort: agentPort,
	}
	proc, err := qemu.StartProcess(ctx, cfg)
	if err != nil {
		// Clean up DB record on failure
		m.db.ExecContext(ctx, `DELETE FROM runner_instances WHERE instance_id = $1`, instanceID)
		return nil, fmt.Errorf("failed to start VM: %w", err)
	}

	m.mu.Lock()
	m.processes[instanceID] = proc
	m.mu.Unlock()

	slog.Info("instance registered and VM started", "instance_id", instanceID, "template", template, "agent_port", agentPort)

	inst := &models.RunnerInstance{
		InstanceID: instanceID,
		Type:       typ,
		Template:   template,
		State:      models.InstanceIdle,
		Health:     "unknown",
		Labels:     labels,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	return inst, nil
}

// Deregister stops the VM and removes the instance record.
func (m *Manager) Deregister(ctx context.Context, instanceID string) error {
	m.mu.Lock()
	proc, ok := m.processes[instanceID]
	if ok {
		proc.Stop()
		delete(m.processes, instanceID)
	}
	m.mu.Unlock()

	_, err := m.db.ExecContext(ctx, `DELETE FROM runner_instances WHERE instance_id = $1`, instanceID)
	if err != nil {
		return fmt.Errorf("failed to deregister instance: %w", err)
	}

	slog.Info("instance deregistered", "instance_id", instanceID)
	return nil
}

// SelectIdle finds an idle instance matching the given template and labels.
func (m *Manager) SelectIdle(ctx context.Context, template string, labels map[string]string) (*models.RunnerInstance, error) {
	query := `SELECT instance_id, type, template, state, health, labels, current_lease_id, last_heartbeat_at, created_at, updated_at
		FROM runner_instances
		WHERE state = 'idle' AND template = $1`
	args := []any{template}

	// Filter by labels if provided
	if len(labels) > 0 {
		labelsJSON, _ := json.Marshal(labels)
		query += ` AND labels @> $2`
		args = append(args, labelsJSON)
	}

	query += ` ORDER BY last_heartbeat_at DESC NULLS LAST LIMIT 1 FOR UPDATE SKIP LOCKED`

	row := m.db.QueryRowContext(ctx, query, args...)
	return scanInstance(row)
}

// TransitionState changes the state of an instance with validation.
func (m *Manager) TransitionState(ctx context.Context, instanceID string, target models.InstanceState) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var currentState string
	err = tx.QueryRowContext(ctx,
		`SELECT state FROM runner_instances WHERE instance_id = $1 FOR UPDATE`,
		instanceID,
	).Scan(&currentState)
	if err != nil {
		return fmt.Errorf("instance not found: %w", err)
	}

	inst := &models.RunnerInstance{State: models.InstanceState(currentState)}
	if !inst.CanTransitionTo(target) {
		return fmt.Errorf("invalid transition: %s -> %s", currentState, target)
	}

	_, err = tx.ExecContext(ctx,
		`UPDATE runner_instances SET state = $1, updated_at = $2 WHERE instance_id = $3`,
		string(target), time.Now(), instanceID,
	)
	if err != nil {
		return err
	}

	return tx.Commit()
}

// SetLeaseID updates the current_lease_id on an instance.
func (m *Manager) SetLeaseID(ctx context.Context, instanceID string, leaseID *string) error {
	_, err := m.db.ExecContext(ctx,
		`UPDATE runner_instances SET current_lease_id = $1, updated_at = $2 WHERE instance_id = $3`,
		leaseID, time.Now(), instanceID,
	)
	return err
}

// UpdateHeartbeat records a heartbeat for an instance.
func (m *Manager) UpdateHeartbeat(ctx context.Context, instanceID string, health string) error {
	now := time.Now()
	_, err := m.db.ExecContext(ctx,
		`UPDATE runner_instances SET last_heartbeat_at = $1, health = $2, updated_at = $3 WHERE instance_id = $4`,
		now, health, now, instanceID,
	)
	return err
}

// FindStaleInstances returns instances whose heartbeat is older than the given threshold.
func (m *Manager) FindStaleInstances(ctx context.Context, threshold time.Duration) ([]models.RunnerInstance, error) {
	cutoff := time.Now().Add(-threshold)
	rows, err := m.db.QueryContext(ctx,
		`SELECT instance_id, type, template, state, health, labels, current_lease_id, last_heartbeat_at, created_at, updated_at
		 FROM runner_instances
		 WHERE state IN ('reserved', 'busy') AND (last_heartbeat_at IS NULL OR last_heartbeat_at < $1)`,
		cutoff,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var instances []models.RunnerInstance
	for rows.Next() {
		inst, err := scanInstanceFromRows(rows)
		if err != nil {
			return nil, err
		}
		instances = append(instances, *inst)
	}
	return instances, rows.Err()
}

// GetInstance retrieves a single instance by ID.
func (m *Manager) GetInstance(ctx context.Context, instanceID string) (*models.RunnerInstance, error) {
	row := m.db.QueryRowContext(ctx,
		`SELECT instance_id, type, template, state, health, labels, current_lease_id, last_heartbeat_at, created_at, updated_at
		 FROM runner_instances WHERE instance_id = $1`,
		instanceID,
	)
	return scanInstance(row)
}

// GetAgentAddr returns the agent address for an instance.
func (m *Manager) GetAgentAddr(ctx context.Context, instanceID string) (string, error) {
	m.mu.Lock()
	// Check manual override first
	if addr, ok := m.agentAddrs[instanceID]; ok {
		m.mu.Unlock()
		return addr, nil
	}
	proc, ok := m.processes[instanceID]
	m.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("no process found for instance %s", instanceID)
	}
	return fmt.Sprintf("http://localhost:%d", proc.AgentPort), nil
}

// VNCInfo contains connection details for VNC access to an instance.
type VNCInfo struct {
	VNCPort   int    `json:"vnc_port,omitempty"`
	NoVNCPort int    `json:"novnc_port,omitempty"`
	VNCURL    string `json:"vnc_url,omitempty"`
	NoVNCURL  string `json:"novnc_url,omitempty"`
}

// GetVNCInfo returns VNC connection info for an instance.
func (m *Manager) GetVNCInfo(ctx context.Context, instanceID string) (*VNCInfo, error) {
	m.mu.Lock()
	// Check manual override first
	if info, ok := m.vncInfos[instanceID]; ok {
		m.mu.Unlock()
		return info, nil
	}
	proc, ok := m.processes[instanceID]
	m.mu.Unlock()

	if !ok {
		return nil, fmt.Errorf("no process found for instance %s", instanceID)
	}

	info := &VNCInfo{}
	if proc.VNCPort > 0 {
		info.VNCPort = proc.VNCPort
		info.VNCURL = fmt.Sprintf("vnc://localhost:%d", proc.VNCPort)
	}
	if proc.NoVNCPort > 0 {
		info.NoVNCPort = proc.NoVNCPort
		info.NoVNCURL = fmt.Sprintf("http://localhost:%d/vnc.html", proc.NoVNCPort)
	}
	return info, nil
}

func scanInstance(row *sql.Row) (*models.RunnerInstance, error) {
	var inst models.RunnerInstance
	var labelsJSON []byte
	var typ, state, health string
	var leaseID sql.NullString
	var heartbeat sql.NullTime

	err := row.Scan(
		&inst.InstanceID, &typ, &inst.Template, &state, &health,
		&labelsJSON, &leaseID, &heartbeat,
		&inst.CreatedAt, &inst.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	inst.Type = models.InstanceType(typ)
	inst.State = models.InstanceState(state)
	inst.Health = health
	if leaseID.Valid {
		inst.CurrentLeaseID = &leaseID.String
	}
	if heartbeat.Valid {
		inst.LastHeartbeatAt = &heartbeat.Time
	}
	json.Unmarshal(labelsJSON, &inst.Labels)
	return &inst, nil
}

func scanInstanceFromRows(rows *sql.Rows) (*models.RunnerInstance, error) {
	var inst models.RunnerInstance
	var labelsJSON []byte
	var typ, state, health string
	var leaseID sql.NullString
	var heartbeat sql.NullTime

	err := rows.Scan(
		&inst.InstanceID, &typ, &inst.Template, &state, &health,
		&labelsJSON, &leaseID, &heartbeat,
		&inst.CreatedAt, &inst.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	inst.Type = models.InstanceType(typ)
	inst.State = models.InstanceState(state)
	inst.Health = health
	if leaseID.Valid {
		inst.CurrentLeaseID = &leaseID.String
	}
	if heartbeat.Valid {
		inst.LastHeartbeatAt = &heartbeat.Time
	}
	json.Unmarshal(labelsJSON, &inst.Labels)
	return &inst, nil
}

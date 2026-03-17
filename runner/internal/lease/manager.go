package lease

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/bzl0015/VM_base_test/runner/internal/models"
	"github.com/bzl0015/VM_base_test/runner/internal/resource"
)

// Manager handles lease lifecycle operations.
type Manager struct {
	db          *sql.DB
	resourceMgr *resource.Manager
}

func NewManager(db *sql.DB, resourceMgr *resource.Manager) *Manager {
	return &Manager{db: db, resourceMgr: resourceMgr}
}

// CreateRequest contains parameters for creating a new lease.
type CreateRequest struct {
	Owner          string
	Template       string
	TTLSec         int
	Labels         map[string]string
	IdempotencyKey string
}

// Create allocates an idle instance and creates a lease.
func (m *Manager) Create(ctx context.Context, req CreateRequest) (*models.Lease, error) {
	// Check idempotency
	if req.IdempotencyKey != "" {
		existing, err := m.findByIdempotencyKey(ctx, req.IdempotencyKey)
		if err == nil && existing != nil {
			return existing, nil
		}
	}

	// Find an idle instance matching the template
	instance, err := m.resourceMgr.SelectIdle(ctx, req.Template, req.Labels)
	if err != nil {
		return nil, fmt.Errorf("no available instance for template %q: %w", req.Template, err)
	}

	leaseID := generateID("lease")
	now := time.Now()
	ttl := req.TTLSec
	if ttl <= 0 {
		ttl = 3600 // default 1 hour
	}
	expiresAt := now.Add(time.Duration(ttl) * time.Second)

	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	// Transition instance to reserved
	_, err = tx.ExecContext(ctx,
		`UPDATE runner_instances SET state = 'reserved', current_lease_id = $1, updated_at = $2
		 WHERE instance_id = $3 AND state = 'idle'`,
		leaseID, now, instance.InstanceID,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to reserve instance: %w", err)
	}

	// Create lease record
	_, err = tx.ExecContext(ctx,
		`INSERT INTO leases (lease_id, instance_id, owner, state, ttl_sec, created_at, expires_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		leaseID, instance.InstanceID, req.Owner, string(models.LeaseActive), ttl, now, expiresAt,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create lease: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	// Transition instance to busy
	m.resourceMgr.TransitionState(ctx, instance.InstanceID, models.InstanceBusy)

	lease := &models.Lease{
		LeaseID:    leaseID,
		InstanceID: instance.InstanceID,
		Owner:      req.Owner,
		State:      models.LeaseActive,
		TTLSec:     ttl,
		CreatedAt:  now,
		ExpiresAt:  expiresAt,
	}

	slog.Info("lease created", "lease_id", leaseID, "instance_id", instance.InstanceID, "template", req.Template)
	return lease, nil
}

// Get retrieves a lease by ID.
func (m *Manager) Get(ctx context.Context, leaseID string) (*models.Lease, error) {
	row := m.db.QueryRowContext(ctx,
		`SELECT lease_id, instance_id, owner, state, ttl_sec, created_at, expires_at
		 FROM leases WHERE lease_id = $1`,
		leaseID,
	)
	return scanLease(row)
}

// Release releases a lease and triggers cleanup.
func (m *Manager) Release(ctx context.Context, leaseID string) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var instanceID, state string
	err = tx.QueryRowContext(ctx,
		`SELECT instance_id, state FROM leases WHERE lease_id = $1 FOR UPDATE`,
		leaseID,
	).Scan(&instanceID, &state)
	if err != nil {
		return fmt.Errorf("lease not found: %w", err)
	}

	if state != string(models.LeaseActive) {
		return fmt.Errorf("lease is not active (state: %s)", state)
	}

	_, err = tx.ExecContext(ctx,
		`UPDATE leases SET state = $1 WHERE lease_id = $2`,
		string(models.LeaseReleased), leaseID,
	)
	if err != nil {
		return err
	}

	// Transition instance to cleaning
	_, err = tx.ExecContext(ctx,
		`UPDATE runner_instances SET state = 'cleaning', current_lease_id = NULL, updated_at = $1
		 WHERE instance_id = $2`,
		time.Now(), instanceID,
	)
	if err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	slog.Info("lease released", "lease_id", leaseID, "instance_id", instanceID)

	// Trigger async cleanup -> transition to idle
	go func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := m.resourceMgr.TransitionState(cleanupCtx, instanceID, models.InstanceIdle); err != nil {
			slog.Error("failed to transition instance to idle after cleanup", "instance_id", instanceID, "error", err)
		}
	}()

	return nil
}

// FindExpired returns leases that have passed their expiration time.
func (m *Manager) FindExpired(ctx context.Context) ([]models.Lease, error) {
	rows, err := m.db.QueryContext(ctx,
		`SELECT lease_id, instance_id, owner, state, ttl_sec, created_at, expires_at
		 FROM leases WHERE state = 'active' AND expires_at < $1`,
		time.Now(),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var leases []models.Lease
	for rows.Next() {
		var l models.Lease
		var state string
		if err := rows.Scan(&l.LeaseID, &l.InstanceID, &l.Owner, &state, &l.TTLSec, &l.CreatedAt, &l.ExpiresAt); err != nil {
			return nil, err
		}
		l.State = models.LeaseState(state)
		leases = append(leases, l)
	}
	return leases, rows.Err()
}

// ExpireLease marks a lease as expired and triggers cleanup.
func (m *Manager) ExpireLease(ctx context.Context, leaseID string) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var instanceID string
	err = tx.QueryRowContext(ctx,
		`SELECT instance_id FROM leases WHERE lease_id = $1 AND state = 'active' FOR UPDATE`,
		leaseID,
	).Scan(&instanceID)
	if err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx,
		`UPDATE leases SET state = $1 WHERE lease_id = $2`,
		string(models.LeaseExpired), leaseID,
	)
	if err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx,
		`UPDATE runner_instances SET state = 'cleaning', current_lease_id = NULL, updated_at = $1
		 WHERE instance_id = $2`,
		time.Now(), instanceID,
	)
	if err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	slog.Info("lease expired", "lease_id", leaseID, "instance_id", instanceID)

	go func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		m.resourceMgr.TransitionState(cleanupCtx, instanceID, models.InstanceIdle)
	}()

	return nil
}

func (m *Manager) findByIdempotencyKey(ctx context.Context, key string) (*models.Lease, error) {
	// For MVP, idempotency is handled at the API layer.
	// This is a placeholder for future implementation.
	return nil, fmt.Errorf("not found")
}

func scanLease(row *sql.Row) (*models.Lease, error) {
	var l models.Lease
	var state string
	err := row.Scan(&l.LeaseID, &l.InstanceID, &l.Owner, &state, &l.TTLSec, &l.CreatedAt, &l.ExpiresAt)
	if err != nil {
		return nil, err
	}
	l.State = models.LeaseState(state)
	return &l, nil
}

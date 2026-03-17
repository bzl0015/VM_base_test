package db

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
)

var migrations = []string{
	`CREATE TABLE IF NOT EXISTS templates (
		template_id    TEXT PRIMARY KEY,
		name           TEXT NOT NULL UNIQUE,
		description    TEXT NOT NULL DEFAULT '',
		base_image_path TEXT NOT NULL,
		labels         JSONB NOT NULL DEFAULT '{}',
		created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`,

	`CREATE TABLE IF NOT EXISTS runner_instances (
		instance_id      TEXT PRIMARY KEY,
		type             TEXT NOT NULL CHECK (type IN ('vm', 'container')),
		template         TEXT NOT NULL REFERENCES templates(name),
		state            TEXT NOT NULL DEFAULT 'idle' CHECK (state IN ('idle', 'reserved', 'busy', 'cleaning', 'broken')),
		health           TEXT NOT NULL DEFAULT 'unknown',
		labels           JSONB NOT NULL DEFAULT '{}',
		current_lease_id TEXT,
		last_heartbeat_at TIMESTAMPTZ,
		created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`,

	`CREATE TABLE IF NOT EXISTS leases (
		lease_id    TEXT PRIMARY KEY,
		instance_id TEXT NOT NULL REFERENCES runner_instances(instance_id),
		owner       TEXT NOT NULL,
		state       TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'active', 'released', 'expired', 'failed')),
		ttl_sec     INTEGER NOT NULL,
		created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		expires_at  TIMESTAMPTZ NOT NULL
	)`,

	`CREATE TABLE IF NOT EXISTS jobs (
		job_id      TEXT PRIMARY KEY,
		lease_id    TEXT NOT NULL REFERENCES leases(lease_id),
		instance_id TEXT NOT NULL REFERENCES runner_instances(instance_id),
		state       TEXT NOT NULL DEFAULT 'created' CHECK (state IN ('created', 'queued', 'dispatching', 'running', 'succeeded', 'failed', 'cancelled', 'timed_out', 'lost', 'rejected')),
		setup       TEXT,
		entrypoint  TEXT NOT NULL,
		timeout_sec INTEGER NOT NULL DEFAULT 300,
		env         JSONB NOT NULL DEFAULT '{}',
		created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		started_at  TIMESTAMPTZ,
		finished_at TIMESTAMPTZ,
		exit_code   INTEGER
	)`,

	`CREATE TABLE IF NOT EXISTS artifacts (
		artifact_id TEXT PRIMARY KEY,
		job_id      TEXT NOT NULL REFERENCES jobs(job_id),
		kind        TEXT NOT NULL,
		path        TEXT NOT NULL,
		size        BIGINT NOT NULL DEFAULT 0,
		sha256      TEXT NOT NULL DEFAULT '',
		storage_uri TEXT NOT NULL,
		created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`,

	`CREATE INDEX IF NOT EXISTS idx_instances_state ON runner_instances(state)`,
	`CREATE INDEX IF NOT EXISTS idx_instances_template ON runner_instances(template)`,
	`CREATE INDEX IF NOT EXISTS idx_leases_state ON leases(state)`,
	`CREATE INDEX IF NOT EXISTS idx_leases_expires_at ON leases(expires_at)`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_state ON jobs(state)`,
	`CREATE INDEX IF NOT EXISTS idx_jobs_lease_id ON jobs(lease_id)`,
	`CREATE INDEX IF NOT EXISTS idx_artifacts_job_id ON artifacts(job_id)`,
}

func RunMigrations(ctx context.Context, db *sql.DB) error {
	for i, m := range migrations {
		slog.Info("running migration", "index", i)
		if _, err := db.ExecContext(ctx, m); err != nil {
			return fmt.Errorf("migration %d failed: %w", i, err)
		}
	}
	slog.Info("all migrations completed", "count", len(migrations))
	return nil
}

package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/bzl0015/VM_base_test/runner/internal/cleanup"
	"github.com/bzl0015/VM_base_test/runner/internal/db"
	"github.com/bzl0015/VM_base_test/runner/internal/dispatch"
	"github.com/bzl0015/VM_base_test/runner/internal/job"
	"github.com/bzl0015/VM_base_test/runner/internal/lease"
	"github.com/bzl0015/VM_base_test/runner/internal/resource"
	_ "github.com/bzl0015/VM_base_test/runner/pkg/logging"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	dbCfg := db.Config{
		Host:     envOrDefault("DB_HOST", "localhost"),
		Port:     envIntOrDefault("DB_PORT", 5432),
		User:     envOrDefault("DB_USER", "runner"),
		Password: envOrDefault("DB_PASSWORD", "runner"),
		DBName:   envOrDefault("DB_NAME", "runner"),
	}

	database, err := db.Connect(ctx, dbCfg)
	if err != nil {
		slog.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer database.Close()

	resourceMgr := resource.NewManager(database)
	dispatcher := dispatch.NewClient()
	leaseMgr := lease.NewManager(database, resourceMgr)
	jobMgr := job.NewManager(database, resourceMgr, dispatcher)

	worker := cleanup.NewWorker(resourceMgr, leaseMgr, jobMgr, dispatcher, cleanup.DefaultConfig())

	slog.Info("worker starting")
	worker.Run(ctx)
}

func envOrDefault(key, defaultVal string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultVal
}

func envIntOrDefault(key string, defaultVal int) int {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return defaultVal
}

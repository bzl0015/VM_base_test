package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/bzl0015/VM_base_test/runner/internal/api"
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

	if err := db.RunMigrations(ctx, database); err != nil {
		slog.Error("failed to run migrations", "error", err)
		os.Exit(1)
	}

	// Initialize managers
	resourceMgr := resource.NewManager(database)
	dispatcher := dispatch.NewClient()
	leaseMgr := lease.NewManager(database, resourceMgr)
	jobMgr := job.NewManager(database, resourceMgr, dispatcher)

	// Register manual agent addresses (format: "instance_id=http://host:port,...")
	if agents := os.Getenv("AGENT_ADDRS"); agents != "" {
		for _, entry := range strings.Split(agents, ",") {
			parts := strings.SplitN(entry, "=", 2)
			if len(parts) == 2 {
				resourceMgr.RegisterAgentAddr(parts[0], parts[1])
				slog.Info("registered agent address", "instance_id", parts[0], "addr", parts[1])
			}
		}
	}

	// Register manual VNC info (format: "instance_id=vnc_port:novnc_port,...")
	if vncs := os.Getenv("VNC_INFOS"); vncs != "" {
		for _, entry := range strings.Split(vncs, ",") {
			parts := strings.SplitN(entry, "=", 2)
			if len(parts) == 2 {
				ports := strings.SplitN(parts[1], ":", 2)
				vncPort := 0
				novncPort := 0
				if len(ports) >= 1 {
					vncPort, _ = strconv.Atoi(ports[0])
				}
				if len(ports) >= 2 {
					novncPort, _ = strconv.Atoi(ports[1])
				}
				info := &resource.VNCInfo{
					VNCPort: vncPort,
					VNCURL:  fmt.Sprintf("vnc://localhost:%d", vncPort),
				}
				if novncPort > 0 {
					info.NoVNCPort = novncPort
					info.NoVNCURL = fmt.Sprintf("http://localhost:%d/vnc.html", novncPort)
				}
				resourceMgr.RegisterVNCInfo(parts[0], info)
				slog.Info("registered VNC info", "instance_id", parts[0], "vnc_port", vncPort, "novnc_port", novncPort)
			}
		}
	}

	// Setup HTTP routes
	handler := api.NewHandler(leaseMgr, jobMgr, resourceMgr, database)
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	addr := envOrDefault("LISTEN_ADDR", ":8080")
	srv := &http.Server{
		Addr:    addr,
		Handler: mux,
	}

	go func() {
		slog.Info("api-server starting", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	slog.Info("shutting down api-server")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("server shutdown failed", "error", err)
	}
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

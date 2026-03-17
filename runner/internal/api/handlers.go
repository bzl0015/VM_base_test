package api

import (
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/bzl0015/VM_base_test/runner/internal/job"
	"github.com/bzl0015/VM_base_test/runner/internal/lease"
	"github.com/bzl0015/VM_base_test/runner/internal/resource"
)

// Handler holds dependencies for API handlers.
type Handler struct {
	leaseMgr    *lease.Manager
	jobMgr      *job.Manager
	resourceMgr *resource.Manager
	db          *sql.DB
}

func NewHandler(leaseMgr *lease.Manager, jobMgr *job.Manager, resourceMgr *resource.Manager, db *sql.DB) *Handler {
	return &Handler{
		leaseMgr:    leaseMgr,
		jobMgr:      jobMgr,
		resourceMgr: resourceMgr,
		db:          db,
	}
}

// RegisterRoutes registers all API routes on the given mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /leases", h.CreateLease)
	mux.HandleFunc("POST /leases/{lease_id}/release", h.ReleaseLease)
	mux.HandleFunc("POST /jobs", h.CreateJob)
	mux.HandleFunc("GET /jobs/{job_id}", h.GetJob)
	mux.HandleFunc("POST /jobs/{job_id}/cancel", h.CancelJob)
	mux.HandleFunc("GET /templates", h.ListTemplates)
	mux.HandleFunc("GET /artifacts/{artifact_id}", h.GetArtifact)
	mux.HandleFunc("GET /leases/{lease_id}/vnc", h.GetVNCInfo)
	mux.HandleFunc("GET /healthz", h.Healthz)
}

// --- Lease Handlers ---

type createLeaseRequest struct {
	Owner          string            `json:"owner"`
	Template       string            `json:"template"`
	TTLSec         int               `json:"ttl_sec"`
	Labels         map[string]string `json:"labels"`
	IdempotencyKey string            `json:"idempotency_key"`
}

type createLeaseResponse struct {
	LeaseID    string `json:"lease_id"`
	InstanceID string `json:"instance_id"`
	ExpiresAt  string `json:"expires_at"`
}

func (h *Handler) CreateLease(w http.ResponseWriter, r *http.Request) {
	var req createLeaseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Template == "" {
		writeError(w, http.StatusBadRequest, "template is required")
		return
	}
	if req.Owner == "" {
		writeError(w, http.StatusBadRequest, "owner is required")
		return
	}

	l, err := h.leaseMgr.Create(r.Context(), lease.CreateRequest{
		Owner:          req.Owner,
		Template:       req.Template,
		TTLSec:         req.TTLSec,
		Labels:         req.Labels,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		slog.Error("failed to create lease", "error", err)
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, createLeaseResponse{
		LeaseID:    l.LeaseID,
		InstanceID: l.InstanceID,
		ExpiresAt:  l.ExpiresAt.Format("2006-01-02T15:04:05Z07:00"),
	})
}

func (h *Handler) ReleaseLease(w http.ResponseWriter, r *http.Request) {
	leaseID := r.PathValue("lease_id")

	if err := h.leaseMgr.Release(r.Context(), leaseID); err != nil {
		slog.Error("failed to release lease", "lease_id", leaseID, "error", err)
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"lease_id": leaseID,
		"released": true,
	})
}

// GetVNCInfo returns VNC connection details for a lease's instance.
func (h *Handler) GetVNCInfo(w http.ResponseWriter, r *http.Request) {
	leaseID := r.PathValue("lease_id")

	l, err := h.leaseMgr.Get(r.Context(), leaseID)
	if err != nil {
		writeError(w, http.StatusNotFound, "lease not found")
		return
	}

	vncInfo, err := h.resourceMgr.GetVNCInfo(r.Context(), l.InstanceID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "VNC not available for this instance")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"lease_id":    leaseID,
		"instance_id": l.InstanceID,
		"vnc":         vncInfo,
	})
}

// --- Job Handlers ---

type createJobRequest struct {
	LeaseID        string            `json:"lease_id"`
	Setup          *string           `json:"setup"`
	Entrypoint     string            `json:"entrypoint"`
	TimeoutSec     int               `json:"timeout_sec"`
	Env            map[string]string `json:"env"`
	IdempotencyKey string            `json:"idempotency_key"`
}

func (h *Handler) CreateJob(w http.ResponseWriter, r *http.Request) {
	var req createJobRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.LeaseID == "" {
		writeError(w, http.StatusBadRequest, "lease_id is required")
		return
	}
	if req.Entrypoint == "" {
		writeError(w, http.StatusBadRequest, "entrypoint is required")
		return
	}

	j, err := h.jobMgr.Create(r.Context(), job.CreateRequest{
		LeaseID:    req.LeaseID,
		Setup:      req.Setup,
		Entrypoint: req.Entrypoint,
		TimeoutSec: req.TimeoutSec,
		Env:        req.Env,
	})
	if err != nil {
		slog.Error("failed to create job", "error", err)
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"job_id": j.JobID,
		"state":  j.State,
	})
}

func (h *Handler) GetJob(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("job_id")

	j, err := h.jobMgr.Get(r.Context(), jobID)
	if err != nil {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}

	writeJSON(w, http.StatusOK, j)
}

func (h *Handler) CancelJob(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("job_id")

	if err := h.jobMgr.Cancel(r.Context(), jobID); err != nil {
		slog.Error("failed to cancel job", "job_id", jobID, "error", err)
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"job_id": jobID,
		"state":  "cancel_requested",
	})
}

// --- Template Handlers ---

func (h *Handler) ListTemplates(w http.ResponseWriter, r *http.Request) {
	rows, err := h.db.QueryContext(r.Context(),
		`SELECT template_id, name, description, base_image_path, labels, created_at, updated_at FROM templates ORDER BY name`,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list templates")
		return
	}
	defer rows.Close()

	type templateResp struct {
		TemplateID    string            `json:"template_id"`
		Name          string            `json:"name"`
		Description   string            `json:"description"`
		BaseImagePath string            `json:"base_image_path"`
		Labels        map[string]string `json:"labels"`
	}

	var templates []templateResp
	for rows.Next() {
		var t templateResp
		var labelsJSON []byte
		var createdAt, updatedAt interface{}
		if err := rows.Scan(&t.TemplateID, &t.Name, &t.Description, &t.BaseImagePath, &labelsJSON, &createdAt, &updatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan template")
			return
		}
		json.Unmarshal(labelsJSON, &t.Labels)
		templates = append(templates, t)
	}

	if templates == nil {
		templates = []templateResp{}
	}
	writeJSON(w, http.StatusOK, templates)
}

// --- Artifact Handlers ---

func (h *Handler) GetArtifact(w http.ResponseWriter, r *http.Request) {
	artifactID := r.PathValue("artifact_id")

	var kind, path, storageURI, sha256 string
	var size int64
	var jobID string
	err := h.db.QueryRowContext(r.Context(),
		`SELECT artifact_id, job_id, kind, path, size, sha256, storage_uri FROM artifacts WHERE artifact_id = $1`,
		artifactID,
	).Scan(&artifactID, &jobID, &kind, &path, &size, &sha256, &storageURI)
	if err != nil {
		writeError(w, http.StatusNotFound, "artifact not found")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"artifact_id":  artifactID,
		"job_id":       jobID,
		"kind":         kind,
		"path":         path,
		"size":         size,
		"sha256":       sha256,
		"download_url": storageURI,
	})
}

// --- Health ---

func (h *Handler) Healthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// --- Helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{
		"error": message,
		"code":  status,
	})
}

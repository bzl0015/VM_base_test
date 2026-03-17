package models

import "time"

type Artifact struct {
	ArtifactID string `json:"artifact_id" db:"artifact_id"`
	JobID      string `json:"job_id" db:"job_id"`
	Kind       string `json:"kind" db:"kind"`
	Path       string `json:"path" db:"path"`
	Size       int64  `json:"size" db:"size"`
	SHA256     string `json:"sha256" db:"sha256"`
	StorageURI string `json:"storage_uri" db:"storage_uri"`
	CreatedAt  time.Time `json:"created_at" db:"created_at"`
}

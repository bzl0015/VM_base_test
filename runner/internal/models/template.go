package models

import "time"

type Template struct {
	TemplateID    string            `json:"template_id" db:"template_id"`
	Name          string            `json:"name" db:"name"`
	Description   string            `json:"description" db:"description"`
	BaseImagePath string            `json:"base_image_path" db:"base_image_path"`
	Labels        map[string]string `json:"labels" db:"labels"`
	CreatedAt     time.Time         `json:"created_at" db:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at" db:"updated_at"`
}

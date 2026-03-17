package models

import "time"

type InstanceState string

const (
	InstanceIdle     InstanceState = "idle"
	InstanceReserved InstanceState = "reserved"
	InstanceBusy     InstanceState = "busy"
	InstanceCleaning InstanceState = "cleaning"
	InstanceBroken   InstanceState = "broken"
)

type InstanceType string

const (
	InstanceTypeVM        InstanceType = "vm"
	InstanceTypeContainer InstanceType = "container"
)

type RunnerInstance struct {
	InstanceID     string            `json:"instance_id" db:"instance_id"`
	Type           InstanceType      `json:"type" db:"type"`
	Template       string            `json:"template" db:"template"`
	State          InstanceState     `json:"state" db:"state"`
	Health         string            `json:"health" db:"health"`
	Labels         map[string]string `json:"labels" db:"labels"`
	CurrentLeaseID *string           `json:"current_lease_id,omitempty" db:"current_lease_id"`
	LastHeartbeatAt *time.Time       `json:"last_heartbeat_at,omitempty" db:"last_heartbeat_at"`
	CreatedAt      time.Time         `json:"created_at" db:"created_at"`
	UpdatedAt      time.Time         `json:"updated_at" db:"updated_at"`
}

// ValidTransitions defines allowed state transitions for instances.
var ValidInstanceTransitions = map[InstanceState][]InstanceState{
	InstanceIdle:     {InstanceReserved, InstanceBroken},
	InstanceReserved: {InstanceBusy, InstanceIdle, InstanceBroken},
	InstanceBusy:     {InstanceCleaning, InstanceBroken},
	InstanceCleaning: {InstanceIdle, InstanceBroken},
	InstanceBroken:   {InstanceIdle},
}

func (i *RunnerInstance) CanTransitionTo(target InstanceState) bool {
	allowed, ok := ValidInstanceTransitions[i.State]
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

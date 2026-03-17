package models

import "time"

type LeaseState string

const (
	LeasePending  LeaseState = "pending"
	LeaseActive   LeaseState = "active"
	LeaseReleased LeaseState = "released"
	LeaseExpired  LeaseState = "expired"
	LeaseFailed   LeaseState = "failed"
)

type Lease struct {
	LeaseID    string     `json:"lease_id" db:"lease_id"`
	InstanceID string     `json:"instance_id" db:"instance_id"`
	Owner      string     `json:"owner" db:"owner"`
	State      LeaseState `json:"state" db:"state"`
	TTLSec     int        `json:"ttl_sec" db:"ttl_sec"`
	CreatedAt  time.Time  `json:"created_at" db:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at" db:"expires_at"`
}

var ValidLeaseTransitions = map[LeaseState][]LeaseState{
	LeasePending: {LeaseActive, LeaseFailed},
	LeaseActive:  {LeaseReleased, LeaseExpired, LeaseFailed},
}

func (l *Lease) CanTransitionTo(target LeaseState) bool {
	allowed, ok := ValidLeaseTransitions[l.State]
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

func (l *Lease) IsExpired() bool {
	return time.Now().After(l.ExpiresAt)
}

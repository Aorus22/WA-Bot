package model

import "time"

type Trigger struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Pattern     string    `json:"pattern"`
	Script      string    `json:"script"`
	Description string    `json:"description,omitempty"`
	Priority    int       `json:"priority"`
	IsActive    bool      `json:"is_active"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// WebhookScript carries the minimal webhook definition executed by Lua.
type WebhookScript struct {
	Path   string
	Script string
}

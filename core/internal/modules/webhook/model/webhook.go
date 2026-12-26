package model

import "time"

type Webhook struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Path        string    `json:"path"`
	Script      string    `json:"script"`
	Description string    `json:"description,omitempty"`
	Secret      string    `json:"secret,omitempty"`
	IsActive    bool      `json:"is_active"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type WebhookLog struct {
	ID          string `json:"id"`
	WebhookID   string `json:"webhook_id"`
	WebhookPath string `json:"webhook_path"`
	SourceIP    string `json:"source_ip"`
	Method      string `json:"method"`
	Headers     string `json:"headers"`
	Body        string `json:"body"`
	QueryParams string `json:"query_params"`
	StatusCode  int    `json:"status_code"`
	CreatedAt   int64  `json:"created_at"`
}

package model

import "time"

const StatusTTL = 24 * time.Hour

type StatusEntry struct {
	ID         string `json:"id"`
	Sender     string `json:"sender"`
	SenderName string `json:"senderName,omitempty"`
	Content    string `json:"content,omitempty"`
	MediaURL   string `json:"mediaUrl,omitempty"`
	Type       string `json:"type"`
	Timestamp  int64  `json:"timestamp"`
	ExpiresAt  int64  `json:"expiresAt"`
	Viewed     bool   `json:"viewed"`
}

type StatusGroup struct {
	Sender     string        `json:"sender"`
	Name       string        `json:"name,omitempty"`
	Avatar     string        `json:"avatar,omitempty"`
	AllViewed  bool          `json:"allViewed"`
	Statuses   []StatusEntry `json:"statuses"`
	LatestTime int64         `json:"latestTime"`
}

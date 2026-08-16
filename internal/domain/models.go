package domain

import "time"

// Inbox is an isolated endpoint that receives webhook events.
type Inbox struct {
	ID         string    `json:"id"`
	Token      string    `json:"token"`
	Name       string    `json:"name"`
	CreatedAt  time.Time `json:"created_at"`
	EventCount int       `json:"event_count"`
}

// Event is a captured HTTP request.
type Event struct {
	ID           string              `json:"id"`
	InboxID      string              `json:"inbox_id"`
	Method       string              `json:"method"`
	Path         string              `json:"path"`
	Query        string              `json:"query,omitempty"`
	Headers      map[string][]string `json:"headers"`
	Body         string              `json:"body,omitempty"`
	BodyEncoding string              `json:"body_encoding"`
	Size         int64               `json:"size"`
	SourceIP     string              `json:"source_ip,omitempty"`
	ReceivedAt   time.Time           `json:"received_at"`
	Replays      []ReplayAttempt     `json:"replays,omitempty"`
}

// ReplayAttempt records the outcome of forwarding a captured event.
type ReplayAttempt struct {
	ID              string    `json:"id"`
	TargetURL       string    `json:"target_url"`
	StatusCode      int       `json:"status_code,omitempty"`
	ResponsePreview string    `json:"response_preview,omitempty"`
	DurationMS      int64     `json:"duration_ms"`
	Error           string    `json:"error,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

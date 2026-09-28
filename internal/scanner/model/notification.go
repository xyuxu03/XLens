package model

import (
	"context"
	"time"
)

// NotificationChannel is an outbound notification target (M11): kind selects
// the adapter (webhook|feishu|dingtalk|wecom|serverchan|telegram), Config
// holds the address + credentials, Events the subscribed event types.
type NotificationChannel struct {
	ID        string         `json:"id"`
	Seq       int            `json:"seq"`
	Name      string         `json:"name"`
	Kind      string         `json:"kind"`
	Config    map[string]any `json:"config"`
	Events    []string       `json:"events"`
	Enabled   bool           `json:"enabled"`
	ProjectID string         `json:"project_id,omitempty"` // empty = all projects
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// NotifyStore persists notification channels + the worker cursor.
type NotifyStore interface {
	CreateChannel(ctx context.Context, ch *NotificationChannel) error
	GetChannel(ctx context.Context, id string) (*NotificationChannel, error)
	GetChannelBySeq(ctx context.Context, seq int) (*NotificationChannel, error)
	ListChannels(ctx context.Context, projectID string) ([]*NotificationChannel, error)
	ListEnabledChannels(ctx context.Context) ([]*NotificationChannel, error)
	UpdateChannel(ctx context.Context, ch *NotificationChannel) error
	DeleteChannel(ctx context.Context, id string) error
	// DetachChannelProject clears the project binding of the project's
	// channels (they become global) when the project is deleted — the
	// channel credential itself is not destroyed.
	DetachChannelProject(ctx context.Context, projectID string) error
	GetNotifyCursor(ctx context.Context) (int64, error)
	SetNotifyCursor(ctx context.Context, seq int64) error
}

package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ErrChannelNotFound is returned when a notification channel does not exist.
var ErrChannelNotFound = errors.New("notification channel not found")

// NotifyRepo persists notification channels + the worker cursor.
type NotifyRepo struct {
	db *sql.DB
}

func NewNotifyRepo(db *sql.DB) *NotifyRepo { return &NotifyRepo{db: db} }

const channelSelect = `SELECT id, seq, name, kind, config, events, enabled, project_id, created_at, updated_at FROM notification_channel`

func scanChannel(row *sql.Rows) (*model.NotificationChannel, error) {
	var ch model.NotificationChannel
	var configRaw, eventsRaw, createdRaw, updatedRaw []byte
	if err := row.Scan(&ch.ID, &ch.Seq, &ch.Name, &ch.Kind, &configRaw, &eventsRaw, &ch.Enabled,
		&ch.ProjectID, &createdRaw, &updatedRaw); err != nil {
		return nil, err
	}
	if len(configRaw) > 0 {
		_ = json.Unmarshal(configRaw, &ch.Config)
	}
	if len(eventsRaw) > 0 {
		_ = json.Unmarshal(eventsRaw, &ch.Events)
	}
	ch.CreatedAt = parseTime(createdRaw)
	ch.UpdatedAt = parseTime(updatedRaw)
	return &ch, nil
}

func (r *NotifyRepo) CreateChannel(ctx context.Context, ch *model.NotificationChannel) error {
	config := mustJSON(ch.Config)
	events := mustJSON(ch.Events)
	_, err := r.db.ExecContext(ctx, `
INSERT INTO notification_channel (id, seq, name, kind, config, events, enabled, project_id, created_at, updated_at)
VALUES ($1, nextval('notification_channel_seq_num'), $2, $3, $4, $5, $6, $7, $8, $9)`,
		ch.ID, ch.Name, ch.Kind, config, events, ch.Enabled, ch.ProjectID, formatTime(ch.CreatedAt), formatTime(ch.UpdatedAt))
	if err != nil {
		return err
	}
	return r.db.QueryRowContext(ctx, `SELECT seq FROM notification_channel WHERE id = $1`, ch.ID).Scan(&ch.Seq)
}

func (r *NotifyRepo) GetChannel(ctx context.Context, id string) (*model.NotificationChannel, error) {
	rows, err := r.db.QueryContext(ctx, channelSelect+` WHERE id = $1`, id)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanChannel, ErrChannelNotFound)
}

func (r *NotifyRepo) GetChannelBySeq(ctx context.Context, seq int) (*model.NotificationChannel, error) {
	rows, err := r.db.QueryContext(ctx, channelSelect+` WHERE seq = $1`, seq)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanChannel, ErrChannelNotFound)
}

func (r *NotifyRepo) ListChannels(ctx context.Context, projectID string) ([]*model.NotificationChannel, error) {
	q := channelSelect
	args := []any{}
	if projectID != "" {
		q += ` WHERE project_id = '' OR project_id = $1`
		args = append(args, projectID)
	}
	q += ` ORDER BY seq`
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanChannel)
}

func (r *NotifyRepo) ListEnabledChannels(ctx context.Context) ([]*model.NotificationChannel, error) {
	rows, err := r.db.QueryContext(ctx, channelSelect+` WHERE enabled = TRUE ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanChannel)
}

func (r *NotifyRepo) UpdateChannel(ctx context.Context, ch *model.NotificationChannel) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE notification_channel SET name = $1, kind = $2, config = $3, events = $4, enabled = $5, project_id = $6, updated_at = $7
WHERE id = $8`,
		ch.Name, ch.Kind, mustJSON(ch.Config), mustJSON(ch.Events), ch.Enabled, ch.ProjectID, formatTime(ch.UpdatedAt), ch.ID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrChannelNotFound
	}
	return nil
}

func (r *NotifyRepo) DeleteChannel(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM notification_channel WHERE id = $1`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrChannelNotFound
	}
	return nil
}

// DetachChannelProject clears the project binding of the project's channels
// (they become global) when the project is deleted.
func (r *NotifyRepo) DetachChannelProject(ctx context.Context, projectID string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE notification_channel SET project_id = '', updated_at = $1 WHERE project_id = $2`,
		formatTime(nowUTC()), projectID)
	return err
}

func (r *NotifyRepo) GetNotifyCursor(ctx context.Context) (int64, error) {
	var seq int64
	err := r.db.QueryRowContext(ctx, `SELECT last_event_seq FROM notification_state WHERE id = 'notify'`).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return seq, err
}

func (r *NotifyRepo) NotificationDelivered(ctx context.Context, eventSeq int64, channelID, eventType string) (bool, error) {
	var count int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM notification_delivery WHERE event_seq = $1 AND channel_id = $2 AND event_type = $3`, eventSeq, channelID, eventType).Scan(&count)
	return count > 0, err
}

func (r *NotifyRepo) MarkNotificationDelivered(ctx context.Context, eventSeq int64, channelID, eventType string) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO notification_delivery (event_seq, channel_id, event_type, delivered_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT(event_seq, channel_id, event_type) DO NOTHING`, eventSeq, channelID, eventType, formatTime(nowUTC()))
	return err
}

func (r *NotifyRepo) SetNotifyCursor(ctx context.Context, seq int64) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO notification_state (id, last_event_seq) VALUES ('notify', $1)
ON CONFLICT(id) DO UPDATE SET last_event_seq = excluded.last_event_seq`, seq)
	return err
}

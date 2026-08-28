package storage

import (
	"context"
	"database/sql"
	"time"
)

type OutboxEvent struct {
	ID            string     `json:"id"`
	AggregateID   string     `json:"aggregate_id"`
	EventType     string     `json:"event_type"`
	PayloadDigest string     `json:"payload_digest"`
	Payload       []byte     `json:"payload"`
	CreatedAt     time.Time  `json:"created_at"`
	PublishedAt   *time.Time `json:"published_at,omitempty"`
	AttemptCount  int        `json:"attempt_count"`
}

func (s *Store) PendingEvents(ctx context.Context, limit int) ([]OutboxEvent, error) {
	if limit < 1 || limit > 1000 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,aggregate_id,event_type,payload_digest,payload,created_at,published_at,attempt_count FROM outbox_events WHERE published_at IS NULL ORDER BY created_at,id LIMIT ?`, limit)
	if err != nil {
		return nil, translateDB(err, "list pending outbox events")
	}
	defer rows.Close()
	var result []OutboxEvent
	for rows.Next() {
		var value OutboxEvent
		var created string
		var published sql.NullString
		if err := rows.Scan(&value.ID, &value.AggregateID, &value.EventType, &value.PayloadDigest,
			&value.Payload, &created, &published, &value.AttemptCount); err != nil {
			return nil, translateDB(err, "scan outbox event")
		}
		value.CreatedAt, err = parseTime(created)
		if err != nil {
			return nil, err
		}
		if published.Valid {
			parsed, err := parseTime(published.String)
			if err != nil {
				return nil, err
			}
			value.PublishedAt = &parsed
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func (s *Store) MarkEventPublished(ctx context.Context, eventID string, now time.Time) (bool, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE outbox_events SET published_at=?,attempt_count=attempt_count+1 WHERE id=? AND published_at IS NULL`, timeText(now), eventID)
	if err != nil {
		return false, translateDB(err, "acknowledge outbox event")
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, translateDB(err, "inspect outbox acknowledgement")
	}
	return count == 1, nil
}

func (s *Store) MarkEventFailed(ctx context.Context, eventID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE outbox_events SET attempt_count=attempt_count+1 WHERE id=? AND published_at IS NULL`, eventID)
	return translateDB(err, "record outbox delivery failure")
}

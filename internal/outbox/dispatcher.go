package outbox

import (
	"context"
	"fmt"
	"time"

	"seed-germination-roll-audit/internal/clock"
	"seed-germination-roll-audit/internal/storage"
)

type Publisher interface {
	Publish(ctx context.Context, eventID, eventType string, payload []byte) error
}

type EventStore interface {
	PendingEvents(ctx context.Context, limit int) ([]storage.OutboxEvent, error)
	MarkEventPublished(ctx context.Context, eventID string, now time.Time) (bool, error)
	MarkEventFailed(ctx context.Context, eventID string) error
}

// Dispatcher safely resumes unpublished conclusion events after every restart.
type Dispatcher struct {
	Store     EventStore
	Clock     clock.Clock
	Publisher Publisher
	BatchSize int
}

func (d Dispatcher) Drain(ctx context.Context) (int, error) {
	if d.Store == nil || d.Clock == nil || d.Publisher == nil {
		return 0, fmt.Errorf("outbox dispatcher is not configured")
	}
	limit := d.BatchSize
	if limit < 1 {
		limit = 100
	}
	events, err := d.Store.PendingEvents(ctx, limit)
	if err != nil {
		return 0, err
	}
	published := 0
	for _, event := range events {
		if err := d.Publisher.Publish(ctx, event.ID, event.EventType, append([]byte(nil), event.Payload...)); err != nil {
			_ = d.Store.MarkEventFailed(ctx, event.ID)
			return published, fmt.Errorf("publish outbox event %s: %w", event.ID, err)
		}
		acknowledged, err := d.Store.MarkEventPublished(ctx, event.ID, d.Clock.Now())
		if err != nil {
			return published, err
		}
		if acknowledged {
			published++
		}
	}
	return published, nil
}

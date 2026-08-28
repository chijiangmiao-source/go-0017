package outbox

import (
	"context"
	"encoding/json"
	"io"
	"sync"
)

type PublishedEvent struct {
	ID      string          `json:"id"`
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

// RecordingPublisher models a downstream receiver that deduplicates stable event IDs.
type RecordingPublisher struct {
	mu      sync.Mutex
	seen    map[string]bool
	events  []PublishedEvent
	Failure error
}

func NewRecordingPublisher() *RecordingPublisher {
	return &RecordingPublisher{seen: make(map[string]bool)}
}

func (p *RecordingPublisher) Publish(_ context.Context, eventID, eventType string, payload []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Failure != nil {
		return p.Failure
	}
	if p.seen[eventID] {
		return nil
	}
	p.seen[eventID] = true
	p.events = append(p.events, PublishedEvent{ID: eventID, Type: eventType, Payload: append([]byte(nil), payload...)})
	return nil
}

func (p *RecordingPublisher) Events() []PublishedEvent {
	p.mu.Lock()
	defer p.mu.Unlock()
	result := make([]PublishedEvent, len(p.events))
	copy(result, p.events)
	return result
}

// JSONPublisher is the server's local sink; each line includes the stable event ID.
type JSONPublisher struct {
	Writer io.Writer
	mu     sync.Mutex
}

func (p *JSONPublisher) Publish(_ context.Context, eventID, eventType string, payload []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return json.NewEncoder(p.Writer).Encode(PublishedEvent{ID: eventID, Type: eventType, Payload: append([]byte(nil), payload...)})
}

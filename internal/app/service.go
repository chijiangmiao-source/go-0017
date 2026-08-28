package app

import (
	"context"
	"sort"

	"seed-germination-roll-audit/internal/batch"
	"seed-germination-roll-audit/internal/clock"
	"seed-germination-roll-audit/internal/grading"
	"seed-germination-roll-audit/internal/observation"
	"seed-germination-roll-audit/internal/protocol"
)

type Service struct {
	store  Store
	clock  clock.Clock
	engine grading.Engine
}

func New(store Store, timeSource clock.Clock) *Service {
	return &Service{store: store, clock: timeSource, engine: grading.Engine{}}
}

type BatchView struct {
	Batch              batch.Batch        `json:"batch"`
	ObservedReplicates []int              `json:"observed_replicates"`
	MissingReplicates  []int              `json:"missing_replicates"`
	Actions            []string           `json:"actions"`
	Transitions        []batch.Transition `json:"transitions"`
}

func (s *Service) Ready(ctx context.Context) error { return s.store.Ready(ctx) }

func (s *Service) RegisterProtocol(ctx context.Context, raw []byte, idempotencyKey string) (protocol.Version, error) {
	value, err := protocol.Parse(raw)
	if err != nil {
		return protocol.Version{}, err
	}
	return s.store.CreateProtocolIdempotent(ctx, value, idempotencyKey, s.clock.Now())
}

func (s *Service) CreateBatch(ctx context.Context, command batch.CreateCommand, idempotencyKey string) (batch.Batch, error) {
	return s.store.CreateBatchIdempotent(ctx, command, idempotencyKey, s.clock.Now())
}

func (s *Service) Batch(ctx context.Context, id string) (BatchView, error) {
	value, err := s.store.GetBatch(ctx, id)
	if err != nil {
		return BatchView{}, err
	}
	rule, err := s.store.GetProtocol(ctx, value.ProtocolVersionID)
	if err != nil {
		return BatchView{}, err
	}
	observed, err := s.store.ObservedReplicates(ctx, id)
	if err != nil {
		return BatchView{}, err
	}
	transitions, err := s.store.ListTransitions(ctx, id)
	if err != nil {
		return BatchView{}, err
	}
	view := BatchView{Batch: value, ObservedReplicates: observed,
		MissingReplicates: batch.Missing(rule.Document.RequiredReplicates, observed),
		Actions:           batch.Actions(value.State, s.clock.Now().Before(value.DeadlineAt)), Transitions: transitions}
	sort.Ints(view.ObservedReplicates)
	return view, nil
}

func (s *Service) SubmitObservation(ctx context.Context, command observation.SubmitCommand) (observation.SubmitResult, error) {
	return s.store.SubmitObservation(ctx, command, s.clock.Now())
}

func (s *Service) CurrentObservations(ctx context.Context, batchID string) ([]observation.Version, error) {
	return s.store.ListCurrentObservations(ctx, batchID)
}

func (s *Service) ObservationHistory(ctx context.Context, batchID string) ([]observation.Version, error) {
	return s.store.ListObservationHistory(ctx, batchID)
}

func (s *Service) EvaluateDeadline(ctx context.Context, batchID, actorID, idempotencyKey string) (batch.DeadlineResult, error) {
	return s.store.EvaluateDeadlineIdempotent(ctx, batchID, actorID, idempotencyKey, s.clock.Now())
}

func (s *Service) Transition(ctx context.Context, command batch.TransitionCommand) (batch.Batch, error) {
	return s.store.TransitionBatch(ctx, command, s.clock.Now())
}

func (s *Service) Freeze(ctx context.Context, command batch.FreezeCommand) (grading.Snapshot, error) {
	return s.store.FreezeBatch(ctx, command, s.clock.Now())
}

func (s *Service) Snapshot(ctx context.Context, batchID string) (grading.Snapshot, error) {
	return s.store.GetSnapshot(ctx, batchID)
}

func (s *Service) Grade(ctx context.Context, command grading.Command) (grading.Conclusion, error) {
	return s.store.GradeBatch(ctx, command, s.engine, s.clock.Now())
}

func (s *Service) Conclusion(ctx context.Context, batchID string) (grading.Result, error) {
	return s.store.GetConclusion(ctx, batchID)
}

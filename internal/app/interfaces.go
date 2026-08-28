package app

import (
	"context"
	"time"

	"seed-germination-roll-audit/internal/batch"
	"seed-germination-roll-audit/internal/grading"
	"seed-germination-roll-audit/internal/observation"
	"seed-germination-roll-audit/internal/protocol"
)

// Store names every durable capability used by the runnable workflow.
type Store interface {
	Ready(context.Context) error
	CreateProtocolIdempotent(context.Context, protocol.Version, string, time.Time) (protocol.Version, error)
	GetProtocol(context.Context, string) (protocol.Version, error)
	CreateBatchIdempotent(context.Context, batch.CreateCommand, string, time.Time) (batch.Batch, error)
	GetBatch(context.Context, string) (batch.Batch, error)
	ObservedReplicates(context.Context, string) ([]int, error)
	ListTransitions(context.Context, string) ([]batch.Transition, error)
	SubmitObservation(context.Context, observation.SubmitCommand, time.Time) (observation.SubmitResult, error)
	ListCurrentObservations(context.Context, string) ([]observation.Version, error)
	ListObservationHistory(context.Context, string) ([]observation.Version, error)
	EvaluateDeadlineIdempotent(context.Context, string, string, string, time.Time) (batch.DeadlineResult, error)
	TransitionBatch(context.Context, batch.TransitionCommand, time.Time) (batch.Batch, error)
	FreezeBatch(context.Context, batch.FreezeCommand, time.Time) (grading.Snapshot, error)
	GetSnapshot(context.Context, string) (grading.Snapshot, error)
	GradeBatch(context.Context, grading.Command, grading.Engine, time.Time) (grading.Conclusion, error)
	GetConclusion(context.Context, string) (grading.Result, error)
}

package storage

import (
	"context"
	"database/sql"
	"time"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/batch"
)

// EvaluateDeadline advances an incomplete collecting batch only through injected time.
func (s *Store) EvaluateDeadline(ctx context.Context, batchID, actorID string, now time.Time) (batch.DeadlineResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return batch.DeadlineResult{}, translateDB(err, "begin deadline evaluation")
	}
	defer rollback(tx)
	result, err := evaluateDeadlineTx(ctx, tx, batchID, actorID, now)
	if err != nil {
		return batch.DeadlineResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return batch.DeadlineResult{}, translateDB(err, "commit deadline evaluation")
	}
	return result, nil
}

// EvaluateDeadlineIdempotent persists the exact result together with any deadline transition.
func (s *Store) EvaluateDeadlineIdempotent(ctx context.Context, batchID, actorID, key string, now time.Time) (batch.DeadlineResult, error) {
	if key == "" {
		return batch.DeadlineResult{}, apperr.Field("Idempotency-Key", "idempotency key is required")
	}
	requestDigest, _, err := digestJSON(struct {
		BatchID string `json:"batch_id"`
		ActorID string `json:"actor_id"`
	}{batchID, actorID})
	if err != nil {
		return batch.DeadlineResult{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return batch.DeadlineResult{}, translateDB(err, "begin idempotent deadline evaluation")
	}
	defer rollback(tx)
	var replay batch.DeadlineResult
	scope := "evaluate-deadline:" + batchID
	if found, err := loadCommandReplay(ctx, tx, scope, key, requestDigest, &replay); err != nil {
		return batch.DeadlineResult{}, err
	} else if found {
		if err := tx.Commit(); err != nil {
			return batch.DeadlineResult{}, translateDB(err, "finish deadline replay")
		}
		return replay, nil
	}
	result, err := evaluateDeadlineTx(ctx, tx, batchID, actorID, now)
	if err != nil {
		return batch.DeadlineResult{}, err
	}
	if err := saveCommandReplay(ctx, tx, scope, key, requestDigest, batchID, 200, result, now); err != nil {
		return batch.DeadlineResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return batch.DeadlineResult{}, translateDB(err, "commit idempotent deadline evaluation")
	}
	return result, nil
}

func evaluateDeadlineTx(ctx context.Context, tx *sql.Tx, batchID, actorID string, now time.Time) (batch.DeadlineResult, error) {
	current, err := getBatchTx(ctx, tx, batchID)
	if err != nil {
		return batch.DeadlineResult{}, err
	}
	rule, err := getProtocolTx(ctx, tx, current.ProtocolVersionID)
	if err != nil {
		return batch.DeadlineResult{}, apperr.New(apperr.ProtocolUnavailable, "batch protocol is unavailable")
	}
	observed, err := observedReplicatesTx(ctx, tx, batchID)
	if err != nil {
		return batch.DeadlineResult{}, err
	}
	missing := batch.Missing(rule.Document.RequiredReplicates, observed)
	result := batch.DeadlineResult{Batch: current, MissingReplicates: missing}
	if current.State != batch.Collecting || now.Before(current.DeadlineAt) {
		return result, nil
	}
	reason := "deadline reached"
	newVersion := current.Version + 1
	update, err := tx.ExecContext(ctx, `UPDATE batches SET state=?,version=?,review_reason=?,updated_at=? WHERE id=? AND state=? AND version=?`,
		batch.Review, newVersion, reason, timeText(now), batchID, batch.Collecting, current.Version)
	if err != nil {
		return batch.DeadlineResult{}, translateDB(err, "advance batch at deadline")
	}
	if err := requireRows(update, 1); err != nil {
		return batch.DeadlineResult{}, err
	}
	if actorID == "" {
		actorID = "system"
	}
	if err := insertTransition(ctx, tx, batch.Transition{BatchID: batchID, FromState: batch.Collecting,
		ToState: batch.Review, BatchVersion: newVersion, ActorID: actorID, Reason: reason,
		TriggerKind: "deadline", OccurredAt: now.UTC()}); err != nil {
		return batch.DeadlineResult{}, err
	}
	current.State, current.Version, current.ReviewReason, current.UpdatedAt = batch.Review, newVersion, reason, now.UTC()
	result.Batch, result.Triggered = current, true
	return result, nil
}

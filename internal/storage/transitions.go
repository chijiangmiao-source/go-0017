package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/batch"
)

func (s *Store) TransitionBatch(ctx context.Context, command batch.TransitionCommand, now time.Time) (batch.Batch, error) {
	if command.IdempotencyKey == "" {
		return batch.Batch{}, apperr.Field("Idempotency-Key", "idempotency key is required")
	}
	if command.BatchID == "" || command.ActorID == "" {
		return batch.Batch{}, apperr.New(apperr.ValidationFailed, "batch and actor are required")
	}
	if command.TargetState == batch.Frozen {
		return batch.Batch{}, apperr.New(apperr.InvalidStateTransition, "freeze must use the snapshot workflow")
	}
	scope := "transition:" + command.BatchID
	digest, _, err := digestJSON(command)
	if err != nil {
		return batch.Batch{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return batch.Batch{}, translateDB(err, "begin transition transaction")
	}
	defer rollback(tx)
	var storedDigest string
	var body []byte
	err = tx.QueryRowContext(ctx, `SELECT request_digest,response_body FROM idempotency_records WHERE scope=? AND idempotency_key=?`, scope, command.IdempotencyKey).Scan(&storedDigest, &body)
	if err == nil {
		if storedDigest != digest {
			return batch.Batch{}, apperr.New(apperr.IdempotencyKeyReused, "idempotency key was used with a different transition")
		}
		var replay batch.Batch
		if err := unmarshal(body, &replay); err != nil {
			return batch.Batch{}, err
		}
		if err := tx.Commit(); err != nil {
			return batch.Batch{}, translateDB(err, "finish transition replay")
		}
		return replay, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return batch.Batch{}, translateDB(err, "load transition idempotency")
	}
	current, err := getBatchTx(ctx, tx, command.BatchID)
	if err != nil {
		return batch.Batch{}, err
	}
	if command.ExpectedBatchVersion != current.Version {
		return batch.Batch{}, apperr.Conflict(command.ExpectedBatchVersion, current.Version)
	}
	if err := batch.ValidateTransition(current, command.TargetState, command.ActorRole, command.Reason, now); err != nil {
		return batch.Batch{}, err
	}
	newVersion := current.Version + 1
	update, err := tx.ExecContext(ctx, `UPDATE batches SET state=?,version=?,review_reason=?,updated_at=? WHERE id=? AND state=? AND version=?`,
		command.TargetState, newVersion, command.Reason, timeText(now), command.BatchID, current.State, current.Version)
	if err != nil {
		return batch.Batch{}, translateDB(err, "change batch state")
	}
	if err := requireRows(update, 1); err != nil {
		return batch.Batch{}, err
	}
	if err := insertTransition(ctx, tx, batch.Transition{BatchID: current.ID, FromState: current.State,
		ToState: command.TargetState, BatchVersion: newVersion, ActorID: command.ActorID,
		Reason: command.Reason, TriggerKind: "manual", OccurredAt: now.UTC()}); err != nil {
		return batch.Batch{}, err
	}
	current.State, current.Version, current.ReviewReason, current.UpdatedAt = command.TargetState, newVersion, command.Reason, now.UTC()
	encoded, err := marshal(current)
	if err != nil {
		return batch.Batch{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO idempotency_records(scope,idempotency_key,request_digest,response_status,response_body,resource_id,created_at) VALUES(?,?,?,?,?,?,?)`,
		scope, command.IdempotencyKey, digest, 200, encoded, current.ID, timeText(now))
	if err != nil {
		return batch.Batch{}, translateDB(err, "record transition idempotency")
	}
	if err := tx.Commit(); err != nil {
		return batch.Batch{}, translateDB(err, "commit transition")
	}
	return current, nil
}

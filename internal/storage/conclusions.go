package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/batch"
	"seed-germination-roll-audit/internal/grading"
)

func (s *Store) GradeBatch(ctx context.Context, command grading.Command, engine grading.Engine, now time.Time) (grading.Conclusion, error) {
	if command.IdempotencyKey == "" {
		return grading.Conclusion{}, apperr.Field("Idempotency-Key", "idempotency key is required")
	}
	if command.ActorID == "" {
		return grading.Conclusion{}, apperr.Field("actor_id", "actor is required")
	}
	scope := "grade:" + command.BatchID
	requestDigest, _, err := digestJSON(command)
	if err != nil {
		return grading.Conclusion{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return grading.Conclusion{}, translateDB(err, "begin grading transaction")
	}
	defer rollback(tx)
	if replay, found, err := loadConclusionReplay(ctx, tx, scope, command.IdempotencyKey, requestDigest); err != nil {
		return grading.Conclusion{}, err
	} else if found {
		if err := tx.Commit(); err != nil {
			return grading.Conclusion{}, translateDB(err, "finish grading replay")
		}
		return replay, nil
	}
	current, err := getBatchTx(ctx, tx, command.BatchID)
	if err != nil {
		return grading.Conclusion{}, err
	}
	if existing, found, err := conclusionTx(ctx, tx, command.BatchID); err != nil {
		return grading.Conclusion{}, err
	} else if found {
		if err := persistConclusionReplay(ctx, tx, scope, command.IdempotencyKey, requestDigest, existing, now); err != nil {
			return grading.Conclusion{}, err
		}
		if err := tx.Commit(); err != nil {
			return grading.Conclusion{}, translateDB(err, "commit existing conclusion replay")
		}
		return existing, nil
	}
	if current.State != batch.Frozen {
		return grading.Conclusion{}, apperr.New(apperr.InvalidStateTransition, "only a frozen batch can be graded")
	}
	if command.ExpectedBatchVersion != current.Version {
		return grading.Conclusion{}, apperr.Conflict(command.ExpectedBatchVersion, current.Version)
	}
	snapshot, err := scanSnapshot(tx.QueryRowContext(ctx, `SELECT batch_id,protocol_version_id,protocol_digest,selected_observation_ids,missing_replicates,trigger_kind,canonical_input,input_digest,observations,frozen_at FROM frozen_snapshots WHERE batch_id=?`, command.BatchID))
	if err != nil {
		return grading.Conclusion{}, apperr.New(apperr.GradingUndefined, "frozen snapshot is unavailable")
	}
	rule, err := getProtocolTx(ctx, tx, snapshot.ProtocolVersionID)
	if err != nil {
		return grading.Conclusion{}, apperr.New(apperr.ProtocolUnavailable, "frozen protocol is unavailable")
	}
	value, err := engine.Calculate(snapshot, rule.Document)
	if err != nil {
		return grading.Conclusion{}, err
	}
	value.ID, value.CreatedAt = newID("conclusion"), now.UTC()
	rates, err := marshal(value.ReplicateRates)
	if err != nil {
		return grading.Conclusion{}, err
	}
	reasons, err := marshal(value.RetestReasons)
	if err != nil {
		return grading.Conclusion{}, err
	}
	trace, err := marshal(value.RoundingTrace)
	if err != nil {
		return grading.Conclusion{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO inspection_conclusions(id,batch_id,protocol_digest,input_digest,total_numerator,total_denominator,germination_rate_scaled,replicate_rates,dispersion_scaled,retest_required,retest_reasons,final_grade,rounding_trace,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID, value.BatchID, value.ProtocolDigest, value.InputDigest, value.TotalNumerator,
		value.TotalDenominator, value.GerminationRateScaled, rates, value.DispersionScaled,
		value.RetestRequired, reasons, value.FinalGrade, trace, timeText(value.CreatedAt))
	if err != nil {
		return grading.Conclusion{}, translateDB(err, "persist immutable conclusion")
	}
	payload, err := marshal(value)
	if err != nil {
		return grading.Conclusion{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO outbox_events(id,aggregate_id,event_type,payload_digest,payload,created_at,attempt_count) VALUES(?,?,?,?,?,?,0)`, value.ID, value.BatchID, "inspection.concluded", sha256Hex(payload), payload, timeText(now))
	if err != nil {
		return grading.Conclusion{}, translateDB(err, "append conclusion outbox event")
	}
	newVersion := current.Version + 1
	update, err := tx.ExecContext(ctx, `UPDATE batches SET state=?,version=?,updated_at=? WHERE id=? AND state=? AND version=?`, batch.Graded, newVersion, timeText(now), current.ID, batch.Frozen, current.Version)
	if err != nil {
		return grading.Conclusion{}, translateDB(err, "mark batch graded")
	}
	if err := requireRows(update, 1); err != nil {
		return grading.Conclusion{}, err
	}
	if err := insertTransition(ctx, tx, batch.Transition{BatchID: current.ID, FromState: batch.Frozen,
		ToState: batch.Graded, BatchVersion: newVersion, ActorID: command.ActorID,
		Reason: "grading completed", TriggerKind: "grading", OccurredAt: now.UTC()}); err != nil {
		return grading.Conclusion{}, err
	}
	if err := persistConclusionReplay(ctx, tx, scope, command.IdempotencyKey, requestDigest, value, now); err != nil {
		return grading.Conclusion{}, err
	}
	if err := tx.Commit(); err != nil {
		return grading.Conclusion{}, translateDB(err, "commit grading transaction")
	}
	return value, nil
}

func persistConclusionReplay(ctx context.Context, tx *sql.Tx, scope, key, digest string, value grading.Conclusion, now time.Time) error {
	response, err := marshal(value)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO idempotency_records(scope,idempotency_key,request_digest,response_status,response_body,resource_id,created_at) VALUES(?,?,?,?,?,?,?)`, scope, key, digest, 200, response, value.ID, timeText(now))
	return translateDB(err, "record grading idempotency")
}

func loadConclusionReplay(ctx context.Context, tx *sql.Tx, scope, key, digest string) (grading.Conclusion, bool, error) {
	var storedDigest string
	var response []byte
	err := tx.QueryRowContext(ctx, `SELECT request_digest,response_body FROM idempotency_records WHERE scope=? AND idempotency_key=?`, scope, key).Scan(&storedDigest, &response)
	if errors.Is(err, sql.ErrNoRows) {
		return grading.Conclusion{}, false, nil
	}
	if err != nil {
		return grading.Conclusion{}, false, translateDB(err, "load grading idempotency")
	}
	if storedDigest != digest {
		return grading.Conclusion{}, false, apperr.New(apperr.IdempotencyKeyReused, "idempotency key was used with different grading input")
	}
	var value grading.Conclusion
	if err := unmarshal(response, &value); err != nil {
		return grading.Conclusion{}, false, err
	}
	return value, true, nil
}

func conclusionTx(ctx context.Context, tx *sql.Tx, batchID string) (grading.Conclusion, bool, error) {
	value, err := scanConclusion(tx.QueryRowContext(ctx, conclusionSelect+` WHERE batch_id=?`, batchID))
	if apperr.IsCode(err, apperr.NotFound) {
		return grading.Conclusion{}, false, nil
	}
	return value, err == nil, err
}

func (s *Store) GetConclusion(ctx context.Context, batchID string) (grading.Result, error) {
	value, err := scanConclusion(s.db.QueryRowContext(ctx, conclusionSelect+` WHERE batch_id=?`, batchID))
	if err != nil {
		return grading.Result{}, err
	}
	var published sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT published_at FROM outbox_events WHERE id=?`, value.ID).Scan(&published); err != nil {
		return grading.Result{}, noRows(err, "conclusion outbox event")
	}
	return grading.Result{Conclusion: value, Published: published.Valid}, nil
}

const conclusionSelect = `SELECT id,batch_id,protocol_digest,input_digest,total_numerator,total_denominator,germination_rate_scaled,replicate_rates,dispersion_scaled,retest_required,retest_reasons,final_grade,rounding_trace,created_at FROM inspection_conclusions`

func scanConclusion(row rowScanner) (grading.Conclusion, error) {
	var value grading.Conclusion
	var rates, reasons, trace []byte
	var created string
	if err := row.Scan(&value.ID, &value.BatchID, &value.ProtocolDigest, &value.InputDigest,
		&value.TotalNumerator, &value.TotalDenominator, &value.GerminationRateScaled, &rates,
		&value.DispersionScaled, &value.RetestRequired, &reasons, &value.FinalGrade, &trace, &created); err != nil {
		return grading.Conclusion{}, noRows(err, "conclusion")
	}
	if err := unmarshal(rates, &value.ReplicateRates); err != nil {
		return grading.Conclusion{}, err
	}
	if err := unmarshal(reasons, &value.RetestReasons); err != nil {
		return grading.Conclusion{}, err
	}
	if err := unmarshal(trace, &value.RoundingTrace); err != nil {
		return grading.Conclusion{}, err
	}
	var err error
	value.CreatedAt, err = parseTime(created)
	return value, err
}

func (s *Store) ConclusionCount(ctx context.Context, batchID string) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM inspection_conclusions WHERE batch_id=?`, batchID).Scan(&count); err != nil {
		return 0, translateDB(err, "count conclusions")
	}
	return count, nil
}

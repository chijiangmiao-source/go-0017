package storage

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strconv"
	"time"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/batch"
	"seed-germination-roll-audit/internal/observation"
)

func (s *Store) SubmitObservation(ctx context.Context, command observation.SubmitCommand, now time.Time) (observation.SubmitResult, error) {
	if command.IdempotencyKey == "" {
		return observation.SubmitResult{}, apperr.Field("Idempotency-Key", "idempotency key is required")
	}
	if command.BatchID == "" || command.ReplicateNo < 1 || command.InspectorID == "" {
		return observation.SubmitResult{}, apperr.New(apperr.ValidationFailed, "batch, replicate, and inspector are required")
	}
	scope := "observation:" + command.BatchID + ":" + strconv.Itoa(command.ReplicateNo)
	requestDigest, _, err := digestJSON(command)
	if err != nil {
		return observation.SubmitResult{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return observation.SubmitResult{}, translateDB(err, "begin observation transaction")
	}
	defer rollback(tx)
	if replay, found, err := loadObservationReplay(ctx, tx, scope, command.IdempotencyKey, requestDigest); err != nil {
		return observation.SubmitResult{}, err
	} else if found {
		if err := tx.Commit(); err != nil {
			return observation.SubmitResult{}, translateDB(err, "finish observation replay")
		}
		return replay, nil
	}
	currentBatch, err := getBatchTx(ctx, tx, command.BatchID)
	if err != nil {
		return observation.SubmitResult{}, err
	}
	if command.ExpectedBatchVersion != currentBatch.Version {
		return observation.SubmitResult{}, apperr.Conflict(command.ExpectedBatchVersion, currentBatch.Version)
	}
	ruleVersion, err := getProtocolTx(ctx, tx, currentBatch.ProtocolVersionID)
	if err != nil {
		return observation.SubmitResult{}, apperr.New(apperr.ProtocolUnavailable, "batch protocol snapshot is unavailable")
	}
	if err := observation.Validate(command, currentBatch, ruleVersion.Document); err != nil {
		return observation.SubmitResult{}, err
	}
	if !now.Before(currentBatch.DeadlineAt) {
		return observation.SubmitResult{}, apperr.New(apperr.LateRevision, "observation deadline has passed")
	}
	currentObservation, exists, err := currentObservationTx(ctx, tx, command.BatchID, command.ReplicateNo)
	if err != nil {
		return observation.SubmitResult{}, err
	}
	if !exists && command.ExpectedObservationVersion != 0 {
		return observation.SubmitResult{}, apperr.Conflict(command.ExpectedObservationVersion, 0)
	}
	if exists && command.ExpectedObservationVersion != currentObservation.Version {
		return observation.SubmitResult{}, apperr.Conflict(command.ExpectedObservationVersion, currentObservation.Version)
	}
	value := observation.Version{
		ID: newID("observation"), BatchID: command.BatchID, ReplicateNo: command.ReplicateNo,
		Version: 1, ObservationDay: command.ObservationDay, Counts: command.Counts,
		InspectorID: command.InspectorID, RevisionReason: command.RevisionReason, CreatedAt: now.UTC(),
	}
	if exists {
		value.Version = currentObservation.Version + 1
		value.SupersedesID = currentObservation.ID
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO observation_versions(id,batch_id,replicate_no,version,
		observation_day,normal_count,abnormal_count,hard_count,rotten_count,ungerminated_count,
		inspector_id,revision_reason,supersedes_id,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID, value.BatchID, value.ReplicateNo, value.Version, value.ObservationDay,
		value.Counts.Normal, value.Counts.Abnormal, value.Counts.Hard, value.Counts.Rotten,
		value.Counts.Ungerminated, value.InspectorID, value.RevisionReason, nullable(value.SupersedesID), timeText(value.CreatedAt))
	if err != nil {
		return observation.SubmitResult{}, translateDB(err, "append observation version")
	}
	observed, err := observedReplicatesTx(ctx, tx, command.BatchID)
	if err != nil {
		return observation.SubmitResult{}, err
	}
	missing := batch.Missing(ruleVersion.Document.RequiredReplicates, observed)
	targetState, reason := batch.Collecting, ""
	if len(missing) == 0 {
		targetState, reason = batch.Review, "all required replicates received"
	}
	newBatchVersion := currentBatch.Version
	if targetState == batch.Review {
		newBatchVersion++
	}
	update, err := tx.ExecContext(ctx, `UPDATE batches SET state=?,version=?,review_reason=?,updated_at=?
		WHERE id=? AND version=? AND state=?`, targetState, newBatchVersion, reason, timeText(now),
		command.BatchID, currentBatch.Version, currentBatch.State)
	if err != nil {
		return observation.SubmitResult{}, translateDB(err, "advance batch after observation")
	}
	if err := requireRows(update, 1); err != nil {
		return observation.SubmitResult{}, err
	}
	if targetState == batch.Review {
		if err := insertTransition(ctx, tx, batch.Transition{BatchID: command.BatchID, FromState: batch.Collecting,
			ToState: batch.Review, BatchVersion: newBatchVersion, ActorID: "system", Reason: reason,
			TriggerKind: "complete", OccurredAt: now.UTC()}); err != nil {
			return observation.SubmitResult{}, err
		}
	}
	result := observation.SubmitResult{Observation: value, BatchVersion: newBatchVersion, BatchState: string(targetState)}
	response, err := marshal(result)
	if err != nil {
		return observation.SubmitResult{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO idempotency_records(scope,idempotency_key,request_digest,
		response_status,response_body,resource_id,created_at) VALUES(?,?,?,?,?,?,?)`, scope,
		command.IdempotencyKey, requestDigest, 200, response, value.ID, timeText(now))
	if err != nil {
		return observation.SubmitResult{}, translateDB(err, "record observation idempotency")
	}
	if err := tx.Commit(); err != nil {
		return observation.SubmitResult{}, translateDB(err, "commit observation transaction")
	}
	return result, nil
}

func loadObservationReplay(ctx context.Context, tx *sql.Tx, scope, key, digest string) (observation.SubmitResult, bool, error) {
	var storedDigest string
	var body []byte
	err := tx.QueryRowContext(ctx, `SELECT request_digest,response_body FROM idempotency_records WHERE scope=? AND idempotency_key=?`, scope, key).Scan(&storedDigest, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return observation.SubmitResult{}, false, nil
	}
	if err != nil {
		return observation.SubmitResult{}, false, translateDB(err, "load observation idempotency")
	}
	if storedDigest != digest {
		return observation.SubmitResult{}, false, apperr.New(apperr.IdempotencyKeyReused, "idempotency key was used with a different request")
	}
	var result observation.SubmitResult
	if err := unmarshal(body, &result); err != nil {
		return observation.SubmitResult{}, false, err
	}
	return result, true, nil
}

func currentObservationTx(ctx context.Context, tx *sql.Tx, batchID string, replicate int) (observation.Version, bool, error) {
	value, err := scanObservation(tx.QueryRowContext(ctx, observationSelect+` WHERE batch_id=? AND replicate_no=? ORDER BY version DESC LIMIT 1`, batchID, replicate))
	if apperr.IsCode(err, apperr.NotFound) {
		return observation.Version{}, false, nil
	}
	return value, err == nil, err
}

func observedReplicatesTx(ctx context.Context, tx *sql.Tx, batchID string) ([]int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT replicate_no FROM observation_versions WHERE batch_id=? ORDER BY replicate_no`, batchID)
	if err != nil {
		return nil, translateDB(err, "load observed replicates")
	}
	defer rows.Close()
	var result []int
	for rows.Next() {
		var replicate int
		if err := rows.Scan(&replicate); err != nil {
			return nil, translateDB(err, "scan observed replicate")
		}
		result = append(result, replicate)
	}
	return result, rows.Err()
}

const observationSelect = `SELECT id,batch_id,replicate_no,version,observation_day,normal_count,
	abnormal_count,hard_count,rotten_count,ungerminated_count,inspector_id,revision_reason,
	COALESCE(supersedes_id,''),created_at FROM observation_versions`

func scanObservation(row rowScanner) (observation.Version, error) {
	var value observation.Version
	var created string
	if err := row.Scan(&value.ID, &value.BatchID, &value.ReplicateNo, &value.Version,
		&value.ObservationDay, &value.Counts.Normal, &value.Counts.Abnormal, &value.Counts.Hard,
		&value.Counts.Rotten, &value.Counts.Ungerminated, &value.InspectorID,
		&value.RevisionReason, &value.SupersedesID, &created); err != nil {
		return observation.Version{}, noRows(err, "observation")
	}
	var err error
	value.CreatedAt, err = parseTime(created)
	return value, err
}

func (s *Store) ListCurrentObservations(ctx context.Context, batchID string) ([]observation.Version, error) {
	rows, err := s.db.QueryContext(ctx, observationSelect+` o WHERE batch_id=? AND version=(SELECT MAX(version)
		FROM observation_versions i WHERE i.batch_id=o.batch_id AND i.replicate_no=o.replicate_no) ORDER BY replicate_no`, batchID)
	if err != nil {
		return nil, translateDB(err, "list current observations")
	}
	return scanObservations(rows)
}

func (s *Store) ListObservationHistory(ctx context.Context, batchID string) ([]observation.Version, error) {
	rows, err := s.db.QueryContext(ctx, observationSelect+` WHERE batch_id=? ORDER BY replicate_no,version`, batchID)
	if err != nil {
		return nil, translateDB(err, "list observation history")
	}
	return scanObservations(rows)
}

func scanObservations(rows *sql.Rows) ([]observation.Version, error) {
	defer rows.Close()
	var result []observation.Version
	for rows.Next() {
		value, err := scanObservation(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].ReplicateNo == result[j].ReplicateNo {
			return result[i].Version < result[j].Version
		}
		return result[i].ReplicateNo < result[j].ReplicateNo
	})
	return result, rows.Err()
}

func (s *Store) ObservationCount(ctx context.Context, batchID string) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM observation_versions WHERE batch_id=?`, batchID).Scan(&count); err != nil {
		return 0, translateDB(err, "count observations")
	}
	return count, nil
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

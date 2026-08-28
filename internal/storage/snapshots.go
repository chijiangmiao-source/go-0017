package storage

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"time"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/batch"
	"seed-germination-roll-audit/internal/grading"
	"seed-germination-roll-audit/internal/observation"
)

type canonicalFrozenInput struct {
	BatchID           string                      `json:"batch_id"`
	ProtocolVersionID string                      `json:"protocol_version_id"`
	ProtocolDigest    string                      `json:"protocol_digest"`
	MissingReplicates []int                       `json:"missing_replicates"`
	TriggerKind       string                      `json:"trigger_kind"`
	Observations      []grading.FrozenObservation `json:"observations"`
}

func (s *Store) FreezeBatch(ctx context.Context, command batch.FreezeCommand, now time.Time) (grading.Snapshot, error) {
	if command.IdempotencyKey == "" {
		return grading.Snapshot{}, apperr.Field("Idempotency-Key", "idempotency key is required")
	}
	scope := "freeze:" + command.BatchID
	requestDigest, _, err := digestJSON(command)
	if err != nil {
		return grading.Snapshot{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return grading.Snapshot{}, translateDB(err, "begin freeze transaction")
	}
	defer func() {
		if err != nil {
			_ = tx.Commit()
			return
		}
		_ = tx.Rollback()
	}()
	if replay, found, err := loadSnapshotReplay(ctx, tx, scope, command.IdempotencyKey, requestDigest); err != nil {
		return grading.Snapshot{}, err
	} else if found {
		if err := tx.Commit(); err != nil {
			return grading.Snapshot{}, translateDB(err, "finish freeze replay")
		}
		return replay, nil
	}
	current, err := getBatchTx(ctx, tx, command.BatchID)
	if err != nil {
		return grading.Snapshot{}, err
	}
	if command.ExpectedBatchVersion != current.Version {
		return grading.Snapshot{}, apperr.Conflict(command.ExpectedBatchVersion, current.Version)
	}
	rule, err := getProtocolTx(ctx, tx, current.ProtocolVersionID)
	if err != nil {
		return grading.Snapshot{}, apperr.New(apperr.ProtocolUnavailable, "batch protocol is unavailable")
	}
	currentObservations, err := listCurrentObservationsTx(ctx, tx, current.ID)
	if err != nil {
		return grading.Snapshot{}, err
	}
	observed := make([]int, 0, len(currentObservations))
	frozen := make([]grading.FrozenObservation, 0, len(currentObservations))
	selected := make([]string, 0, len(currentObservations))
	for _, value := range currentObservations {
		observed = append(observed, value.ReplicateNo)
		selected = append(selected, value.ID)
		frozen = append(frozen, grading.FrozenObservation{ID: value.ID, ReplicateNo: value.ReplicateNo,
			Version: value.Version, ObservationDay: value.ObservationDay, Counts: map[string]int64{
				"normal": value.Counts.Normal, "abnormal": value.Counts.Abnormal, "hard": value.Counts.Hard,
				"rotten": value.Counts.Rotten, "ungerminated": value.Counts.Ungerminated,
			}})
	}
	missing := batch.Missing(rule.Document.RequiredReplicates, observed)
	trigger := "complete"
	if current.ReviewReason == "deadline reached" {
		trigger = "deadline"
	}
	canonical := canonicalFrozenInput{BatchID: current.ID, ProtocolVersionID: current.ProtocolVersionID,
		ProtocolDigest: current.ProtocolDigest, MissingReplicates: missing, TriggerKind: trigger, Observations: frozen}
	inputDigest, canonicalJSON, err := digestJSON(canonical)
	if err != nil {
		return grading.Snapshot{}, err
	}
	value := grading.Snapshot{BatchID: current.ID, ProtocolVersionID: current.ProtocolVersionID,
		ProtocolDigest: current.ProtocolDigest, SelectedObservationIDs: selected, MissingReplicates: missing,
		TriggerKind: trigger, Observations: frozen, CanonicalInput: canonicalJSON, InputDigest: inputDigest, FrozenAt: now.UTC()}
	selectedJSON, err := marshal(selected)
	if err != nil {
		return grading.Snapshot{}, err
	}
	missingJSON, err := marshal(missing)
	if err != nil {
		return grading.Snapshot{}, err
	}
	observationsJSON, err := marshal(frozen)
	if err != nil {
		return grading.Snapshot{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO frozen_snapshots(batch_id,protocol_version_id,protocol_digest,
		selected_observation_ids,missing_replicates,trigger_kind,canonical_input,input_digest,observations,frozen_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`, value.BatchID, value.ProtocolVersionID, value.ProtocolDigest,
		selectedJSON, missingJSON, value.TriggerKind, value.CanonicalInput, value.InputDigest, observationsJSON, timeText(value.FrozenAt))
	if err != nil {
		return grading.Snapshot{}, translateDB(err, "persist frozen snapshot")
	}
	err = batch.ValidateTransition(current, batch.Frozen, command.ActorRole, command.Reason, now)
	if err != nil {
		return grading.Snapshot{}, err
	}
	newVersion := current.Version + 1
	update, err := tx.ExecContext(ctx, `UPDATE batches SET state=?,version=?,review_reason=?,updated_at=? WHERE id=? AND state=? AND version=?`,
		batch.Frozen, newVersion, command.Reason, timeText(now), current.ID, batch.Review, current.Version)
	if err != nil {
		return grading.Snapshot{}, translateDB(err, "mark batch frozen")
	}
	if err := requireRows(update, 1); err != nil {
		return grading.Snapshot{}, err
	}
	if err := insertTransition(ctx, tx, batch.Transition{BatchID: current.ID, FromState: batch.Review,
		ToState: batch.Frozen, BatchVersion: newVersion, ActorID: command.ActorID, Reason: command.Reason,
		TriggerKind: "manual", OccurredAt: now.UTC()}); err != nil {
		return grading.Snapshot{}, err
	}
	response, err := marshal(value)
	if err != nil {
		return grading.Snapshot{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO idempotency_records(scope,idempotency_key,request_digest,response_status,response_body,resource_id,created_at) VALUES(?,?,?,?,?,?,?)`,
		scope, command.IdempotencyKey, requestDigest, 200, response, current.ID, timeText(now))
	if err != nil {
		return grading.Snapshot{}, translateDB(err, "record freeze idempotency")
	}
	if err := tx.Commit(); err != nil {
		return grading.Snapshot{}, translateDB(err, "commit freeze transaction")
	}
	return value, nil
}

func loadSnapshotReplay(ctx context.Context, tx *sql.Tx, scope, key, digest string) (grading.Snapshot, bool, error) {
	var storedDigest string
	var body []byte
	err := tx.QueryRowContext(ctx, `SELECT request_digest,response_body FROM idempotency_records WHERE scope=? AND idempotency_key=?`, scope, key).Scan(&storedDigest, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return grading.Snapshot{}, false, nil
	}
	if err != nil {
		return grading.Snapshot{}, false, translateDB(err, "load freeze idempotency")
	}
	if storedDigest != digest {
		return grading.Snapshot{}, false, apperr.New(apperr.IdempotencyKeyReused, "idempotency key was used with different freeze input")
	}
	var result grading.Snapshot
	if err := unmarshal(body, &result); err != nil {
		return grading.Snapshot{}, false, err
	}
	return result, true, nil
}

func listCurrentObservationsTx(ctx context.Context, tx *sql.Tx, batchID string) ([]observation.Version, error) {
	rows, err := tx.QueryContext(ctx, observationSelect+` o WHERE batch_id=? AND version=(SELECT MAX(version) FROM observation_versions i WHERE i.batch_id=o.batch_id AND i.replicate_no=o.replicate_no) ORDER BY replicate_no`, batchID)
	if err != nil {
		return nil, translateDB(err, "load observations for freezing")
	}
	return scanObservations(rows)
}

func (s *Store) GetSnapshot(ctx context.Context, batchID string) (grading.Snapshot, error) {
	return scanSnapshot(s.db.QueryRowContext(ctx, `SELECT batch_id,protocol_version_id,protocol_digest,
		selected_observation_ids,missing_replicates,trigger_kind,canonical_input,input_digest,observations,frozen_at
		FROM frozen_snapshots WHERE batch_id=?`, batchID))
}

func scanSnapshot(row rowScanner) (grading.Snapshot, error) {
	var value grading.Snapshot
	var selected, missing, observations []byte
	var frozenAt string
	if err := row.Scan(&value.BatchID, &value.ProtocolVersionID, &value.ProtocolDigest, &selected,
		&missing, &value.TriggerKind, &value.CanonicalInput, &value.InputDigest, &observations, &frozenAt); err != nil {
		return grading.Snapshot{}, noRows(err, "frozen snapshot")
	}
	if err := unmarshal(selected, &value.SelectedObservationIDs); err != nil {
		return grading.Snapshot{}, err
	}
	if err := unmarshal(missing, &value.MissingReplicates); err != nil {
		return grading.Snapshot{}, err
	}
	if err := unmarshal(observations, &value.Observations); err != nil {
		return grading.Snapshot{}, err
	}
	var err error
	value.FrozenAt, err = parseTime(frozenAt)
	sort.Ints(value.MissingReplicates)
	sort.Slice(value.Observations, func(i, j int) bool { return value.Observations[i].ReplicateNo < value.Observations[j].ReplicateNo })
	return value, err
}

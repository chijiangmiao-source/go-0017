package storage

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"time"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/batch"
)

func (s *Store) CreateBatch(ctx context.Context, command batch.CreateCommand, now time.Time) (batch.Batch, error) {
	command, err := normalizeBatchCommand(command, now)
	if err != nil {
		return batch.Batch{}, err
	}
	protocolVersion, err := s.GetProtocol(ctx, command.ProtocolVersionID)
	if err != nil {
		return batch.Batch{}, err
	}
	value := makeBatch(command, protocolVersion.Digest, now)
	if err := insertBatch(ctx, s.db, value); err != nil {
		return batch.Batch{}, err
	}
	return value, nil
}

func normalizeBatchCommand(command batch.CreateCommand, now time.Time) (batch.CreateCommand, error) {
	command.StationCode = strings.TrimSpace(command.StationCode)
	command.SeedLotRef = strings.TrimSpace(command.SeedLotRef)
	if command.StationCode == "" || command.SeedLotRef == "" || command.ProtocolVersionID == "" {
		return batch.CreateCommand{}, apperr.New(apperr.ValidationFailed, "station, seed lot, and protocol version are required")
	}
	if _, err := time.Parse("2006-01-02", command.ScheduledObservationDate); err != nil {
		return batch.CreateCommand{}, apperr.Field("scheduled_observation_date", "date must use YYYY-MM-DD")
	}
	if !command.DeadlineAt.After(now) {
		return batch.CreateCommand{}, apperr.Field("deadline_at", "deadline must be in the future")
	}
	inspectors, err := sortedStrings(command.AuthorizedInspectors)
	if err != nil {
		return batch.CreateCommand{}, err
	}
	if len(inspectors) == 0 {
		return batch.CreateCommand{}, apperr.Field("authorized_inspectors", "at least one inspector is required")
	}
	command.AuthorizedInspectors = inspectors
	command.DeadlineAt = command.DeadlineAt.UTC()
	return command, nil
}

func makeBatch(command batch.CreateCommand, protocolDigest string, now time.Time) batch.Batch {
	return batch.Batch{
		ID: newID("batch"), StationCode: command.StationCode, SeedLotRef: command.SeedLotRef,
		ProtocolVersionID: command.ProtocolVersionID, ProtocolDigest: protocolDigest,
		State: batch.Collecting, Version: 1, AuthorizedInspectors: command.AuthorizedInspectors,
		ScheduledObservationDate: command.ScheduledObservationDate, DeadlineAt: command.DeadlineAt.UTC(),
		CreatedAt: now.UTC(), UpdatedAt: now.UTC(),
	}
}

func insertBatch(ctx context.Context, target executor, value batch.Batch) error {
	encodedInspectors, err := marshal(value.AuthorizedInspectors)
	if err != nil {
		return err
	}
	_, err = target.ExecContext(ctx, `INSERT INTO batches(id,station_code,seed_lot_ref,protocol_version_id,
		protocol_digest,state,version,authorized_inspectors,scheduled_observation_date,deadline_at,
		review_reason,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID, value.StationCode, value.SeedLotRef, value.ProtocolVersionID, value.ProtocolDigest,
		value.State, value.Version, encodedInspectors, value.ScheduledObservationDate,
		timeText(value.DeadlineAt), "", timeText(value.CreatedAt), timeText(value.UpdatedAt))
	if err != nil {
		return translateDB(err, "create batch")
	}
	return nil
}

func (s *Store) GetBatch(ctx context.Context, id string) (batch.Batch, error) {
	return scanBatch(s.db.QueryRowContext(ctx, batchSelect+` WHERE id=?`, id))
}

func getBatchTx(ctx context.Context, tx *sql.Tx, id string) (batch.Batch, error) {
	return scanBatch(tx.QueryRowContext(ctx, batchSelect+` WHERE id=?`, id))
}

const batchSelect = `SELECT id,station_code,seed_lot_ref,protocol_version_id,protocol_digest,state,
	version,authorized_inspectors,scheduled_observation_date,deadline_at,review_reason,created_at,updated_at FROM batches`

func scanBatch(row rowScanner) (batch.Batch, error) {
	var value batch.Batch
	var inspectors []byte
	var deadline, created, updated string
	if err := row.Scan(&value.ID, &value.StationCode, &value.SeedLotRef, &value.ProtocolVersionID,
		&value.ProtocolDigest, &value.State, &value.Version, &inspectors, &value.ScheduledObservationDate,
		&deadline, &value.ReviewReason, &created, &updated); err != nil {
		return batch.Batch{}, noRows(err, "batch")
	}
	if err := unmarshal(inspectors, &value.AuthorizedInspectors); err != nil {
		return batch.Batch{}, err
	}
	var err error
	if value.DeadlineAt, err = parseTime(deadline); err != nil {
		return batch.Batch{}, err
	}
	if value.CreatedAt, err = parseTime(created); err != nil {
		return batch.Batch{}, err
	}
	if value.UpdatedAt, err = parseTime(updated); err != nil {
		return batch.Batch{}, err
	}
	return value, nil
}

func (s *Store) ListTransitions(ctx context.Context, batchID string) ([]batch.Transition, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,batch_id,from_state,to_state,batch_version,
		actor_id,reason,trigger_kind,occurred_at FROM batch_transitions WHERE batch_id=? ORDER BY occurred_at,id`, batchID)
	if err != nil {
		return nil, translateDB(err, "list batch transitions")
	}
	defer rows.Close()
	var result []batch.Transition
	for rows.Next() {
		var value batch.Transition
		var occurred string
		if err := rows.Scan(&value.ID, &value.BatchID, &value.FromState, &value.ToState,
			&value.BatchVersion, &value.ActorID, &value.Reason, &value.TriggerKind, &occurred); err != nil {
			return nil, translateDB(err, "scan batch transition")
		}
		value.OccurredAt, err = parseTime(occurred)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func insertTransition(ctx context.Context, tx *sql.Tx, value batch.Transition) error {
	value.ID = newID("transition")
	_, err := tx.ExecContext(ctx, `INSERT INTO batch_transitions(id,batch_id,from_state,to_state,
		batch_version,actor_id,reason,trigger_kind,occurred_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		value.ID, value.BatchID, value.FromState, value.ToState, value.BatchVersion,
		value.ActorID, value.Reason, value.TriggerKind, timeText(value.OccurredAt))
	return translateDB(err, "append batch transition")
}

func (s *Store) ObservedReplicates(ctx context.Context, batchID string) ([]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT replicate_no FROM observation_versions WHERE batch_id=? ORDER BY replicate_no`, batchID)
	if err != nil {
		return nil, translateDB(err, "list observed replicates")
	}
	defer rows.Close()
	var values []int
	for rows.Next() {
		var value int
		if err := rows.Scan(&value); err != nil {
			return nil, translateDB(err, "scan observed replicate")
		}
		values = append(values, value)
	}
	sort.Ints(values)
	return values, rows.Err()
}

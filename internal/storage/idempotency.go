package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/batch"
	"seed-germination-roll-audit/internal/protocol"
)

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func loadCommandReplay(ctx context.Context, tx *sql.Tx, scope, key, requestDigest string, target any) (bool, error) {
	var storedDigest string
	var response []byte
	err := tx.QueryRowContext(ctx, `SELECT request_digest,response_body FROM idempotency_records WHERE scope=? AND idempotency_key=?`, scope, key).Scan(&storedDigest, &response)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, translateDB(err, "load command idempotency")
	}
	if storedDigest != requestDigest {
		return false, apperr.New(apperr.IdempotencyKeyReused, "idempotency key was used with a different command")
	}
	if err := unmarshal(response, target); err != nil {
		return false, err
	}
	return true, nil
}

func saveCommandReplay(ctx context.Context, tx *sql.Tx, scope, key, requestDigest, resourceID string, status int, response any, now time.Time) error {
	body, err := marshal(response)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO idempotency_records(scope,idempotency_key,request_digest,response_status,response_body,resource_id,created_at) VALUES(?,?,?,?,?,?,?)`,
		scope, key, requestDigest, status, body, resourceID, timeText(now))
	return translateDB(err, "save command idempotency")
}

// CreateProtocolIdempotent atomically stores both the version and its retry response.
func (s *Store) CreateProtocolIdempotent(ctx context.Context, version protocol.Version, key string, now time.Time) (protocol.Version, error) {
	if key == "" {
		return protocol.Version{}, apperr.Field("Idempotency-Key", "idempotency key is required")
	}
	if version.Digest == "" || len(version.NormalizedDocument) == 0 {
		return protocol.Version{}, apperr.New(apperr.ValidationFailed, "protocol must be parsed before persistence")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return protocol.Version{}, translateDB(err, "begin protocol command")
	}
	defer rollback(tx)
	var replay protocol.Version
	if found, err := loadCommandReplay(ctx, tx, "create-protocol", key, version.Digest, &replay); err != nil {
		return protocol.Version{}, err
	} else if found {
		if err := tx.Commit(); err != nil {
			return protocol.Version{}, translateDB(err, "finish protocol replay")
		}
		return replay, nil
	}
	version.ID, version.CreatedAt = newID("protocol"), now.UTC()
	if err := insertProtocol(ctx, tx, version); err != nil {
		return protocol.Version{}, err
	}
	if err := saveCommandReplay(ctx, tx, "create-protocol", key, version.Digest, version.ID, 201, version, now); err != nil {
		return protocol.Version{}, err
	}
	if err := tx.Commit(); err != nil {
		return protocol.Version{}, translateDB(err, "commit protocol command")
	}
	return version, nil
}

// CreateBatchIdempotent prevents concurrent retries from creating duplicate batches.
func (s *Store) CreateBatchIdempotent(ctx context.Context, command batch.CreateCommand, key string, now time.Time) (batch.Batch, error) {
	if key == "" {
		return batch.Batch{}, apperr.Field("Idempotency-Key", "idempotency key is required")
	}
	command, err := normalizeBatchCommand(command, now)
	if err != nil {
		return batch.Batch{}, err
	}
	requestDigest, _, err := digestJSON(command)
	if err != nil {
		return batch.Batch{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return batch.Batch{}, translateDB(err, "begin batch command")
	}
	defer rollback(tx)
	var replay batch.Batch
	if found, err := loadCommandReplay(ctx, tx, "create-batch", key, requestDigest, &replay); err != nil {
		return batch.Batch{}, err
	} else if found {
		if err := tx.Commit(); err != nil {
			return batch.Batch{}, translateDB(err, "finish batch replay")
		}
		return replay, nil
	}
	protocolVersion, err := getProtocolTx(ctx, tx, command.ProtocolVersionID)
	if err != nil {
		return batch.Batch{}, err
	}
	value := makeBatch(command, protocolVersion.Digest, now)
	if err := insertBatch(ctx, tx, value); err != nil {
		return batch.Batch{}, err
	}
	if err := saveCommandReplay(ctx, tx, "create-batch", key, requestDigest, value.ID, 201, value, now); err != nil {
		return batch.Batch{}, err
	}
	if err := tx.Commit(); err != nil {
		return batch.Batch{}, translateDB(err, "commit batch command")
	}
	return value, nil
}

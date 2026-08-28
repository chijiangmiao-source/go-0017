package storage

import (
	"context"
	"database/sql"
	"errors"

	"seed-germination-roll-audit/internal/apperr"
)

// validateStoredDigests refuses readiness when immutable persisted inputs drift.
func (s *Store) validateStoredDigests(ctx context.Context) error {
	protocolRows, err := s.db.QueryContext(ctx, `SELECT id,normalized_document,digest FROM protocol_versions ORDER BY id`)
	if err != nil {
		return translateDB(err, "load protocol digests")
	}
	for protocolRows.Next() {
		var id, expected string
		var normalized []byte
		if err := protocolRows.Scan(&id, &normalized, &expected); err != nil {
			protocolRows.Close()
			return translateDB(err, "scan protocol digest")
		}
		if sha256Hex(normalized) != expected {
			protocolRows.Close()
			return apperr.WithDetails(apperr.PersistenceBusy, "protocol digest validation failed", map[string]any{"protocol_id": id})
		}
	}
	if err := protocolRows.Err(); err != nil {
		protocolRows.Close()
		return translateDB(err, "iterate protocol digests")
	}
	if err := protocolRows.Close(); err != nil {
		return translateDB(err, "close protocol digest rows")
	}
	snapshotRows, err := s.db.QueryContext(ctx, `SELECT batch_id,canonical_input,input_digest FROM frozen_snapshots ORDER BY batch_id`)
	if err != nil {
		return translateDB(err, "load snapshot digests")
	}
	for snapshotRows.Next() {
		var batchID, expected string
		var canonical []byte
		if err := snapshotRows.Scan(&batchID, &canonical, &expected); err != nil {
			snapshotRows.Close()
			return translateDB(err, "scan snapshot digest")
		}
		if sha256Hex(canonical) != expected {
			snapshotRows.Close()
			return apperr.WithDetails(apperr.PersistenceBusy, "frozen input digest validation failed", map[string]any{"batch_id": batchID})
		}
	}
	if err := snapshotRows.Err(); err != nil {
		snapshotRows.Close()
		return translateDB(err, "iterate snapshot digests")
	}
	if err := snapshotRows.Close(); err != nil {
		return translateDB(err, "close snapshot digest rows")
	}
	var inconsistent string
	err = s.db.QueryRowContext(ctx, `SELECT c.batch_id FROM inspection_conclusions c
		JOIN frozen_snapshots f ON f.batch_id=c.batch_id
		WHERE c.protocol_digest<>f.protocol_digest OR c.input_digest<>f.input_digest LIMIT 1`).Scan(&inconsistent)
	if err == nil {
		return apperr.WithDetails(apperr.PersistenceBusy, "conclusion digest validation failed", map[string]any{"batch_id": inconsistent})
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return translateDB(err, "validate conclusion digests")
	}
	return nil
}

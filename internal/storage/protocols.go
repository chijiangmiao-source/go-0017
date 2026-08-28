package storage

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/protocol"
)

func (s *Store) CreateProtocol(ctx context.Context, version protocol.Version, now time.Time) (protocol.Version, error) {
	if version.Digest == "" || len(version.NormalizedDocument) == 0 {
		return protocol.Version{}, apperr.New(apperr.ValidationFailed, "protocol must be parsed before persistence")
	}
	version.ID = newID("protocol")
	version.CreatedAt = now.UTC()
	if err := insertProtocol(ctx, s.db, version); err != nil {
		return protocol.Version{}, err
	}
	return version, nil
}

func insertProtocol(ctx context.Context, target executor, version protocol.Version) error {
	required, err := marshal(version.Document.RequiredReplicates)
	if err != nil {
		return err
	}
	days, err := marshal(version.Document.ObservationDays)
	if err != nil {
		return err
	}
	retest, err := marshal(version.Document.Retest)
	if err != nil {
		return err
	}
	bands, err := marshal(version.Document.GradeBands)
	if err != nil {
		return err
	}
	_, err = target.ExecContext(ctx, `INSERT INTO protocol_versions(
		id,protocol_code,version,effective_from,raw_document,normalized_document,sample_size,
		required_replicates,observation_days,scale,rounding_mode,dispersion_limit,retest_rules,
		grade_bands,digest,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		version.ID, version.Document.ProtocolCode, version.Document.Version, version.Document.EffectiveFrom,
		version.RawDocument, version.NormalizedDocument, version.Document.SampleSizePerReplicate,
		required, days, version.Document.Scale, version.Document.RoundingMode,
		version.Document.DispersionLimit, retest, bands, version.Digest, timeText(version.CreatedAt))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return apperr.New(apperr.VersionConflict, "protocol code and version already exist")
		}
		return translateDB(err, "create protocol version")
	}
	return nil
}

func (s *Store) GetProtocol(ctx context.Context, id string) (protocol.Version, error) {
	return scanProtocol(s.db.QueryRowContext(ctx, `SELECT id,raw_document,normalized_document,digest,created_at FROM protocol_versions WHERE id=?`, id))
}

func getProtocolTx(ctx context.Context, tx *sql.Tx, id string) (protocol.Version, error) {
	return scanProtocol(tx.QueryRowContext(ctx, `SELECT id,raw_document,normalized_document,digest,created_at FROM protocol_versions WHERE id=?`, id))
}

type rowScanner interface{ Scan(dest ...any) error }

func scanProtocol(row rowScanner) (protocol.Version, error) {
	var value protocol.Version
	var created string
	if err := row.Scan(&value.ID, &value.RawDocument, &value.NormalizedDocument, &value.Digest, &created); err != nil {
		return protocol.Version{}, noRows(err, "protocol version")
	}
	if err := unmarshal(value.NormalizedDocument, &value.Document); err != nil {
		return protocol.Version{}, err
	}
	parsed, err := parseTime(created)
	if err != nil {
		return protocol.Version{}, err
	}
	value.CreatedAt = parsed
	return value, nil
}

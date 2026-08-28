package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"seed-germination-roll-audit/internal/apperr"
)

// Store owns the SQLite durability boundary and all transactional workflows.
type Store struct{ db *sql.DB }

func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, apperr.Field("database", "database path is required")
	}
	dsn := "file:" + url.PathEscape(path) + "?_foreign_keys=on&_busy_timeout=5000&_journal_mode=WAL&_synchronous=NORMAL&_txlock=immediate"
	if path == ":memory:" {
		dsn = "file:seed_audit_memory?mode=memory&cache=shared&_foreign_keys=on&_busy_timeout=5000&_txlock=immediate"
	}
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, apperr.Wrap(apperr.PersistenceBusy, "open SQLite database", err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(8)
	store := &Store{db: db}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, apperr.Wrap(apperr.PersistenceBusy, "connect SQLite database", err)
	}
	if err := store.Migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if err := store.CheckIntegrity(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return translateDB(err, "apply database migrations")
	}
	return nil
}

func (s *Store) CheckIntegrity(ctx context.Context) error {
	var result string
	if err := s.db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result); err != nil {
		return translateDB(err, "check database integrity")
	}
	if result != "ok" {
		return apperr.New(apperr.PersistenceBusy, "SQLite integrity check failed")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT b.id FROM batches b JOIN frozen_snapshots f ON f.batch_id=b.id WHERE b.protocol_digest<>f.protocol_digest LIMIT 1`)
	if err != nil {
		return translateDB(err, "validate frozen protocol digests")
	}
	defer rows.Close()
	if rows.Next() {
		return apperr.New(apperr.PersistenceBusy, "frozen snapshot protocol digest mismatch")
	}
	if err := rows.Err(); err != nil {
		return translateDB(err, "scan frozen protocol digests")
	}
	if err := rows.Close(); err != nil {
		return translateDB(err, "close frozen protocol digest check")
	}
	return s.validateStoredDigests(ctx)
}

func (s *Store) Ready(ctx context.Context) error {
	var one int
	if err := s.db.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil {
		return translateDB(err, "readiness query")
	}
	if one != 1 {
		return apperr.New(apperr.PersistenceBusy, "database is not ready")
	}
	return nil
}

func newID(prefix string) string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic("system random source unavailable: " + err.Error())
	}
	return prefix + "_" + hex.EncodeToString(raw[:])
}

func marshal(value any) ([]byte, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, apperr.Wrap(apperr.PersistenceBusy, "encode persistent value", err)
	}
	return encoded, nil
}

func unmarshal(data []byte, target any) error {
	if err := json.Unmarshal(data, target); err != nil {
		return apperr.Wrap(apperr.PersistenceBusy, "decode persistent value", err)
	}
	return nil
}

func timeText(value time.Time) string { return value.UTC().Format(time.RFC3339Nano) }

func parseTime(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, apperr.Wrap(apperr.PersistenceBusy, "decode persistent timestamp", err)
	}
	return parsed, nil
}

func digestJSON(value any) (string, []byte, error) {
	canonical, err := marshal(value)
	if err != nil {
		return "", nil, err
	}
	return sha256Hex(canonical), canonical, nil
}

func sha256Hex(value []byte) string {
	hash := sha256.Sum256(value)
	return hex.EncodeToString(hash[:])
}

func translateDB(err error, operation string) error {
	if err == nil {
		return nil
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "locked") || strings.Contains(message, "busy") {
		return apperr.Wrap(apperr.PersistenceBusy, operation+" could not acquire database lock", err)
	}
	if strings.Contains(message, "unique constraint") || strings.Contains(message, "constraint failed") {
		return apperr.Wrap(apperr.VersionConflict, operation+" conflicted with existing data", err)
	}
	return apperr.Wrap(apperr.PersistenceBusy, operation+" failed", err)
}

func sortedStrings(values []string) ([]string, error) {
	copyValues := append([]string(nil), values...)
	sort.Strings(copyValues)
	for index, value := range copyValues {
		value = strings.TrimSpace(value)
		if value == "" {
			return nil, apperr.Field("authorized_inspectors", "inspector ID may not be empty")
		}
		if index > 0 && value == copyValues[index-1] {
			return nil, apperr.Field("authorized_inspectors", "inspector IDs must be unique")
		}
		copyValues[index] = value
	}
	return copyValues, nil
}

func rollback(tx *sql.Tx) { _ = tx.Rollback() }

func noRows(err error, resource string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return apperr.New(apperr.NotFound, resource+" was not found")
	}
	return translateDB(err, "load "+resource)
}

func requireRows(result sql.Result, expected int64) error {
	count, err := result.RowsAffected()
	if err != nil {
		return translateDB(err, "inspect conditional update")
	}
	if count != expected {
		return apperr.New(apperr.VersionConflict, "conditional update did not match current version")
	}
	return nil
}

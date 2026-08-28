package storage

const schema = `
CREATE TABLE IF NOT EXISTS protocol_versions (
 id TEXT PRIMARY KEY, protocol_code TEXT NOT NULL, version INTEGER NOT NULL,
 effective_from TEXT NOT NULL, raw_document BLOB NOT NULL, normalized_document BLOB NOT NULL,
 sample_size INTEGER NOT NULL, required_replicates TEXT NOT NULL, observation_days TEXT NOT NULL,
 scale INTEGER NOT NULL, rounding_mode TEXT NOT NULL, dispersion_limit INTEGER NOT NULL,
 retest_rules TEXT NOT NULL, grade_bands TEXT NOT NULL, digest TEXT NOT NULL, created_at TEXT NOT NULL,
 UNIQUE(protocol_code, version)
);
CREATE TABLE IF NOT EXISTS batches (
 id TEXT PRIMARY KEY, station_code TEXT NOT NULL, seed_lot_ref TEXT NOT NULL,
 protocol_version_id TEXT NOT NULL REFERENCES protocol_versions(id), protocol_digest TEXT NOT NULL,
 state TEXT NOT NULL, version INTEGER NOT NULL, authorized_inspectors TEXT NOT NULL,
 scheduled_observation_date TEXT NOT NULL, deadline_at TEXT NOT NULL, review_reason TEXT NOT NULL,
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS observation_versions (
 id TEXT PRIMARY KEY, batch_id TEXT NOT NULL REFERENCES batches(id), replicate_no INTEGER NOT NULL,
 version INTEGER NOT NULL, observation_day INTEGER NOT NULL, normal_count INTEGER NOT NULL,
 abnormal_count INTEGER NOT NULL, hard_count INTEGER NOT NULL, rotten_count INTEGER NOT NULL,
 ungerminated_count INTEGER NOT NULL, inspector_id TEXT NOT NULL, revision_reason TEXT NOT NULL,
 supersedes_id TEXT, created_at TEXT NOT NULL, UNIQUE(batch_id, replicate_no, version)
);
CREATE TABLE IF NOT EXISTS idempotency_records (
 scope TEXT NOT NULL, idempotency_key TEXT NOT NULL, request_digest TEXT NOT NULL,
 response_status INTEGER NOT NULL, response_body BLOB NOT NULL, resource_id TEXT NOT NULL,
 created_at TEXT NOT NULL, PRIMARY KEY(scope, idempotency_key)
);
CREATE TABLE IF NOT EXISTS batch_transitions (
 id TEXT PRIMARY KEY, batch_id TEXT NOT NULL REFERENCES batches(id), from_state TEXT NOT NULL,
 to_state TEXT NOT NULL, batch_version INTEGER NOT NULL, actor_id TEXT NOT NULL,
 reason TEXT NOT NULL, trigger_kind TEXT NOT NULL, occurred_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS frozen_snapshots (
 batch_id TEXT PRIMARY KEY REFERENCES batches(id), protocol_version_id TEXT NOT NULL,
 protocol_digest TEXT NOT NULL, selected_observation_ids TEXT NOT NULL,
 missing_replicates TEXT NOT NULL, trigger_kind TEXT NOT NULL, canonical_input BLOB NOT NULL,
 input_digest TEXT NOT NULL, observations TEXT NOT NULL, frozen_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS inspection_conclusions (
 id TEXT PRIMARY KEY, batch_id TEXT NOT NULL UNIQUE REFERENCES batches(id), protocol_digest TEXT NOT NULL,
 input_digest TEXT NOT NULL, total_numerator INTEGER NOT NULL, total_denominator INTEGER NOT NULL,
 germination_rate_scaled INTEGER NOT NULL, replicate_rates TEXT NOT NULL,
 dispersion_scaled INTEGER NOT NULL, retest_required INTEGER NOT NULL, retest_reasons TEXT NOT NULL,
 final_grade TEXT NOT NULL, rounding_trace TEXT NOT NULL, created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS outbox_events (
 id TEXT PRIMARY KEY, aggregate_id TEXT NOT NULL, event_type TEXT NOT NULL,
 payload_digest TEXT NOT NULL, payload BLOB NOT NULL, created_at TEXT NOT NULL,
 published_at TEXT, attempt_count INTEGER NOT NULL DEFAULT 0, UNIQUE(aggregate_id, event_type)
);
CREATE INDEX IF NOT EXISTS idx_observations_current ON observation_versions(batch_id, replicate_no, version DESC);
CREATE INDEX IF NOT EXISTS idx_transitions_batch ON batch_transitions(batch_id, occurred_at, id);
CREATE INDEX IF NOT EXISTS idx_outbox_pending ON outbox_events(published_at, created_at, id);
`

package grading

import "time"

type ReplicateRate struct {
	ReplicateNo int   `json:"replicate_no"`
	Numerator   int64 `json:"numerator"`
	Denominator int64 `json:"denominator"`
	RateScaled  int64 `json:"rate_scaled"`
}

type RoundingStep struct {
	Subject     string `json:"subject"`
	Numerator   int64  `json:"numerator"`
	Denominator int64  `json:"denominator"`
	Scale       int64  `json:"scale"`
	Mode        string `json:"mode"`
	Result      int64  `json:"result"`
}

type FrozenObservation struct {
	ID             string           `json:"id"`
	ReplicateNo    int              `json:"replicate_no"`
	Version        int64            `json:"version"`
	ObservationDay int              `json:"observation_day"`
	Counts         map[string]int64 `json:"counts"`
}

type Snapshot struct {
	BatchID                string              `json:"batch_id"`
	ProtocolVersionID      string              `json:"protocol_version_id"`
	ProtocolDigest         string              `json:"protocol_digest"`
	SelectedObservationIDs []string            `json:"selected_observation_ids"`
	MissingReplicates      []int               `json:"missing_replicates"`
	TriggerKind            string              `json:"trigger_kind"`
	Observations           []FrozenObservation `json:"observations"`
	CanonicalInput         []byte              `json:"-"`
	InputDigest            string              `json:"input_digest"`
	FrozenAt               time.Time           `json:"frozen_at"`
}

type Conclusion struct {
	ID                    string          `json:"id"`
	BatchID               string          `json:"batch_id"`
	ProtocolDigest        string          `json:"protocol_digest"`
	InputDigest           string          `json:"input_digest"`
	TotalNumerator        int64           `json:"total_numerator"`
	TotalDenominator      int64           `json:"total_denominator"`
	GerminationRateScaled int64           `json:"germination_rate_scaled"`
	ReplicateRates        []ReplicateRate `json:"replicate_rates"`
	DispersionScaled      int64           `json:"dispersion_scaled"`
	RetestRequired        bool            `json:"retest_required"`
	RetestReasons         []string        `json:"retest_reasons"`
	FinalGrade            string          `json:"final_grade"`
	RoundingTrace         []RoundingStep  `json:"rounding_trace"`
	CreatedAt             time.Time       `json:"created_at"`
}

type Command struct {
	BatchID              string `json:"-"`
	ExpectedBatchVersion int64  `json:"expected_batch_version"`
	ActorID              string `json:"actor_id"`
	IdempotencyKey       string `json:"-"`
}

type Result struct {
	Conclusion Conclusion `json:"conclusion"`
	Published  bool       `json:"published"`
}

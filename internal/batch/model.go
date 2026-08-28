package batch

import "time"

type State string

const (
	Collecting State = "collecting"
	Review     State = "review"
	Frozen     State = "frozen"
	Graded     State = "graded"
	Voided     State = "voided"
)

type Batch struct {
	ID                       string    `json:"id"`
	StationCode              string    `json:"station_code"`
	SeedLotRef               string    `json:"seed_lot_ref"`
	ProtocolVersionID        string    `json:"protocol_version_id"`
	ProtocolDigest           string    `json:"protocol_digest"`
	State                    State     `json:"state"`
	Version                  int64     `json:"version"`
	AuthorizedInspectors     []string  `json:"authorized_inspectors"`
	ScheduledObservationDate string    `json:"scheduled_observation_date"`
	DeadlineAt               time.Time `json:"deadline_at"`
	ReviewReason             string    `json:"review_reason,omitempty"`
	CreatedAt                time.Time `json:"created_at"`
	UpdatedAt                time.Time `json:"updated_at"`
}

type Transition struct {
	ID           string    `json:"id"`
	BatchID      string    `json:"batch_id"`
	FromState    State     `json:"from_state"`
	ToState      State     `json:"to_state"`
	BatchVersion int64     `json:"batch_version"`
	ActorID      string    `json:"actor_id"`
	Reason       string    `json:"reason"`
	TriggerKind  string    `json:"trigger_kind"`
	OccurredAt   time.Time `json:"occurred_at"`
}

type CreateCommand struct {
	StationCode              string    `json:"station_code"`
	SeedLotRef               string    `json:"seed_lot_ref"`
	ProtocolVersionID        string    `json:"protocol_version_id"`
	AuthorizedInspectors     []string  `json:"authorized_inspectors"`
	ScheduledObservationDate string    `json:"scheduled_observation_date"`
	DeadlineAt               time.Time `json:"deadline_at"`
}

type TransitionCommand struct {
	BatchID              string `json:"-"`
	TargetState          State  `json:"target_state"`
	ExpectedBatchVersion int64  `json:"expected_batch_version"`
	ActorID              string `json:"actor_id"`
	ActorRole            string `json:"actor_role"`
	Reason               string `json:"reason"`
	IdempotencyKey       string `json:"-"`
}

type DeadlineResult struct {
	Batch             Batch `json:"batch"`
	MissingReplicates []int `json:"missing_replicates"`
	Triggered         bool  `json:"triggered"`
}

type FreezeCommand struct {
	BatchID              string `json:"-"`
	ExpectedBatchVersion int64  `json:"expected_batch_version"`
	ActorID              string `json:"actor_id"`
	ActorRole            string `json:"actor_role"`
	Reason               string `json:"reason"`
	IdempotencyKey       string `json:"-"`
}

func (b Batch) InspectorAuthorized(id string) bool {
	for _, inspector := range b.AuthorizedInspectors {
		if inspector == id {
			return true
		}
	}
	return false
}

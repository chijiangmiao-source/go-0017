package observation

import "time"

type Counts struct {
	Normal       int64 `json:"normal_count"`
	Abnormal     int64 `json:"abnormal_count"`
	Hard         int64 `json:"hard_count"`
	Rotten       int64 `json:"rotten_count"`
	Ungerminated int64 `json:"ungerminated_count"`
}

func (c Counts) Total() int64 { return c.Normal + c.Abnormal + c.Hard + c.Rotten + c.Ungerminated }

func (c Counts) Value(category string) int64 {
	switch category {
	case "normal":
		return c.Normal
	case "abnormal":
		return c.Abnormal
	case "hard":
		return c.Hard
	case "rotten":
		return c.Rotten
	case "ungerminated":
		return c.Ungerminated
	default:
		return 0
	}
}

type Version struct {
	ID             string    `json:"id"`
	BatchID        string    `json:"batch_id"`
	ReplicateNo    int       `json:"replicate_no"`
	Version        int64     `json:"version"`
	ObservationDay int       `json:"observation_day"`
	Counts         Counts    `json:"counts"`
	InspectorID    string    `json:"inspector_id"`
	RevisionReason string    `json:"revision_reason,omitempty"`
	SupersedesID   string    `json:"supersedes_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type SubmitCommand struct {
	BatchID                    string `json:"-"`
	ReplicateNo                int    `json:"-"`
	ExpectedBatchVersion       int64  `json:"expected_batch_version"`
	ExpectedObservationVersion int64  `json:"expected_observation_version"`
	ObservationDay             int    `json:"observation_day"`
	Counts                     Counts `json:"counts"`
	InspectorID                string `json:"inspector_id"`
	RevisionReason             string `json:"revision_reason,omitempty"`
	IdempotencyKey             string `json:"-"`
}

type SubmitResult struct {
	Observation  Version `json:"observation"`
	BatchVersion int64   `json:"batch_version"`
	BatchState   string  `json:"batch_state"`
}

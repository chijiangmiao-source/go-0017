package protocol

import "time"

const (
	RoundHalfUp   = "half-up"
	RoundHalfEven = "half-even"
	RoundTruncate = "truncate"
)

type GradeBand struct {
	Grade     string `json:"grade"`
	MinScaled int64  `json:"min_scaled"`
	MaxScaled int64  `json:"max_scaled"`
}

type RetestRules struct {
	OnDispersionExceeded bool `json:"on_dispersion_exceeded"`
	OnMissingReplicate   bool `json:"on_missing_replicate"`
}

// Document is the administrator-authored versioned inspection rule.
type Document struct {
	ProtocolCode           string      `json:"protocol_code"`
	Version                int         `json:"version"`
	EffectiveFrom          string      `json:"effective_from"`
	SampleSizePerReplicate int         `json:"sample_size_per_replicate"`
	RequiredReplicates     []int       `json:"required_replicates"`
	ObservationDays        []int       `json:"observation_days"`
	QualifyingCategories   []string    `json:"qualifying_categories"`
	Scale                  int64       `json:"scale"`
	RoundingMode           string      `json:"rounding_mode"`
	DispersionLimit        int64       `json:"dispersion_limit"`
	AllowMissingReplicates bool        `json:"allow_missing_replicates"`
	Retest                 RetestRules `json:"retest_rules"`
	GradeBands             []GradeBand `json:"grade_bands"`
}

type Version struct {
	ID                 string    `json:"id"`
	Document           Document  `json:"document"`
	RawDocument        []byte    `json:"-"`
	NormalizedDocument []byte    `json:"-"`
	Digest             string    `json:"digest"`
	CreatedAt          time.Time `json:"created_at"`
}

func (d Document) HasObservationDay(day int) bool {
	for _, candidate := range d.ObservationDays {
		if candidate == day {
			return true
		}
	}
	return false
}

func (d Document) HasReplicate(replicate int) bool {
	for _, candidate := range d.RequiredReplicates {
		if candidate == replicate {
			return true
		}
	}
	return false
}

func (d Document) Qualifies(category string) bool {
	for _, candidate := range d.QualifyingCategories {
		if candidate == category {
			return true
		}
	}
	return false
}

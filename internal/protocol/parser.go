package protocol

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"seed-germination-roll-audit/internal/apperr"
)

var validCategories = map[string]bool{
	"normal": true, "abnormal": true, "hard": true,
	"rotten": true, "ungerminated": true,
}

// Parse validates, normalizes, and hashes a protocol document.
func Parse(raw []byte) (Version, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var document Document
	if err := decoder.Decode(&document); err != nil {
		return Version{}, apperr.Wrap(apperr.ValidationFailed, "invalid protocol JSON", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return Version{}, apperr.New(apperr.ValidationFailed, "protocol contains trailing JSON")
	}
	if err := Validate(&document); err != nil {
		return Version{}, err
	}
	normalized, err := json.Marshal(document)
	if err != nil {
		return Version{}, fmt.Errorf("normalize protocol: %w", err)
	}
	digestBytes := sha256.Sum256(normalized)
	return Version{
		Document: document, RawDocument: append([]byte(nil), raw...),
		NormalizedDocument: normalized, Digest: hex.EncodeToString(digestBytes[:]),
	}, nil
}

func Validate(document *Document) error {
	document.ProtocolCode = strings.TrimSpace(document.ProtocolCode)
	if document.ProtocolCode == "" {
		return apperr.Field("protocol_code", "protocol code is required")
	}
	if document.Version < 1 {
		return apperr.Field("version", "version must be positive")
	}
	if _, err := time.Parse("2006-01-02", document.EffectiveFrom); err != nil {
		return apperr.Field("effective_from", "effective_from must use YYYY-MM-DD")
	}
	if document.SampleSizePerReplicate < 1 || document.SampleSizePerReplicate > 1000000 {
		return apperr.Field("sample_size_per_replicate", "sample size must be between 1 and 1000000")
	}
	if err := normalizePositiveUnique(&document.RequiredReplicates, "required_replicates"); err != nil {
		return err
	}
	if err := normalizePositiveUnique(&document.ObservationDays, "observation_days"); err != nil {
		return err
	}
	if len(document.RequiredReplicates) == 0 || len(document.ObservationDays) == 0 {
		return apperr.New(apperr.ValidationFailed, "replicates and observation days may not be empty")
	}
	if document.Scale < 1 || document.Scale > 1000000 {
		return apperr.Field("scale", "scale must be between 1 and 1000000")
	}
	if document.RoundingMode != RoundHalfUp && document.RoundingMode != RoundHalfEven && document.RoundingMode != RoundTruncate {
		return apperr.Field("rounding_mode", "unknown rounding mode")
	}
	if document.DispersionLimit < 0 || document.DispersionLimit > document.Scale {
		return apperr.Field("dispersion_limit", "dispersion limit is outside scale")
	}
	if len(document.QualifyingCategories) == 0 {
		document.QualifyingCategories = []string{"normal"}
	}
	seenCategories := make(map[string]bool)
	for _, category := range document.QualifyingCategories {
		if !validCategories[category] {
			return apperr.Field("qualifying_categories", "unknown count category")
		}
		if seenCategories[category] {
			return apperr.Field("qualifying_categories", "category is duplicated")
		}
		seenCategories[category] = true
	}
	sort.Strings(document.QualifyingCategories)
	return normalizeBands(document)
}

func normalizePositiveUnique(values *[]int, field string) error {
	sort.Ints(*values)
	previous := 0
	for _, value := range *values {
		if value < 1 {
			return apperr.Field(field, "values must be positive")
		}
		if value == previous {
			return apperr.Field(field, "values must be unique")
		}
		previous = value
	}
	return nil
}

func normalizeBands(document *Document) error {
	if len(document.GradeBands) == 0 {
		return apperr.Field("grade_bands", "at least one grade band is required")
	}
	sort.Slice(document.GradeBands, func(i, j int) bool {
		if document.GradeBands[i].MinScaled == document.GradeBands[j].MinScaled {
			return document.GradeBands[i].Grade < document.GradeBands[j].Grade
		}
		return document.GradeBands[i].MinScaled < document.GradeBands[j].MinScaled
	})
	var previousMax int64 = -1
	grades := make(map[string]bool)
	for index, band := range document.GradeBands {
		band.Grade = strings.TrimSpace(band.Grade)
		if band.Grade == "" || grades[band.Grade] {
			return apperr.Field("grade_bands", "grade names must be nonempty and unique")
		}
		grades[band.Grade] = true
		if band.MinScaled < 0 || band.MaxScaled > document.Scale || band.MinScaled > band.MaxScaled {
			return apperr.Field("grade_bands", "grade band bounds are invalid")
		}
		if index > 0 && band.MinScaled <= previousMax {
			return apperr.Field("grade_bands", "grade bands overlap")
		}
		previousMax = band.MaxScaled
		document.GradeBands[index] = band
	}
	return nil
}

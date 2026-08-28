package grading

import (
	"fmt"
	"sort"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/protocol"
)

// Engine grades only the immutable snapshot supplied by the freezing workflow.
type Engine struct{}

func (Engine) Calculate(snapshot Snapshot, rule protocol.Document) (Conclusion, error) {
	if snapshot.ProtocolDigest == "" || snapshot.InputDigest == "" {
		return Conclusion{}, apperr.New(apperr.ProtocolUnavailable, "frozen protocol or input digest is missing")
	}
	if len(snapshot.MissingReplicates) > 0 && !rule.AllowMissingReplicates {
		return Conclusion{}, apperr.WithDetails(apperr.GradingUndefined, "required replicates are missing", map[string]any{"missing_replicates": snapshot.MissingReplicates})
	}
	if len(snapshot.Observations) == 0 {
		return Conclusion{}, apperr.New(apperr.GradingUndefined, "no frozen observations are available")
	}
	observations := append([]FrozenObservation(nil), snapshot.Observations...)
	sort.Slice(observations, func(i, j int) bool { return observations[i].ReplicateNo < observations[j].ReplicateNo })
	result := Conclusion{BatchID: snapshot.BatchID, ProtocolDigest: snapshot.ProtocolDigest, InputDigest: snapshot.InputDigest}
	minimum, maximum := int64(-1), int64(-1)
	for _, observation := range observations {
		var numerator int64
		for _, category := range rule.QualifyingCategories {
			numerator += observation.Counts[category]
		}
		denominator := int64(rule.SampleSizePerReplicate)
		rate, err := protocol.ScaleRatio(numerator, denominator, rule.Scale, rule.RoundingMode)
		if err != nil {
			return Conclusion{}, err
		}
		result.TotalNumerator += numerator
		result.TotalDenominator += denominator
		result.ReplicateRates = append(result.ReplicateRates, ReplicateRate{ReplicateNo: observation.ReplicateNo, Numerator: numerator, Denominator: denominator, RateScaled: rate})
		result.RoundingTrace = append(result.RoundingTrace, RoundingStep{Subject: fmt.Sprintf("replicate:%d", observation.ReplicateNo), Numerator: numerator, Denominator: denominator, Scale: rule.Scale, Mode: rule.RoundingMode, Result: rate})
		if minimum < 0 || rate < minimum {
			minimum = rate
		}
		if maximum < 0 || rate > maximum {
			maximum = rate
		}
	}
	rate, err := protocol.ScaleRatio(result.TotalNumerator, result.TotalDenominator, rule.Scale, rule.RoundingMode)
	if err != nil {
		return Conclusion{}, err
	}
	result.GerminationRateScaled = rate
	result.DispersionScaled = maximum - minimum
	result.RoundingTrace = append(result.RoundingTrace, RoundingStep{Subject: "batch", Numerator: result.TotalNumerator, Denominator: result.TotalDenominator, Scale: rule.Scale, Mode: rule.RoundingMode, Result: rate})
	if rule.Retest.OnDispersionExceeded && result.DispersionScaled > rule.DispersionLimit {
		result.RetestRequired = true
		result.RetestReasons = append(result.RetestReasons, "DISPERSION_EXCEEDED")
	}
	if rule.Retest.OnMissingReplicate && len(snapshot.MissingReplicates) > 0 {
		result.RetestRequired = true
		result.RetestReasons = append(result.RetestReasons, "MISSING_REPLICATE")
	}
	for _, band := range rule.GradeBands {
		if rate >= band.MinScaled && rate <= band.MaxScaled {
			result.FinalGrade = band.Grade
			break
		}
	}
	if result.FinalGrade == "" {
		return Conclusion{}, apperr.WithDetails(apperr.GradingUndefined, "rate does not match a grade band", map[string]any{"rate_scaled": rate})
	}
	sort.Strings(result.RetestReasons)
	return result, nil
}

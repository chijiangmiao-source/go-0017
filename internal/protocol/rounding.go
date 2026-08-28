package protocol

import "seed-germination-roll-audit/internal/apperr"

// ScaleRatio computes numerator/denominator at scale without floating point.
func ScaleRatio(numerator, denominator, scale int64, mode string) (int64, error) {
	if denominator <= 0 || numerator < 0 || scale <= 0 {
		return 0, apperr.New(apperr.GradingUndefined, "invalid fixed-point ratio")
	}
	product := numerator * scale
	quotient, remainder := product/denominator, product%denominator
	switch mode {
	case RoundTruncate:
		return quotient, nil
	case RoundHalfUp:
		if remainder*2 >= denominator {
			quotient++
		}
		return quotient, nil
	case RoundHalfEven:
		twice := remainder * 2
		if twice > denominator || (twice == denominator && quotient%2 != 0) {
			quotient++
		}
		return quotient, nil
	default:
		return 0, apperr.New(apperr.GradingUndefined, "unknown rounding mode")
	}
}

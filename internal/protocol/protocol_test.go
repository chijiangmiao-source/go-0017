package protocol_test

import (
	"testing"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/protocol"
)

const validProtocol = `{"protocol_code":"GERM","version":1,"effective_from":"2026-01-01","sample_size_per_replicate":100,"required_replicates":[2,1],"observation_days":[7],"qualifying_categories":["normal"],"scale":10000,"rounding_mode":"half-up","dispersion_limit":500,"allow_missing_replicates":false,"retest_rules":{"on_dispersion_exceeded":true,"on_missing_replicate":true},"grade_bands":[{"grade":"fail","min_scaled":0,"max_scaled":7999},{"grade":"pass","min_scaled":8000,"max_scaled":10000}]}`

func TestProtocolNormalizationHasStableDigest(t *testing.T) {
	first, err := protocol.Parse([]byte(validProtocol))
	if err != nil {
		t.Fatal(err)
	}
	second, err := protocol.Parse([]byte(validProtocol))
	if err != nil {
		t.Fatal(err)
	}
	if first.Digest != second.Digest {
		t.Fatalf("digest changed: %s != %s", first.Digest, second.Digest)
	}
	if first.Document.RequiredReplicates[0] != 1 {
		t.Fatalf("replicates were not normalized: %v", first.Document.RequiredReplicates)
	}
}

func TestProtocolRejectsOverlappingGradeBands(t *testing.T) {
	raw := `{"protocol_code":"GERM","version":1,"effective_from":"2026-01-01","sample_size_per_replicate":100,"required_replicates":[1],"observation_days":[7],"scale":100,"rounding_mode":"truncate","dispersion_limit":5,"grade_bands":[{"grade":"a","min_scaled":0,"max_scaled":60},{"grade":"b","min_scaled":60,"max_scaled":100}]}`
	_, err := protocol.Parse([]byte(raw))
	if !apperr.IsCode(err, apperr.ValidationFailed) {
		t.Fatalf("expected validation error, got %v", err)
	}
}

func TestFixedPointRoundingModes(t *testing.T) {
	tests := []struct {
		name, mode                       string
		numerator, denominator, expected int64
	}{
		{"half-up-tie", protocol.RoundHalfUp, 1, 8, 13},
		{"half-even-down", protocol.RoundHalfEven, 1, 8, 12},
		{"half-even-up", protocol.RoundHalfEven, 3, 8, 38},
		{"truncate", protocol.RoundTruncate, 1, 6, 16},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actual, err := protocol.ScaleRatio(test.numerator, test.denominator, 100, test.mode)
			if err != nil {
				t.Fatal(err)
			}
			if actual != test.expected {
				t.Fatalf("got %d, want %d", actual, test.expected)
			}
		})
	}
}

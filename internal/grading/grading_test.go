package grading_test

import (
	"testing"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/grading"
	"seed-germination-roll-audit/internal/protocol"
)

func gradingRule() protocol.Document {
	return protocol.Document{SampleSizePerReplicate: 100, QualifyingCategories: []string{"normal"}, Scale: 10000,
		RoundingMode: protocol.RoundHalfUp, DispersionLimit: 500, Retest: protocol.RetestRules{OnDispersionExceeded: true},
		GradeBands: []protocol.GradeBand{{Grade: "fail", MinScaled: 0, MaxScaled: 7999}, {Grade: "pass", MinScaled: 8000, MaxScaled: 10000}}}
}

func TestEngineCalculatesIntegerRateDispersionAndGrade(t *testing.T) {
	snapshot := grading.Snapshot{BatchID: "b1", ProtocolDigest: "protocol", InputDigest: "input", Observations: []grading.FrozenObservation{
		{ReplicateNo: 2, Counts: map[string]int64{"normal": 80}}, {ReplicateNo: 1, Counts: map[string]int64{"normal": 90}},
	}}
	result, err := (grading.Engine{}).Calculate(snapshot, gradingRule())
	if err != nil {
		t.Fatal(err)
	}
	if result.GerminationRateScaled != 8500 || result.DispersionScaled != 1000 || result.FinalGrade != "pass" {
		t.Fatalf("unexpected conclusion: %+v", result)
	}
	if !result.RetestRequired || result.ReplicateRates[0].ReplicateNo != 1 {
		t.Fatalf("expected sorted rates and retest: %+v", result)
	}
}

func TestEngineRejectsMissingRequiredReplicate(t *testing.T) {
	snapshot := grading.Snapshot{BatchID: "b1", ProtocolDigest: "p", InputDigest: "i", MissingReplicates: []int{2},
		Observations: []grading.FrozenObservation{{ReplicateNo: 1, Counts: map[string]int64{"normal": 90}}}}
	_, err := (grading.Engine{}).Calculate(snapshot, gradingRule())
	if !apperr.IsCode(err, apperr.GradingUndefined) {
		t.Fatalf("expected grading undefined, got %v", err)
	}
}

func TestEngineRejectsGradeBandGap(t *testing.T) {
	rule := gradingRule()
	rule.GradeBands = []protocol.GradeBand{{Grade: "elite", MinScaled: 9000, MaxScaled: 10000}}
	snapshot := grading.Snapshot{BatchID: "b1", ProtocolDigest: "p", InputDigest: "i",
		Observations: []grading.FrozenObservation{{ReplicateNo: 1, Counts: map[string]int64{"normal": 80}}}}
	_, err := (grading.Engine{}).Calculate(snapshot, rule)
	if !apperr.IsCode(err, apperr.GradingUndefined) {
		t.Fatalf("expected gap error, got %v", err)
	}
}

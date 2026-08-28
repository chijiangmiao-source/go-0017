package batch_test

import (
	"testing"
	"time"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/batch"
)

func TestFiveStateMachineAllowsOnlyDocumentedEdges(t *testing.T) {
	allowed := map[[2]batch.State]bool{{batch.Collecting, batch.Review}: true, {batch.Collecting, batch.Voided}: true,
		{batch.Review, batch.Collecting}: true, {batch.Review, batch.Frozen}: true, {batch.Review, batch.Voided}: true,
		{batch.Frozen, batch.Graded}: true, {batch.Frozen, batch.Voided}: true}
	states := []batch.State{batch.Collecting, batch.Review, batch.Frozen, batch.Graded, batch.Voided}
	for _, from := range states {
		for _, to := range states {
			if batch.CanTransition(from, to) != allowed[[2]batch.State{from, to}] {
				t.Fatalf("unexpected edge %s -> %s", from, to)
			}
		}
	}
}

func TestReviewerPermissionAndDeadlineAreEnforced(t *testing.T) {
	deadline := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	value := batch.Batch{State: batch.Review, DeadlineAt: deadline}
	if err := batch.ValidateTransition(value, batch.Frozen, batch.RoleWorker, "checked", deadline.Add(-time.Minute)); !apperr.IsCode(err, apperr.Forbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	if err := batch.ValidateTransition(value, batch.Collecting, batch.RoleReviewer, "correct input", deadline); !apperr.IsCode(err, apperr.InvalidStateTransition) {
		t.Fatalf("expected deadline transition failure, got %v", err)
	}
}

func TestMissingReplicatesAndActionsAreStable(t *testing.T) {
	missing := batch.Missing([]int{3, 1, 2}, []int{2})
	if len(missing) != 2 || missing[0] != 1 || missing[1] != 3 {
		t.Fatalf("unexpected missing set: %v", missing)
	}
	actions := batch.Actions(batch.Review, true)
	if len(actions) != 3 || actions[0] != "freeze" || actions[2] != "void" {
		t.Fatalf("actions are not sorted: %v", actions)
	}
}

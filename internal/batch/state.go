package batch

import (
	"sort"
	"time"

	"seed-germination-roll-audit/internal/apperr"
)

const (
	RoleReviewer = "reviewer"
	RoleWorker   = "worker"
)

func CanTransition(from, to State) bool {
	switch from {
	case Collecting:
		return to == Review || to == Voided
	case Review:
		return to == Collecting || to == Frozen || to == Voided
	case Frozen:
		return to == Graded || to == Voided
	default:
		return false
	}
}

func ValidateTransition(current Batch, target State, role, reason string, now time.Time) error {
	if !CanTransition(current.State, target) {
		return apperr.WithDetails(apperr.InvalidStateTransition, "state transition is not allowed", map[string]any{
			"from": current.State, "to": target,
		})
	}
	if target == Frozen || target == Collecting || target == Voided {
		if role != RoleReviewer {
			return apperr.New(apperr.Forbidden, "reviewer role is required")
		}
	}
	if reason == "" && (target == Collecting || target == Voided) {
		return apperr.Field("reason", "transition reason is required")
	}
	if current.State == Review && target == Collecting && !now.Before(current.DeadlineAt) {
		return apperr.New(apperr.InvalidStateTransition, "cannot return to collection at or after deadline")
	}
	return nil
}

func Missing(required, observed []int) []int {
	present := make(map[int]bool, len(observed))
	for _, replicate := range observed {
		present[replicate] = true
	}
	missing := make([]int, 0)
	for _, replicate := range required {
		if !present[replicate] {
			missing = append(missing, replicate)
		}
	}
	sort.Ints(missing)
	return missing
}

func Actions(value State, beforeDeadline bool) []string {
	var actions []string
	switch value {
	case Collecting:
		actions = []string{"submit_observation", "evaluate_deadline", "void"}
	case Review:
		actions = []string{"freeze", "void"}
		if beforeDeadline {
			actions = append(actions, "return_to_collection")
		}
	case Frozen:
		actions = []string{"grade", "void"}
	}
	sort.Strings(actions)
	return actions
}

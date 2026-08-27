package observation

import (
	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/batch"
	"seed-germination-roll-audit/internal/protocol"
)

func Validate(command SubmitCommand, current batch.Batch, rule protocol.Document) error {
	if current.State != batch.Collecting {
		if current.State == batch.Frozen || current.State == batch.Graded {
			return apperr.New(apperr.LateRevision, "batch inputs are frozen")
		}
		return apperr.New(apperr.InvalidStateTransition, "batch is not collecting observations")
	}
	if !current.InspectorAuthorized(command.InspectorID) {
		return apperr.New(apperr.Forbidden, "inspector is not authorized for this batch")
	}
	if !rule.HasReplicate(command.ReplicateNo) {
		return apperr.Field("replicate", "replicate is not required by protocol")
	}
	if !rule.HasObservationDay(command.ObservationDay) {
		return apperr.New(apperr.InvalidObservationDay, "observation day is not declared by protocol")
	}
	counts := command.Counts
	if counts.Normal < 0 || counts.Abnormal < 0 || counts.Hard < 0 || counts.Rotten < 0 || counts.Ungerminated < 0 {
		return apperr.New(apperr.CountConservationFailed, "counts may not be negative")
	}
	if counts.Total() != int64(rule.SampleSizePerReplicate) {
		return apperr.WithDetails(apperr.CountConservationFailed, "counts must equal protocol sample size", map[string]any{
			"expected": rule.SampleSizePerReplicate, "actual": counts.Total(),
		})
	}
	if command.ExpectedObservationVersion > 0 && command.RevisionReason == "" {
		return apperr.Field("revision_reason", "revision reason is required")
	}
	return nil
}

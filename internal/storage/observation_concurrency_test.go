package storage_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/batch"
	"seed-germination-roll-audit/internal/clock"
	"seed-germination-roll-audit/internal/observation"
	"seed-germination-roll-audit/internal/protocol"
	"seed-germination-roll-audit/internal/storage"
)

const storageProtocol = `{"protocol_code":"GERM","version":1,"effective_from":"2026-01-01","sample_size_per_replicate":100,"required_replicates":[1,2],"observation_days":[7],"qualifying_categories":["normal"],"scale":10000,"rounding_mode":"half-up","dispersion_limit":500,"allow_missing_replicates":false,"retest_rules":{"on_dispersion_exceeded":true,"on_missing_replicate":true},"grade_bands":[{"grade":"fail","min_scaled":0,"max_scaled":7999},{"grade":"pass","min_scaled":8000,"max_scaled":10000}]}`

var fixedNow = time.Date(2026, 2, 3, 10, 0, 0, 0, time.UTC)

func newFixture(t *testing.T, raw string) (*storage.Store, batch.Batch, *clock.Fake, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.db")
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	parsed, err := protocol.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	createdProtocol, err := store.CreateProtocol(context.Background(), parsed, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	createdBatch, err := store.CreateBatch(context.Background(), batch.CreateCommand{StationCode: "S-01", SeedLotRef: "LOT-42",
		ProtocolVersionID: createdProtocol.ID, AuthorizedInspectors: []string{"alice", "bob"},
		ScheduledObservationDate: "2026-02-10", DeadlineAt: fixedNow.Add(time.Hour)}, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	return store, createdBatch, clock.NewFake(fixedNow), path
}

func validSubmit(value batch.Batch, replicate int, expectedBatch int64, inspector, key string) observation.SubmitCommand {
	return observation.SubmitCommand{BatchID: value.ID, ReplicateNo: replicate, ExpectedBatchVersion: expectedBatch,
		ExpectedObservationVersion: 0, ObservationDay: 7, Counts: observation.Counts{Normal: 85, Abnormal: 5,
			Hard: 3, Rotten: 2, Ungerminated: 5}, InspectorID: inspector, IdempotencyKey: key}
}

func TestObservationConservationAndDayFailuresRollback(t *testing.T) {
	store, value, fake, _ := newFixture(t, storageProtocol)
	badCounts := validSubmit(value, 1, 1, "alice", "bad-counts")
	badCounts.Counts.Normal = 84
	_, err := store.SubmitObservation(context.Background(), badCounts, fake.Now())
	if !apperr.IsCode(err, apperr.CountConservationFailed) {
		t.Fatalf("expected conservation error, got %v", err)
	}
	badDay := validSubmit(value, 1, 1, "alice", "bad-day")
	badDay.ObservationDay = 8
	_, err = store.SubmitObservation(context.Background(), badDay, fake.Now())
	if !apperr.IsCode(err, apperr.InvalidObservationDay) {
		t.Fatalf("expected day error, got %v", err)
	}
	count, err := store.ObservationCount(context.Background(), value.ID)
	if err != nil || count != 0 {
		t.Fatalf("rollback left %d observations: %v", count, err)
	}
	current, err := store.GetBatch(context.Background(), value.ID)
	if err != nil || current.Version != 1 {
		t.Fatalf("batch changed after rejection: %+v %v", current, err)
	}
}

func TestObservationIdempotencyReplayAndPayloadDrift(t *testing.T) {
	store, value, fake, _ := newFixture(t, storageProtocol)
	command := validSubmit(value, 1, 1, "alice", "same-key")
	first, err := store.SubmitObservation(context.Background(), command, fake.Now())
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.SubmitObservation(context.Background(), command, fake.Now())
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("retry was not replayed: %+v %+v", first, second)
	}
	drift := command
	drift.Counts.Normal, drift.Counts.Abnormal = 84, 6
	_, err = store.SubmitObservation(context.Background(), drift, fake.Now())
	if !apperr.IsCode(err, apperr.IdempotencyKeyReused) {
		t.Fatalf("expected key reuse, got %v", err)
	}
	count, _ := store.ObservationCount(context.Background(), value.ID)
	if count != 1 {
		t.Fatalf("replay appended observations: %d", count)
	}
}

func TestConcurrentFirstSubmissionsHaveOneWinner(t *testing.T) {
	store, value, fake, _ := newFixture(t, storageProtocol)
	start := make(chan struct{})
	results := make(chan error, 2)
	var wait sync.WaitGroup
	for index, inspector := range []string{"alice", "bob"} {
		wait.Add(1)
		go func(index int, inspector string) {
			defer wait.Done()
			command := validSubmit(value, 1, 1, inspector, "concurrent-"+inspector)
			<-start
			_, err := store.SubmitObservation(context.Background(), command, fake.Now())
			results <- err
		}(index, inspector)
	}
	close(start)
	wait.Wait()
	close(results)
	successes, conflicts := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if apperr.IsCode(err, apperr.VersionConflict) {
			conflicts++
		} else {
			t.Fatalf("unexpected concurrent error: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("success=%d conflict=%d", successes, conflicts)
	}
	history, err := store.ListObservationHistory(context.Background(), value.ID)
	if err != nil || len(history) != 1 || history[0].Version != 1 {
		t.Fatalf("unexpected history: %+v %v", history, err)
	}
}

func TestConcurrentIndependentReplicatesCreateOneReviewTransition(t *testing.T) {
	store, value, fake, _ := newFixture(t, storageProtocol)
	start := make(chan struct{})
	results := make(chan observation.SubmitResult, 2)
	errors := make(chan error, 2)
	var wait sync.WaitGroup
	for replicate, inspector := range map[int]string{1: "alice", 2: "bob"} {
		wait.Add(1)
		go func(replicate int, inspector string) {
			defer wait.Done()
			<-start
			result, err := store.SubmitObservation(context.Background(), validSubmit(value, replicate, 1, inspector, "final-"+inspector), fake.Now())
			results <- result
			errors <- err
		}(replicate, inspector)
	}
	close(start)
	wait.Wait()
	close(results)
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatalf("independent submission failed: %v", err)
		}
	}
	reviewResults := 0
	for result := range results {
		if result.BatchState == string(batch.Review) {
			reviewResults++
		}
	}
	if reviewResults != 1 {
		t.Fatalf("review result count=%d", reviewResults)
	}
	current, err := store.GetBatch(context.Background(), value.ID)
	if err != nil || current.State != batch.Review || current.Version != 2 {
		t.Fatalf("final batch: %+v %v", current, err)
	}
	transitions, err := store.ListTransitions(context.Background(), value.ID)
	if err != nil || len(transitions) != 1 || transitions[0].TriggerKind != "complete" {
		t.Fatalf("transitions: %+v %v", transitions, err)
	}
}

func TestRevisionHistoryAndCompletionTransition(t *testing.T) {
	store, value, fake, _ := newFixture(t, storageProtocol)
	first, err := store.SubmitObservation(context.Background(), validSubmit(value, 1, 1, "alice", "first"), fake.Now())
	if err != nil {
		t.Fatal(err)
	}
	revision := validSubmit(value, 1, first.BatchVersion, "bob", "revision")
	revision.ExpectedObservationVersion = 1
	revision.RevisionReason = "second count verified"
	revision.Counts.Normal, revision.Counts.Abnormal = 86, 4
	revised, err := store.SubmitObservation(context.Background(), revision, fake.Now())
	if err != nil {
		t.Fatal(err)
	}
	stale := revision
	stale.ExpectedBatchVersion = revised.BatchVersion
	stale.IdempotencyKey = "stale"
	_, err = store.SubmitObservation(context.Background(), stale, fake.Now())
	if !apperr.IsCode(err, apperr.VersionConflict) {
		t.Fatalf("expected stale conflict, got %v", err)
	}
	second := validSubmit(value, 2, revised.BatchVersion, "alice", "second")
	completed, err := store.SubmitObservation(context.Background(), second, fake.Now())
	if err != nil {
		t.Fatal(err)
	}
	if completed.BatchState != string(batch.Review) {
		t.Fatalf("batch did not enter review: %+v", completed)
	}
	history, _ := store.ListObservationHistory(context.Background(), value.ID)
	if len(history) != 3 || history[0].Version != 1 || history[1].Version != 2 {
		t.Fatalf("history is not stable: %+v", history)
	}
	transitions, _ := store.ListTransitions(context.Background(), value.ID)
	if len(transitions) != 1 || transitions[0].TriggerKind != "complete" {
		t.Fatalf("unexpected transitions: %+v", transitions)
	}
}

func TestFakeClockDeadlineAndFrozenLateWrite(t *testing.T) {
	store, value, fake, _ := newFixture(t, storageProtocol)
	first, err := store.SubmitObservation(context.Background(), validSubmit(value, 1, 1, "alice", "first"), fake.Now())
	if err != nil {
		t.Fatal(err)
	}
	fake.Set(value.DeadlineAt.Add(-time.Minute))
	before, err := store.EvaluateDeadline(context.Background(), value.ID, "scheduler", fake.Now())
	if err != nil || before.Triggered {
		t.Fatalf("premature deadline trigger: %+v %v", before, err)
	}
	fake.Advance(2 * time.Minute)
	after, err := store.EvaluateDeadline(context.Background(), value.ID, "scheduler", fake.Now())
	if err != nil || !after.Triggered || len(after.MissingReplicates) != 1 || after.MissingReplicates[0] != 2 {
		t.Fatalf("deadline result: %+v %v", after, err)
	}
	snapshot, err := store.FreezeBatch(context.Background(), batch.FreezeCommand{BatchID: value.ID,
		ExpectedBatchVersion: after.Batch.Version, ActorID: "reviewer-1", ActorRole: batch.RoleReviewer,
		Reason: "deadline review", IdempotencyKey: "freeze"}, fake.Now())
	if err != nil {
		t.Fatal(err)
	}
	late := validSubmit(value, 2, after.Batch.Version+1, "bob", "late")
	_, err = store.SubmitObservation(context.Background(), late, fake.Now())
	if !apperr.IsCode(err, apperr.LateRevision) {
		t.Fatalf("expected late revision, got %v", err)
	}
	again, err := store.GetSnapshot(context.Background(), value.ID)
	if err != nil || snapshot.InputDigest != again.InputDigest || len(again.SelectedObservationIDs) != 1 {
		t.Fatalf("snapshot changed: %+v %v", again, err)
	}
	_ = first
}

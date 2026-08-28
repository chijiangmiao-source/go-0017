package storage_test

import (
	"context"
	"strings"
	"testing"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/batch"
	"seed-germination-roll-audit/internal/grading"
	"seed-germination-roll-audit/internal/outbox"
	"seed-germination-roll-audit/internal/storage"
)

func completeAndFreeze(t *testing.T, store *storage.Store, value batch.Batch) int64 {
	t.Helper()
	first, err := store.SubmitObservation(context.Background(), validSubmit(value, 1, 1, "alice", "r1"), fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	second := validSubmit(value, 2, first.BatchVersion, "bob", "r2")
	result, err := store.SubmitObservation(context.Background(), second, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.FreezeBatch(context.Background(), batch.FreezeCommand{BatchID: value.ID,
		ExpectedBatchVersion: result.BatchVersion, ActorID: "reviewer", ActorRole: batch.RoleReviewer,
		Reason: "counts reviewed", IdempotencyKey: "freeze"}, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.InputDigest == "" || len(snapshot.SelectedObservationIDs) != 2 {
		t.Fatalf("incomplete snapshot: %+v", snapshot)
	}
	return result.BatchVersion + 1
}

func TestRestartRecoversOutboxExactlyOnceLogically(t *testing.T) {
	store, value, fake, path := newFixture(t, storageProtocol)
	frozenVersion := completeAndFreeze(t, store, value)
	conclusion, err := store.GradeBatch(context.Background(), grading.Command{BatchID: value.ID,
		ExpectedBatchVersion: frozenVersion, ActorID: "grader", IdempotencyKey: "grade"}, grading.Engine{}, fake.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	publisher := outbox.NewRecordingPublisher()
	dispatcher := outbox.Dispatcher{Store: restarted, Clock: fake, Publisher: publisher}
	count, err := dispatcher.Drain(context.Background())
	if err != nil || count != 1 {
		t.Fatalf("recovery drain count=%d err=%v", count, err)
	}
	count, err = dispatcher.Drain(context.Background())
	if err != nil || count != 0 {
		t.Fatalf("second drain count=%d err=%v", count, err)
	}
	events := publisher.Events()
	if len(events) != 1 || events[0].ID != conclusion.ID {
		t.Fatalf("logical publication duplicated: %+v", events)
	}
	stored, err := restarted.GetConclusion(context.Background(), value.ID)
	if err != nil || !stored.Published || stored.Conclusion.ID != conclusion.ID {
		t.Fatalf("conclusion recovery failed: %+v %v", stored, err)
	}
	rows, err := restarted.ConclusionCount(context.Background(), value.ID)
	if err != nil || rows != 1 {
		t.Fatalf("conclusion count=%d err=%v", rows, err)
	}
}

func TestUndefinedGradingLeavesFrozenBatchWithoutArtifacts(t *testing.T) {
	gapped := strings.Replace(storageProtocol,
		`{"grade":"fail","min_scaled":0,"max_scaled":7999},{"grade":"pass","min_scaled":8000,"max_scaled":10000}`,
		`{"grade":"elite","min_scaled":9000,"max_scaled":10000}`, 1)
	store, value, fake, _ := newFixture(t, gapped)
	frozenVersion := completeAndFreeze(t, store, value)
	_, err := store.GradeBatch(context.Background(), grading.Command{BatchID: value.ID,
		ExpectedBatchVersion: frozenVersion, ActorID: "grader", IdempotencyKey: "undefined"}, grading.Engine{}, fake.Now())
	if !apperr.IsCode(err, apperr.GradingUndefined) {
		t.Fatalf("expected undefined grading, got %v", err)
	}
	current, err := store.GetBatch(context.Background(), value.ID)
	if err != nil || current.State != batch.Frozen {
		t.Fatalf("batch did not remain frozen: %+v %v", current, err)
	}
	conclusions, _ := store.ConclusionCount(context.Background(), value.ID)
	events, _ := store.PendingEvents(context.Background(), 10)
	if conclusions != 0 || len(events) != 0 {
		t.Fatalf("partial grading artifacts: conclusions=%d events=%d", conclusions, len(events))
	}
}

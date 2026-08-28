package storage_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"seed-germination-roll-audit/internal/apperr"
	"seed-germination-roll-audit/internal/batch"
	"seed-germination-roll-audit/internal/protocol"
	"seed-germination-roll-audit/internal/storage"
)

func TestProtocolAndBatchCreateCommandsReplayPersistedResponses(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "commands.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	parsed, err := protocol.Parse([]byte(storageProtocol))
	if err != nil {
		t.Fatal(err)
	}
	firstProtocol, err := store.CreateProtocolIdempotent(context.Background(), parsed, "protocol-key", fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	replayedProtocol, err := store.CreateProtocolIdempotent(context.Background(), parsed, "protocol-key", fixedNow.Add(time.Minute))
	if err != nil || replayedProtocol.ID != firstProtocol.ID {
		t.Fatalf("protocol replay: %+v %v", replayedProtocol, err)
	}
	driftedRaw := strings.Replace(storageProtocol, `"version":1`, `"version":2`, 1)
	drifted, err := protocol.Parse([]byte(driftedRaw))
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.CreateProtocolIdempotent(context.Background(), drifted, "protocol-key", fixedNow)
	if !apperr.IsCode(err, apperr.IdempotencyKeyReused) {
		t.Fatalf("expected protocol key reuse, got %v", err)
	}
	command := batch.CreateCommand{StationCode: "S-01", SeedLotRef: "LOT-42", ProtocolVersionID: firstProtocol.ID,
		AuthorizedInspectors: []string{"bob", "alice"}, ScheduledObservationDate: "2026-02-10", DeadlineAt: fixedNow.Add(time.Hour)}
	firstBatch, err := store.CreateBatchIdempotent(context.Background(), command, "batch-key", fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	replayedBatch, err := store.CreateBatchIdempotent(context.Background(), command, "batch-key", fixedNow)
	if err != nil || replayedBatch.ID != firstBatch.ID {
		t.Fatalf("batch replay: %+v %v", replayedBatch, err)
	}
	command.SeedLotRef = "DIFFERENT"
	_, err = store.CreateBatchIdempotent(context.Background(), command, "batch-key", fixedNow)
	if !apperr.IsCode(err, apperr.IdempotencyKeyReused) {
		t.Fatalf("expected batch key reuse, got %v", err)
	}
}

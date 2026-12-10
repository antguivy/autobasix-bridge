package jobs

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/autobasix/autobasix-bridge/internal/printer"
)

func TestStoreIdempotencyAndDeduplication(t *testing.T) {
	s := NewStore("")
	req := printer.PrintRequest{
		JobID:  "comanda:ticket-1",
		Type:   "network",
		Target: "192.168.1.50:9100",
		Format: "raw",
		Data:   "SGVsbG8=",
	}

	rec1, dedup1, conflict1 := s.Begin(req)
	if dedup1 || conflict1 {
		t.Fatalf("first Begin unexpected state: dedup=%v conflict=%v", dedup1, conflict1)
	}

	// Concurrent duplicate while still in flight -> conflict
	_, dedupInFlight, conflictInFlight := s.Begin(req)
	if dedupInFlight || !conflictInFlight {
		t.Fatalf("expected in-flight conflict, got dedup=%v conflict=%v", dedupInFlight, conflictInFlight)
	}

	s.Complete(rec1.ID, nil, req)

	// Duplicate after printed -> deduplicated = true
	rec2, dedup2, conflict2 := s.Begin(req)
	if !dedup2 || conflict2 {
		t.Fatalf("expected deduplicated=true after completion, got dedup=%v conflict=%v", dedup2, conflict2)
	}
	if rec2.DedupCount != 1 {
		t.Fatalf("expected DedupCount=1, got %d", rec2.DedupCount)
	}
}

func TestStoreRetryAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.json")
	s := NewStore(path)

	req := printer.PrintRequest{
		JobID:  "comanda:ticket-fail",
		Type:   "network",
		Target: "192.168.1.50:9100",
		Format: "raw",
		Data:   "SGVsbG8=",
	}

	rec, _, _ := s.Begin(req)
	s.Complete(rec.ID, errors.New("connection refused"), req)

	list, sum := s.List()
	if sum.Failed != 1 || len(list) != 1 || list[0].Status != StatusFailed {
		t.Fatalf("expected 1 failed job, got sum=%+v list=%+v", sum, list)
	}

	retryRec, retryReq, err := s.BeginRetry(rec.ID)
	if err != nil {
		t.Fatalf("BeginRetry failed: %v", err)
	}
	if retryRec.Attempts != 2 || retryReq.Data != req.Data {
		t.Fatalf("unexpected retry record/req: %+v", retryRec)
	}

	s.Complete(retryRec.ID, nil, retryReq)

	// Reload from disk and verify printed state persisted
	reloaded := NewStore(path)
	reloadedList, reloadedSum := reloaded.List()
	if reloadedSum.Printed != 1 || len(reloadedList) != 1 || reloadedList[0].Attempts != 2 {
		t.Fatalf("unexpected reloaded state: sum=%+v list=%+v", reloadedSum, reloadedList)
	}
}

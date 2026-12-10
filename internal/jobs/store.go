package jobs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/autobasix/autobasix-bridge/internal/printer"
)

const (
	StatusInFlight = "in_flight"
	StatusPrinted  = "printed"
	StatusFailed   = "failed"

	maxHistoryRecords     = 200
	maxRetryPayloads      = 20
	maxRetryPayloadBytes  = 10 << 20 // 10 MiB bounded retry cache
)

var (
	ErrJobNotFound       = errors.New("job not found")
	ErrJobNotFailed      = errors.New("only failed jobs can be retried")
	ErrRetryPayloadGone  = errors.New("retry payload is no longer available in memory")
)

type Record struct {
	ID          string    `json:"id"`
	ClientJobID string    `json:"client_job_id,omitempty"`
	Type        string    `json:"type"`
	Target      string    `json:"target"`
	Format      string    `json:"format"`
	JobName     string    `json:"job_name,omitempty"`
	Status      string    `json:"status"`
	Attempts    int       `json:"attempts"`
	DedupCount  int       `json:"dedup_count,omitempty"`
	Error       string    `json:"error,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Summary struct {
	Total    int `json:"total"`
	Printed  int `json:"printed"`
	Failed   int `json:"failed"`
	InFlight int `json:"in_flight"`
}

type retryEntry struct {
	req  printer.PrintRequest
	size int
}

type Store struct {
	mu           sync.Mutex
	filePath     string
	records      []Record // chronological order (oldest -> newest)
	retryOrder   []string
	retryCache   map[string]retryEntry
	retryBytes   int
	seq          atomic.Uint64
}

// NewStore creates a job store backed by filePath (if non-empty).
// On startup, any stale "in_flight" records from a previous crash are marked "failed".
func NewStore(filePath string) *Store {
	s := &Store{
		filePath:   filePath,
		records:    make([]Record, 0, 32),
		retryCache: make(map[string]retryEntry),
	}
	if filePath != "" {
		s.load()
	}
	return s
}

func DefaultPath() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = os.TempDir()
	}
	return filepath.Join(homeDir, ".autobasix", "jobs.json")
}

func (s *Store) load() {
	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		return
	}
	var loaded []Record
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return
	}
	dirty := false
	for i := range loaded {
		if loaded[i].Status == StatusInFlight {
			loaded[i].Status = StatusFailed
			loaded[i].Error = "agent restarted before job finished"
			dirty = true
		}
	}
	if len(loaded) > maxHistoryRecords {
		loaded = loaded[len(loaded)-maxHistoryRecords:]
		dirty = true
	}
	s.records = loaded
	if dirty {
		s.persistLocked()
	}
}

func (s *Store) persistLocked() {
	if s.filePath == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.filePath), 0755); err != nil {
		return
	}
	data, err := json.MarshalIndent(s.records, "", "  ")
	if err != nil {
		return
	}
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return
	}
	_ = os.Rename(tmp, s.filePath)
}

func (s *Store) nextID() string {
	n := s.seq.Add(1)
	return fmt.Sprintf("job-%d-%d", time.Now().UnixMilli(), n)
}

func (s *Store) findIndexByJobIDLocked(id string) int {
	for i := len(s.records) - 1; i >= 0; i-- {
		if s.records[i].ID == id || (s.records[i].ClientJobID != "" && s.records[i].ClientJobID == id) {
			return i
		}
	}
	return -1
}

// Begin registers a print job or detects duplicate execution by req.JobID.
// Returns (record, deduplicated, inFlightConflict).
func (s *Store) Begin(req printer.PrintRequest) (Record, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	clientJobID := strings.TrimSpace(req.JobID)
	if clientJobID != "" {
		if idx := s.findIndexByJobIDLocked(clientJobID); idx != -1 {
			rec := &s.records[idx]
			switch rec.Status {
			case StatusInFlight:
				return *rec, false, true
			case StatusPrinted:
				rec.DedupCount++
				rec.UpdatedAt = now
				s.persistLocked()
				return *rec, true, false
			case StatusFailed:
				rec.Status = StatusInFlight
				rec.Attempts++
				rec.Error = ""
				rec.UpdatedAt = now
				s.persistLocked()
				return *rec, false, false
			}
		}
	}

	id := clientJobID
	if id == "" {
		id = s.nextID()
	}

	opts := req.NormalizedOptions()
	rec := Record{
		ID:          id,
		ClientJobID: clientJobID,
		Type:        req.Type,
		Target:      req.Target,
		Format:      req.NormalizedFormat(),
		JobName:     opts.JobName,
		Status:      StatusInFlight,
		Attempts:    1,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	s.records = append(s.records, rec)
	if len(s.records) > maxHistoryRecords {
		evicted := s.records[0]
		s.records = s.records[1:]
		s.deleteRetryPayloadLocked(evicted.ID)
	}
	s.persistLocked()
	return rec, false, false
}

// Complete updates the job status to printed or failed, caching failed payloads for retry.
func (s *Store) Complete(id string, printErr error, req printer.PrintRequest) Record {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.findIndexByJobIDLocked(id)
	if idx == -1 {
		return Record{}
	}

	now := time.Now().UTC()
	rec := &s.records[idx]
	rec.UpdatedAt = now

	if printErr == nil {
		rec.Status = StatusPrinted
		rec.Error = ""
		s.deleteRetryPayloadLocked(rec.ID)
	} else {
		rec.Status = StatusFailed
		rec.Error = printErr.Error()
		s.putRetryPayloadLocked(rec.ID, req)
	}

	s.persistLocked()
	return *rec
}

// BeginRetry validates that a failed job can be retried and transitions it back to in_flight.
func (s *Store) BeginRetry(id string) (Record, printer.PrintRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.findIndexByJobIDLocked(id)
	if idx == -1 {
		return Record{}, printer.PrintRequest{}, ErrJobNotFound
	}
	rec := &s.records[idx]
	if rec.Status != StatusFailed {
		return Record{}, printer.PrintRequest{}, ErrJobNotFailed
	}
	entry, ok := s.retryCache[rec.ID]
	if !ok {
		return Record{}, printer.PrintRequest{}, ErrRetryPayloadGone
	}

	rec.Status = StatusInFlight
	rec.Attempts++
	rec.Error = ""
	rec.UpdatedAt = time.Now().UTC()
	s.persistLocked()
	return *rec, entry.req, nil
}

// List returns jobs newest-first along with summary counts.
func (s *Store) List() ([]Record, Summary) {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]Record, 0, len(s.records))
	var sum Summary
	sum.Total = len(s.records)
	for i := len(s.records) - 1; i >= 0; i-- {
		rec := s.records[i]
		out = append(out, rec)
		switch rec.Status {
		case StatusPrinted:
			sum.Printed++
		case StatusFailed:
			sum.Failed++
		case StatusInFlight:
			sum.InFlight++
		}
	}
	return out, sum
}

// Summary returns aggregate job counts.
func (s *Store) Summary() Summary {
	s.mu.Lock()
	defer s.mu.Unlock()

	var sum Summary
	sum.Total = len(s.records)
	for _, rec := range s.records {
		switch rec.Status {
		case StatusPrinted:
			sum.Printed++
		case StatusFailed:
			sum.Failed++
		case StatusInFlight:
			sum.InFlight++
		}
	}
	return sum
}

func (s *Store) deleteRetryPayloadLocked(id string) {
	entry, ok := s.retryCache[id]
	if !ok {
		return
	}
	s.retryBytes -= entry.size
	delete(s.retryCache, id)
	for i, oid := range s.retryOrder {
		if oid == id {
			s.retryOrder = append(s.retryOrder[:i], s.retryOrder[i+1:]...)
			break
		}
	}
}

func (s *Store) putRetryPayloadLocked(id string, req printer.PrintRequest) {
	size := len(req.Data)
	if size > maxRetryPayloadBytes {
		return
	}
	s.deleteRetryPayloadLocked(id)

	for (len(s.retryOrder) >= maxRetryPayloads || s.retryBytes+size > maxRetryPayloadBytes) && len(s.retryOrder) > 0 {
		oldest := s.retryOrder[0]
		s.deleteRetryPayloadLocked(oldest)
	}

	s.retryCache[id] = retryEntry{req: req, size: size}
	s.retryOrder = append(s.retryOrder, id)
	s.retryBytes += size
}

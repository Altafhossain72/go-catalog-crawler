package store

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
)

const maxStoredErrLen = 1024

// WALEvent is one immutable, append-only state-change record persisted on disk.
type WALEvent struct {
	Seq       int64           `json:"seq"`
	EventType string          `json:"event_type"` // "JOB"
	Timestamp time.Time       `json:"ts"`
	Job       domain.CrawlJob `json:"job"`
	Payload   string          `json:"payload,omitempty"`
}

// DeadLetterEntry records a permanently failed or manual-review job for ops triage.
type DeadLetterEntry struct {
	Timestamp  time.Time         `json:"timestamp"`
	ProductID  string            `json:"product_id"`
	ErrorClass domain.ErrorClass `json:"error_class"`
	Error      string            `json:"error"`
	Attempts   int               `json:"attempts"`
	Status     domain.JobStatus  `json:"status"`
}

// Store is an in-memory indexed, fsync-backed WAL job store with optimistic version
// fencing, owner-token leases, exclusive flock, and fail-closed durability semantics.
type Store struct {
	mu      sync.Mutex
	walPath string
	dlqPath string
	walFile *os.File
	closed  bool
	seq     int64
	jobs    map[string]*domain.CrawlJob
	nowFn   func() time.Time
}

// Open opens (or creates) the WAL file, acquires an exclusive non-blocking flock,
// and replays prior state idempotently.
func Open(walPath, dlqPath string) (*Store, error) {
	if walPath != "" {
		if err := os.MkdirAll(filepath.Dir(walPath), 0o700); err != nil {
			return nil, fmt.Errorf("create WAL dir: %w", err)
		}
	}
	if dlqPath != "" {
		if err := os.MkdirAll(filepath.Dir(dlqPath), 0o700); err != nil {
			return nil, fmt.Errorf("create DLQ dir: %w", err)
		}
	}

	s := &Store{
		walPath: walPath,
		dlqPath: dlqPath,
		jobs:    make(map[string]*domain.CrawlJob, 512),
		nowFn:   time.Now,
	}

	if walPath != "" {
		f, err := os.OpenFile(walPath, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
		if err != nil {
			return nil, fmt.Errorf("open WAL: %w", err)
		}
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("acquire exclusive lock on WAL %q: %w", walPath, err)
		}
		s.walFile = f
		if err := s.replayWAL(); err != nil {
			_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
			_ = f.Close()
			s.walFile = nil
			return nil, err
		}
	}
	return s, nil
}

// Close flushes, unlocks, and closes the WAL file descriptor cleanly.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.walFile == nil {
		return nil
	}
	syncErr := s.walFile.Sync()
	_ = syscall.Flock(int(s.walFile.Fd()), syscall.LOCK_UN)
	closeErr := s.walFile.Close()
	s.walFile = nil
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

// replayWAL tolerates ONLY a truncated trailing line (last line without valid JSON);
// mid-file corruption fails closed so silent state loss cannot go unnoticed.
func (s *Store) replayWAL() error {
	if _, err := s.walFile.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("seek WAL start: %w", err)
	}
	reader := bufio.NewReaderSize(s.walFile, 64*1024)

	var offset int64
	var lastGoodOffset int64
	var pendingErr error
	var pendingLine int
	lineNo := 0
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			lineNo++
			lineEnd := offset + int64(len(line))
			offset = lineEnd

			trimmed := bytes.TrimRight(line, "\r\n")
			if len(trimmed) > 0 {
				// A previous line failed to parse and was NOT the final line => mid-file corruption!
				if pendingErr != nil {
					return fmt.Errorf("WAL mid-file corruption at line %d: %w", pendingLine, pendingErr)
				}
				var ev WALEvent
				if err := json.Unmarshal(trimmed, &ev); err != nil {
					pendingErr = err
					pendingLine = lineNo
				} else {
					if ev.Seq > s.seq {
						s.seq = ev.Seq
					}
					if ev.EventType == "JOB" && ev.Job.ProductID != "" {
						cur, exists := s.jobs[ev.Job.ProductID]
						if !exists || ev.Job.Version >= cur.Version {
							cp := cloneJob(ev.Job)
							s.jobs[ev.Job.ProductID] = &cp
						}
					}
					lastGoodOffset = lineEnd
				}
			} else if pendingErr == nil {
				lastGoodOffset = lineEnd
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fmt.Errorf("read WAL: %w", readErr)
		}
	}
	if pendingErr != nil {
		// Truncated trailing line from a crash mid-write: truncate safely back to last good newline
		// so subsequent appends never embed garbage mid-file.
		if err := s.walFile.Truncate(lastGoodOffset); err != nil {
			return fmt.Errorf("truncate corrupt WAL tail at offset %d: %w", lastGoodOffset, err)
		}
		if err := s.walFile.Sync(); err != nil {
			return fmt.Errorf("sync truncated WAL: %w", err)
		}
		if _, err := s.walFile.Seek(lastGoodOffset, io.SeekStart); err != nil {
			return fmt.Errorf("seek truncated WAL: %w", err)
		}
		return nil
	}
	if _, err := s.walFile.Seek(0, io.SeekEnd); err != nil {
		return fmt.Errorf("seek WAL end: %w", err)
	}
	return nil
}

// RegisterDiscovered idempotently registers a product job at DISCOVERED.
func (s *Store) RegisterDiscovered(productID, sourceTaxonomy string) (created bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false, os.ErrClosed
	}
	if _, exists := s.jobs[productID]; exists {
		return false, nil
	}
	if err := domain.ValidateTransition("", domain.StatusDiscovered); err != nil {
		return false, err
	}
	job := domain.CrawlJob{
		ProductID:      productID,
		SourceTaxonomy: sourceTaxonomy,
		Status:         domain.StatusDiscovered,
		Version:        1,
		UpdatedAt:      s.nowFn().UTC(),
	}
	if err := s.appendLocked("JOB", job, ""); err != nil {
		return false, err
	}
	cp := cloneJob(job)
	s.jobs[productID] = &cp
	return true, nil
}

// Claim acquires an owner-fenced lease on a job if claimable (DISCOVERED,
// FAILED_RETRYABLE, or an expired IN_FLIGHT lease).
func (s *Store) Claim(productID string, leaseTTL time.Duration) (job domain.CrawlJob, ownerToken string, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return domain.CrawlJob{}, "", false, os.ErrClosed
	}
	if leaseTTL <= 0 {
		return domain.CrawlJob{}, "", false, fmt.Errorf("leaseTTL must be positive, got %s", leaseTTL)
	}
	cur, exists := s.jobs[productID]
	if !exists || cur.Status.IsTerminal() {
		return domain.CrawlJob{}, "", false, nil
	}
	now := s.nowFn().UTC()
	reclaiming := cur.Status == domain.StatusInFlight
	if reclaiming {
		if !domain.CanReclaimExpiredLease(cur.Status) || (cur.LeaseUntil != nil && now.Before(*cur.LeaseUntil)) {
			return domain.CrawlJob{}, "", false, nil
		}
	} else if err := domain.ValidateTransition(cur.Status, domain.StatusInFlight); err != nil {
		return domain.CrawlJob{}, "", false, err
	}

	token, err := newOwnerToken()
	if err != nil {
		return domain.CrawlJob{}, "", false, fmt.Errorf("generate owner token: %w", err)
	}
	until := now.Add(leaseTTL)
	next := cloneJob(*cur)
	next.Status = domain.StatusInFlight
	next.Version++
	next.Attempts++
	next.ClaimOwner = token
	next.LeaseUntil = &until
	next.UpdatedAt = now

	if err := s.appendLocked("JOB", next, ""); err != nil {
		return domain.CrawlJob{}, "", false, err
	}
	stored := cloneJob(next)
	s.jobs[productID] = &stored
	return cloneJob(next), token, true, nil
}

// Transition advances a leased job using strict owner-token + optimistic version fencing.
// Disallows empty owner tokens and disallows entering StatusInFlight (Claim only).
func (s *Store) Transition(productID, ownerToken string, expectedVersion int64, to domain.JobStatus, errClass domain.ErrorClass, errMsg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return os.ErrClosed
	}
	if ownerToken == "" {
		return domain.NewError(domain.ErrClassInvalidTransition, "", "owner token is required for transition", nil)
	}
	if to == domain.StatusInFlight {
		return domain.NewError(domain.ErrClassInvalidTransition, "", "use Claim to enter IN_FLIGHT", nil)
	}
	cur, exists := s.jobs[productID]
	if !exists {
		return domain.NewError(domain.ErrClassNotFound, "", "job not found: "+productID, nil)
	}
	if cur.ClaimOwner == "" || cur.ClaimOwner != ownerToken || cur.Version != expectedVersion {
		return domain.NewError(domain.ErrClassInvalidTransition, "",
			fmt.Sprintf("fencing check failed for %s (owner match=%v, version %d!=%d)",
				productID, cur.ClaimOwner == ownerToken, expectedVersion, cur.Version), nil)
	}
	if err := domain.ValidateTransition(cur.Status, to); err != nil {
		return err
	}

	if len(errMsg) > maxStoredErrLen {
		errMsg = errMsg[:maxStoredErrLen] + "...(truncated)"
	}

	next := cloneJob(*cur)
	next.Status = to
	next.Version++
	next.ClaimOwner = ""
	next.LeaseUntil = nil
	next.LastErrorClass = errClass
	next.LastError = errMsg
	next.UpdatedAt = s.nowFn().UTC()

	if err := s.appendLocked("JOB", next, errMsg); err != nil {
		return err
	}
	stored := cloneJob(next)
	s.jobs[productID] = &stored

	if to == domain.StatusFailedPermanent || to == domain.StatusManualReview {
		if dlqErr := s.appendDLQLocked(DeadLetterEntry{
			Timestamp:  next.UpdatedAt,
			ProductID:  next.ProductID,
			ErrorClass: errClass,
			Error:      errMsg,
			Attempts:   next.Attempts,
			Status:     to,
		}); dlqErr != nil {
			return fmt.Errorf("append DLQ for %s: %w", productID, dlqErr)
		}
	}
	return nil
}

// Snapshot returns deep copies of all jobs for audit/reporting.
func (s *Store) Snapshot() []domain.CrawlJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.CrawlJob, 0, len(s.jobs))
	for _, j := range s.jobs {
		out = append(out, cloneJob(*j))
	}
	return out
}

// Get returns a deep copy of one job.
func (s *Store) Get(productID string) (domain.CrawlJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[productID]
	if !ok {
		return domain.CrawlJob{}, false
	}
	return cloneJob(*j), true
}

func (s *Store) appendLocked(evType string, job domain.CrawlJob, payload string) error {
	if s.walFile == nil {
		return nil // memory-only test mode
	}
	nextSeq := s.seq + 1
	ev := WALEvent{
		Seq:       nextSeq,
		EventType: evType,
		Timestamp: s.nowFn().UTC(),
		Job:       job,
		Payload:   payload,
	}
	data, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	data = append(data, '\n')

	off, err := s.walFile.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	n, err := s.walFile.Write(data)
	if err != nil || n != len(data) {
		_ = s.walFile.Truncate(off)
		_, _ = s.walFile.Seek(off, io.SeekStart)
		if err != nil {
			return err
		}
		return io.ErrShortWrite
	}
	if err := s.walFile.Sync(); err != nil {
		return err
	}
	s.seq = nextSeq
	return nil
}

func (s *Store) appendDLQLocked(entry DeadLetterEntry) error {
	if s.dlqPath == "" {
		return nil
	}
	f, err := os.OpenFile(s.dlqPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	data, err := json.Marshal(entry)
	if err != nil {
		_ = f.Close()
		return err
	}
	data = append(data, '\n')
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	syncErr := f.Sync()
	closeErr := f.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

func cloneJob(j domain.CrawlJob) domain.CrawlJob {
	if j.LeaseUntil != nil {
		t := *j.LeaseUntil
		j.LeaseUntil = &t
	}
	return j
}

func newOwnerToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

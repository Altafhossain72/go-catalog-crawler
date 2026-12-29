package store_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
	"github.com/Altafhossain72/go-catalog-crawler/internal/store"
)

func TestStoreFencingPreventsZombieOverwrite(t *testing.T) {
	dir := t.TempDir()
	wal := filepath.Join(dir, "state.wal")
	dlq := filepath.Join(dir, "dlq.jsonl")

	st, err := store.Open(wal, dlq)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	created, err := st.RegisterDiscovered("HB9386", "メンズ-ウェア・服")
	if err != nil || !created {
		t.Fatalf("expected created=true, err=%v", err)
	}

	// Idempotent re-register must be a no-op.
	created2, err := st.RegisterDiscovered("HB9386", "メンズ-ウェア・服")
	if err != nil || created2 {
		t.Fatalf("expected duplicate register no-op, got created=%v err=%v", created2, err)
	}

	// Worker A claims with tiny lease.
	jobA, tokA, ok, err := st.Claim("HB9386", 10*time.Millisecond)
	if err != nil || !ok {
		t.Fatalf("worker A claim failed: ok=%v err=%v", ok, err)
	}

	// Wait for lease to expire; Worker B reclaims.
	time.Sleep(20 * time.Millisecond)
	jobB, tokB, ok, err := st.Claim("HB9386", 5*time.Second)
	if err != nil || !ok {
		t.Fatalf("worker B reclaim failed: ok=%v err=%v", ok, err)
	}
	if tokA == tokB || jobB.Version <= jobA.Version {
		t.Fatalf("expected new owner token & higher version")
	}

	// Zombie Worker A tries to commit -> MUST BE REJECTED by fencing!
	if err := st.Transition("HB9386", tokA, jobA.Version, domain.StatusCompleted, "", ""); err == nil {
		t.Fatalf("expected zombie worker transition to be rejected")
	}

	// Worker B succeeds.
	if err := st.Transition("HB9386", tokB, jobB.Version, domain.StatusCompleted, "", ""); err != nil {
		t.Fatalf("worker B transition failed: %v", err)
	}

	// Terminal job cannot be re-claimed.
	if _, _, ok, _ := st.Claim("HB9386", time.Second); ok {
		t.Fatalf("expected COMPLETED job to be non-claimable")
	}

	// Re-open WAL from disk and verify durable recovery!
	_ = st.Close()
	st2, err := store.Open(wal, dlq)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	got, exists := st2.Get("HB9386")
	if !exists || got.Status != domain.StatusCompleted {
		t.Fatalf("WAL replay failed: exists=%v status=%s", exists, got.Status)
	}

	// Empty owner token transition on unclaimed job must fail.
	_, _ = st2.RegisterDiscovered("NEW1", "x")
	if err := st2.Transition("NEW1", "", 1, domain.StatusFailedPermanent, domain.ErrClassParse, "bad"); err == nil {
		t.Fatalf("expected empty owner token transition rejected")
	}
	// Transition after Close must fail closed with error.
	_ = st2.Close()
	if _, err := st2.RegisterDiscovered("AFTER", "x"); err == nil {
		t.Fatalf("expected write after Close to fail closed")
	}
}

func TestStoreTornTailTruncateAndMidFileCorruption(t *testing.T) {
	dir := t.TempDir()
	wal := filepath.Join(dir, "state.wal")
	dlq := filepath.Join(dir, "dlq.jsonl")

	st, err := store.Open(wal, dlq)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.RegisterDiscovered("KEEP1", "mens"); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// Simulate a crash mid-write leaving a truncated trailing line (no newline).
	f, err := os.OpenFile(wal, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"seq":99,"event_type":"JOB","job":{"product_id":"PART`); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	// Reopening must recover and physically truncate the torn tail before appending.
	st2, err := store.Open(wal, dlq)
	if err != nil {
		t.Fatalf("expected torn tail recovery, got: %v", err)
	}
	if _, err := st2.RegisterDiscovered("AFTER1", "mens"); err != nil {
		t.Fatalf("append after torn-tail recovery failed: %v", err)
	}
	if err := st2.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopening a second time must succeed cleanly (no mid-file garbage left behind).
	st3, err := store.Open(wal, dlq)
	if err != nil {
		t.Fatalf("reopen after post-recovery append failed: %v", err)
	}
	if _, ok := st3.Get("KEEP1"); !ok {
		t.Fatalf("expected KEEP1 preserved")
	}
	if _, ok := st3.Get("AFTER1"); !ok {
		t.Fatalf("expected AFTER1 preserved")
	}
	_ = st3.Close()

	// Corrupt a middle line (valid line after invalid line) -> MUST fail closed.
	raw, err := os.ReadFile(wal)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 2 {
		t.Fatalf("expected at least 2 WAL lines, got %d", len(lines))
	}
	corrupted := lines[0] + "\n{not-valid-json\n" + lines[1] + "\n"
	if err := os.WriteFile(wal, []byte(corrupted), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(wal, dlq); err == nil {
		t.Fatalf("expected mid-file corruption to fail closed")
	}
}

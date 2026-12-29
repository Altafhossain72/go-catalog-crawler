package resilience_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
	"github.com/Altafhossain72/go-catalog-crawler/internal/resilience"
)

func TestCircuitBreakerChaosLifecycle(t *testing.T) {
	now := time.Now()
	var trips atomic.Int32
	cb := resilience.NewCircuitBreaker(
		"test", 0.5, 4, 10*time.Second, 2*time.Second,
		resilience.WithClock(func() time.Time { return now }),
		resilience.WithStateChangeHook(func(_ string, _, to resilience.CircuitState) {
			if to == resilience.CircuitOpen {
				trips.Add(1)
			}
		}),
	)

	// 2 failures + 2 successes => 50% ratio => trips OPEN.
	for i := 0; i < 4; i++ {
		rec, err := cb.Allow()
		if err != nil {
			t.Fatalf("unexpected open circuit at i=%d: %v", i, err)
		}
		if i < 2 {
			rec(100*time.Millisecond, domain.ClassifyHTTPStatus(503, "http://x", 0))
		} else {
			rec(100*time.Millisecond, nil)
		}
	}
	if cb.State() != resilience.CircuitOpen {
		t.Fatalf("expected OPEN, got %s", cb.State())
	}
	if _, err := cb.Allow(); domain.ClassOf(err) != domain.ErrClassCircuitOpen {
		t.Fatalf("expected CIRCUIT_OPEN, got %v", err)
	}

	// After cooldown: exactly one half-open probe allowed.
	now = now.Add(11 * time.Second)
	probeRec, err := cb.Allow()
	if err != nil {
		t.Fatalf("expected half-open probe allowed: %v", err)
	}
	if _, err2 := cb.Allow(); domain.ClassOf(err2) != domain.ErrClassCircuitOpen {
		t.Fatalf("expected second concurrent half-open probe rejected, got %v", err2)
	}
	probeRec(50*time.Millisecond, nil)
	if cb.State() != resilience.CircuitClosed {
		t.Fatalf("expected CLOSED after successful probe, got %s", cb.State())
	}
	if trips.Load() != 1 {
		t.Fatalf("expected 1 trip, got %d", trips.Load())
	}
}

func TestCircuitBreakerSlowCallTrip(t *testing.T) {
	cb := resilience.NewCircuitBreaker("slow", 0.5, 4, 5*time.Second, 200*time.Millisecond)
	for i := 0; i < 4; i++ {
		rec, err := cb.Allow()
		if err != nil {
			t.Fatalf("unexpected reject: %v", err)
		}
		rec(500*time.Millisecond, nil) // HTTP 200 but slow!
	}
	if cb.State() != resilience.CircuitOpen {
		t.Fatalf("expected slow calls to trip circuit OPEN, got %s", cb.State())
	}
}

func TestRetryStopsImmediatelyOnBlockedWAF(t *testing.T) {
	attempts := 0
	err := resilience.Do(context.Background(), resilience.RetryPolicy{
		MaxAttempts: 5,
		BaseDelay:   time.Millisecond,
		MaxDelay:    5 * time.Millisecond,
	}, func(_ context.Context, _ int) error {
		attempts++
		return domain.ClassifyHTTPStatus(403, "https://www.adidas.jp/x", 0)
	})
	if attempts != 1 {
		t.Fatalf("403 BLOCKED_WAF must NOT be blind-retried; got %d attempts", attempts)
	}
	if domain.ClassOf(err) != domain.ErrClassBlocked {
		t.Fatalf("expected ErrClassBlocked, got %v", err)
	}
}

func TestRetryRespectsContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	attempts := 0
	err := resilience.Do(ctx, resilience.RetryPolicy{
		MaxAttempts: 5,
		BaseDelay:   2 * time.Second,
		MaxDelay:    5 * time.Second,
	}, func(_ context.Context, _ int) error {
		attempts++
		cancel()
		return domain.ClassifyHTTPStatus(500, "http://x", 0)
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestBoundedSetMemoryCap(t *testing.T) {
	s := resilience.NewBoundedSet(50)
	for i := 0; i < 5000; i++ {
		s.Add(string(rune('a'+(i%26))) + "-" + string(rune(i)))
	}
	if s.Len() != 50 {
		t.Fatalf("expected bounded LRU size 50, got %d", s.Len())
	}
}

func TestRateLimiterAndBulkheadConcurrency(t *testing.T) {
	bh := resilience.NewBulkhead(3)
	rl := resilience.NewRateLimiter(1000, 10)
	var active, peak atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := rl.Wait(context.Background()); err != nil {
				t.Errorf("rate limit err: %v", err)
				return
			}
			rel, err := bh.Acquire(context.Background())
			if err != nil {
				t.Errorf("bulkhead err: %v", err)
				return
			}
			cur := active.Add(1)
			for {
				p := peak.Load()
				if cur <= p || peak.CompareAndSwap(p, cur) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
			active.Add(-1)
			rel()
		}()
	}
	wg.Wait()
	if peak.Load() > 3 {
		t.Fatalf("bulkhead violated: peak=%d > 3", peak.Load())
	}
}

func TestCircuitBreakerHookCanCallStateWithoutDeadlock(t *testing.T) {
	var cb *resilience.CircuitBreaker
	done := make(chan struct{})
	cb = resilience.NewCircuitBreaker("hook", 0.5, 2, time.Second, 0,
		resilience.WithStateChangeHook(func(_ string, _, _ resilience.CircuitState) {
			_ = cb.State() // would deadlock if mutex were held!
			close(done)
		}),
	)
	for i := 0; i < 2; i++ {
		rec, _ := cb.Allow()
		rec(time.Millisecond, domain.ClassifyHTTPStatus(500, "http://x", 0))
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatalf("circuit breaker deadlocked calling State() inside hook")
	}
}

func TestRateLimiterPenalizeResetsRefillNoBurst(t *testing.T) {
	rl := resilience.NewRateLimiter(10, 5)
	rl.SetMaxPenalty(100 * time.Millisecond)
	rl.Penalize(5 * time.Second) // capped to 100ms
	start := time.Now()
	if err := rl.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 90*time.Millisecond || elapsed > 500*time.Millisecond {
		t.Fatalf("expected capped ~100ms cooldown, got %s", elapsed)
	}
}

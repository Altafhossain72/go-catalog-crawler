package resilience

import (
	"context"
	"math/rand/v2"
	"sync"
	"time"
)

const defaultMaxPenalty = 60 * time.Second

// RateLimiter is a thread-safe token bucket with adaptive upstream backoff.
// Penalize advances lastRefill to cooldownUntil and adds jitter so waking workers
// cannot fire a synchronized full-burst thundering herd when a cooldown ends.
type RateLimiter struct {
	mu            sync.Mutex
	rate          float64
	burst         float64
	tokens        float64
	lastRefill    time.Time
	cooldownUntil time.Time
	maxPenalty    time.Duration
	nowFn         func() time.Time
}

// NewRateLimiter creates a token-bucket limiter refilling at ratePerSec tokens/s.
func NewRateLimiter(ratePerSec float64, burst int) *RateLimiter {
	now := time.Now()
	if ratePerSec <= 0 {
		ratePerSec = 1
	}
	if burst <= 0 {
		burst = 1
	}
	return &RateLimiter{
		rate:       ratePerSec,
		burst:      float64(burst),
		tokens:     float64(burst),
		lastRefill: now,
		maxPenalty: defaultMaxPenalty,
		nowFn:      time.Now,
	}
}

// SetMaxPenalty bounds adaptive cooldowns so malicious/buggy Retry-After headers
// cannot freeze the entire crawler indefinitely.
func (r *RateLimiter) SetMaxPenalty(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if d > 0 {
		r.maxPenalty = d
	}
}

// Penalize pauses token issuance globally for at least d (capped at maxPenalty),
// adding up to 20% positive jitter and resetting lastRefill so no burst accumulates.
func (r *RateLimiter) Penalize(d time.Duration) {
	if d <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.maxPenalty > 0 && d > r.maxPenalty {
		d = r.maxPenalty
	}
	// Up to 20% jitter spreads waking workers smoothly.
	if d >= 10*time.Millisecond {
		jitter := time.Duration(rand.Int64N(int64(d/5) + 1))
		d += jitter
		if r.maxPenalty > 0 && d > r.maxPenalty {
			d = r.maxPenalty
		}
	}
	until := r.nowFn().Add(d)
	if until.After(r.cooldownUntil) {
		r.cooldownUntil = until
	}
	if r.cooldownUntil.After(r.lastRefill) {
		r.lastRefill = r.cooldownUntil
	}
	r.tokens = 0
}

// Wait blocks until one token is acquired or ctx is canceled.
func (r *RateLimiter) Wait(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		r.mu.Lock()
		now := r.nowFn()
		if now.Before(r.cooldownUntil) {
			wait := r.cooldownUntil.Sub(now)
			r.mu.Unlock()
			if err := sleepWithContext(ctx, wait); err != nil {
				return err
			}
			continue
		}

		elapsed := now.Sub(r.lastRefill).Seconds()
		if elapsed > 0 {
			r.tokens += elapsed * r.rate
			if r.tokens > r.burst {
				r.tokens = r.burst
			}
			r.lastRefill = now
		}

		if r.tokens >= 1.0 {
			r.tokens -= 1.0
			r.mu.Unlock()
			return nil
		}

		needed := 1.0 - r.tokens
		wait := time.Duration(needed / r.rate * float64(time.Second))
		if wait < time.Millisecond {
			wait = time.Millisecond
		}
		r.mu.Unlock()

		if err := sleepWithContext(ctx, wait); err != nil {
			return err
		}
	}
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

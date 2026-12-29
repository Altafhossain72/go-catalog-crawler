package resilience

import (
	"context"
	"math"
	"math/rand/v2"
	"time"

	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
)

// RetryPolicy configures bounded exponential backoff with equal jitter.
type RetryPolicy struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
	OnRetry     func(attempt int, delay time.Duration, err error)
}

// Do executes fn with bounded retries.
// Non-retryable errors (including BLOCKED_WAF / 403 and PARSE_ERROR) abort immediately.
// Respects Retry-After hints and context cancellation without leaking timers.
func Do(ctx context.Context, p RetryPolicy, fn func(ctx context.Context, attempt int) error) error {
	maxAttempts := p.MaxAttempts
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		err := fn(ctx, attempt)
		if err == nil {
			return nil
		}
		lastErr = err

		if !domain.IsRetryable(err) || attempt == maxAttempts {
			return err
		}

		delay := BackoffDelay(attempt, p.BaseDelay, p.MaxDelay, domain.RetryAfterOf(err))
		if p.OnRetry != nil {
			p.OnRetry(attempt, delay, err)
		}
		if sleepErr := sleepWithContext(ctx, delay); sleepErr != nil {
			return sleepErr
		}
	}
	return lastErr
}

// BackoffDelay computes equal-jitter exponential backoff, respecting Retry-After floor.
func BackoffDelay(attempt int, base, maxDelay, retryAfter time.Duration) time.Duration {
	if base <= 0 {
		base = 100 * time.Millisecond
	}
	if maxDelay < base {
		maxDelay = base
	}
	pow := math.Pow(2, float64(attempt-1))
	capDelay := time.Duration(float64(base) * pow)
	if capDelay <= 0 || capDelay > maxDelay {
		capDelay = maxDelay
	}
	// Equal jitter in [capDelay/2, capDelay] prevents synchronized retry storms.
	half := capDelay / 2
	jittered := half
	if half > 0 {
		jittered += time.Duration(rand.Int64N(int64(half) + 1))
	}
	if retryAfter > jittered {
		if retryAfter > maxDelay {
			return maxDelay
		}
		return retryAfter
	}
	return jittered
}

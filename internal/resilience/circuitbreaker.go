package resilience

import (
	"fmt"
	"sync"
	"time"

	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
)

// CircuitState represents the circuit breaker lifecycle.
type CircuitState string

const (
	CircuitClosed   CircuitState = "CLOSED"
	CircuitOpen     CircuitState = "OPEN"
	CircuitHalfOpen CircuitState = "HALF_OPEN"
)

// CircuitBreaker protects upstream services and prevents cascading failure loops.
// Guarantees:
//   - State-change hooks execute AFTER releasing cb.mu (never deadlocks if hook calls State()).
//   - Record callbacks are guarded by sync.Once and generation epoch (no stale pollution).
//   - Half-open probe times out after openDuration if a caller panics/leaks its callback.
type CircuitBreaker struct {
	mu              sync.Mutex
	name            string
	state           CircuitState
	epoch           uint64
	failureRate     float64
	minRequests     int
	openDuration    time.Duration
	slowCall        time.Duration
	totalRequests   int
	failedRequests  int
	slowRequests    int
	openedAt        time.Time
	halfOpenInFly   bool
	halfOpenSince   time.Time
	nowFn           func() time.Time
	onStateChangeFn func(name string, from, to CircuitState)
}

// CircuitOption customizes a CircuitBreaker.
type CircuitOption func(*CircuitBreaker)

// WithClock overrides time.Now (useful for deterministic chaos tests).
func WithClock(fn func() time.Time) CircuitOption {
	return func(cb *CircuitBreaker) { cb.nowFn = fn }
}

// WithStateChangeHook registers a transition observer invoked outside the lock.
func WithStateChangeHook(fn func(name string, from, to CircuitState)) CircuitOption {
	return func(cb *CircuitBreaker) { cb.onStateChangeFn = fn }
}

// NewCircuitBreaker constructs a circuit breaker.
func NewCircuitBreaker(name string, failureRate float64, minRequests int, openDuration, slowCall time.Duration, opts ...CircuitOption) *CircuitBreaker {
	cb := &CircuitBreaker{
		name:         name,
		state:        CircuitClosed,
		failureRate:  failureRate,
		minRequests:  minRequests,
		openDuration: openDuration,
		slowCall:     slowCall,
		nowFn:        time.Now,
	}
	for _, opt := range opts {
		opt(cb)
	}
	return cb
}

// State returns the current breaker state.
func (cb *CircuitBreaker) State() CircuitState {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return cb.state
}

// Allow checks whether a request is permitted right now.
// Returns an idempotent record callback when permitted, or ErrClassCircuitOpen when rejected.
func (cb *CircuitBreaker) Allow() (func(elapsed time.Duration, err error), error) {
	cb.mu.Lock()
	now := cb.nowFn()

	var hook func(string, CircuitState, CircuitState)
	var from, to CircuitState

	switch cb.state {
	case CircuitOpen:
		if now.Sub(cb.openedAt) < cb.openDuration {
			cb.mu.Unlock()
			return nil, domain.NewError(domain.ErrClassCircuitOpen, "",
				fmt.Sprintf("circuit breaker %q is OPEN", cb.name), nil)
		}
		from, to, hook = cb.transitionLocked(CircuitHalfOpen)
		cb.halfOpenInFly = true
		cb.halfOpenSince = now
		epoch := cb.epoch
		cb.mu.Unlock()
		if hook != nil {
			hook(cb.name, from, to)
		}
		var once sync.Once
		return func(elapsed time.Duration, err error) {
			once.Do(func() { cb.recordHalfOpen(epoch, elapsed, err) })
		}, nil

	case CircuitHalfOpen:
		if cb.halfOpenInFly && now.Sub(cb.halfOpenSince) < cb.openDuration {
			cb.mu.Unlock()
			return nil, domain.NewError(domain.ErrClassCircuitOpen, "",
				fmt.Sprintf("circuit breaker %q is HALF_OPEN (probe in flight)", cb.name), nil)
		}
		// Previous probe either completed or stalled past openDuration; issue a fresh probe epoch.
		cb.epoch++
		cb.halfOpenInFly = true
		cb.halfOpenSince = now
		epoch := cb.epoch
		cb.mu.Unlock()
		var once sync.Once
		return func(elapsed time.Duration, err error) {
			once.Do(func() { cb.recordHalfOpen(epoch, elapsed, err) })
		}, nil

	default:
		epoch := cb.epoch
		cb.mu.Unlock()
		var once sync.Once
		return func(elapsed time.Duration, err error) {
			once.Do(func() { cb.recordClosed(epoch, elapsed, err) })
		}, nil
	}
}

func (cb *CircuitBreaker) recordHalfOpen(epoch uint64, elapsed time.Duration, err error) {
	cb.mu.Lock()
	if cb.state != CircuitHalfOpen || cb.epoch != epoch {
		cb.mu.Unlock()
		return
	}
	cb.halfOpenInFly = false

	var from, to CircuitState
	var hook func(string, CircuitState, CircuitState)
	if err != nil && domain.TripsCircuit(err) {
		cb.openedAt = cb.nowFn()
		from, to, hook = cb.transitionLocked(CircuitOpen)
	} else if cb.slowCall > 0 && elapsed > cb.slowCall {
		cb.openedAt = cb.nowFn()
		from, to, hook = cb.transitionLocked(CircuitOpen)
	} else {
		cb.resetCountersLocked()
		from, to, hook = cb.transitionLocked(CircuitClosed)
	}
	cb.mu.Unlock()
	if hook != nil {
		hook(cb.name, from, to)
	}
}

func (cb *CircuitBreaker) recordClosed(epoch uint64, elapsed time.Duration, err error) {
	cb.mu.Lock()
	if cb.state != CircuitClosed || cb.epoch != epoch {
		cb.mu.Unlock()
		return
	}
	cb.totalRequests++
	if err != nil && domain.TripsCircuit(err) {
		cb.failedRequests++
	}
	if cb.slowCall > 0 && elapsed > cb.slowCall {
		cb.slowRequests++
	}
	if cb.totalRequests >= cb.minRequests*4 {
		cb.totalRequests = (cb.totalRequests + 1) / 2
		cb.failedRequests /= 2
		cb.slowRequests /= 2
	}

	var from, to CircuitState
	var hook func(string, CircuitState, CircuitState)
	if cb.totalRequests >= cb.minRequests {
		failRatio := float64(cb.failedRequests) / float64(cb.totalRequests)
		slowRatio := float64(cb.slowRequests) / float64(cb.totalRequests)
		if failRatio >= cb.failureRate || (cb.slowCall > 0 && slowRatio >= cb.failureRate) {
			cb.openedAt = cb.nowFn()
			from, to, hook = cb.transitionLocked(CircuitOpen)
		}
	}
	cb.mu.Unlock()
	if hook != nil {
		hook(cb.name, from, to)
	}
}

func (cb *CircuitBreaker) resetCountersLocked() {
	cb.totalRequests = 0
	cb.failedRequests = 0
	cb.slowRequests = 0
}

func (cb *CircuitBreaker) transitionLocked(to CircuitState) (CircuitState, CircuitState, func(string, CircuitState, CircuitState)) {
	from := cb.state
	if from == to {
		return from, to, nil
	}
	cb.state = to
	cb.epoch++
	return from, to, cb.onStateChangeFn
}

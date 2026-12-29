package resilience

import (
	"context"
	"sync"
)

// Bulkhead bounds concurrent upstream calls to protect file descriptors,
// heap memory, and target site capacity under traffic spikes.
type Bulkhead struct {
	sem chan struct{}
}

// NewBulkhead creates a bounded semaphore of size maxConcurrent (minimum 1).
func NewBulkhead(maxConcurrent int) *Bulkhead {
	if maxConcurrent <= 0 {
		maxConcurrent = 1
	}
	return &Bulkhead{sem: make(chan struct{}, maxConcurrent)}
}

// Acquire waits for a concurrency slot or returns ctx.Err().
// Checks ctx.Err() first to avoid Go select pseudo-random bias when already canceled.
// Returned release func is concurrency-safe and idempotent via sync.Once.
func (b *Bulkhead) Acquire(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case b.sem <- struct{}{}:
		var once sync.Once
		return func() {
			once.Do(func() { <-b.sem })
		}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

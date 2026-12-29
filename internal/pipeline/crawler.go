package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/Altafhossain72/go-catalog-crawler/internal/config"
	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
	"github.com/Altafhossain72/go-catalog-crawler/internal/resilience"
	"github.com/Altafhossain72/go-catalog-crawler/internal/store"
	"github.com/Altafhossain72/go-catalog-crawler/internal/transport"
)

var errTargetReached = errors.New("target max product count reached")

// Crawler coordinates discovery, deduplication, resilient fetching, state-machine
// checkpointing, parsing, and structured observability.
type Crawler struct {
	cfg     config.Config
	client  transport.Client
	store   *store.Store
	metrics *Metrics
	logger  *slog.Logger

	limiter  *resilience.RateLimiter
	bulkhead *resilience.Bulkhead
	breaker  *resilience.CircuitBreaker
	dedup    *resilience.BoundedSet
	adapter  SiteAdapter
}

// New constructs a production-configured Crawler wired to a SiteAdapter.
func New(cfg config.Config, client transport.Client, st *store.Store, metrics *Metrics, logger *slog.Logger, adapter SiteAdapter) *Crawler {
	if logger == nil {
		logger = slog.Default()
	}
	if metrics == nil {
		metrics = NewMetrics()
	}
	cb := resilience.NewCircuitBreaker(
		cfg.BaseURL,
		cfg.CBFailureRate,
		cfg.CBMinRequests,
		cfg.CBOpenDuration,
		cfg.CBSlowCall,
		resilience.WithStateChangeHook(func(name string, from, to resilience.CircuitState) {
			logger.Warn("circuit state changed", "breaker", name, "from", from, "to", to)
			if to == resilience.CircuitOpen {
				metrics.CircuitTrips.Add(1)
			}
		}),
	)
	rl := resilience.NewRateLimiter(cfg.RatePerSecond, cfg.RateBurst)
	if cfg.MaxPenalty > 0 {
		rl.SetMaxPenalty(cfg.MaxPenalty)
	}
	return &Crawler{
		cfg:      cfg,
		client:   client,
		store:    st,
		metrics:  metrics,
		logger:   logger,
		limiter:  rl,
		bulkhead: resilience.NewBulkhead(cfg.MaxInFlight),
		breaker:  cb,
		dedup:    resilience.NewBoundedSet(max(cfg.TargetMax*4, 10000)),
		adapter:  adapter,
	}
}

// RunHTTP executes live discovery + bounded worker pool crawling against cfg.BaseURL.
// Strictly honors cfg.TargetMax and graceful shutdown on ctx cancellation without
// corrupting job state in the WAL.
func (c *Crawler) RunHTTP(ctx context.Context) ([]domain.ProductRecord, error) {
	if c.client == nil {
		return nil, fmt.Errorf("HTTP client is nil in http mode")
	}
	if c.adapter == nil {
		return nil, fmt.Errorf("site adapter is nil")
	}
	seeds, err := c.discover(ctx)
	if err != nil {
		return nil, err
	}
	c.logger.Info("discovery complete", "seeds", len(seeds), "target_max", c.cfg.TargetMax)

	jobs := make(chan domain.TaxonomySeed, min(len(seeds), c.cfg.Workers*4+16))
	var resultsMu sync.Mutex
	results := make([]domain.ProductRecord, 0, len(seeds))

	var wg sync.WaitGroup
	for i := 0; i < c.cfg.Workers; i++ {
		workerID := i + 1
		wg.Add(1)
		go func() {
			defer wg.Done()
			for seed := range jobs {
				if ctx.Err() != nil {
					return
				}
				rec, ok := c.processSeed(ctx, workerID, seed)
				if ok {
					resultsMu.Lock()
					results = append(results, rec)
					resultsMu.Unlock()
				}
			}
		}()
	}

enqueueLoop:
	for _, s := range seeds {
		select {
		case <-ctx.Done():
			break enqueueLoop
		case jobs <- s:
		}
	}
	close(jobs)
	wg.Wait()

	return results, ctx.Err()
}

// RunReplay streams a raw captured JSONL dataset through the exact same deduplication,
// state-machine checkpointing, validation, and metrics pipeline used in live mode.
// Stops immediately once cfg.TargetMax products are collected.
func (c *Crawler) RunReplay(ctx context.Context, path string) ([]domain.ProductRecord, error) {
	if c.adapter == nil {
		return nil, fmt.Errorf("site adapter is nil")
	}
	results := make([]domain.ProductRecord, 0, min(c.cfg.TargetMax, 300))

	skipped, err := transport.StreamRawBundles(path, func(b domain.RawBundle) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(results) >= c.cfg.TargetMax {
			return errTargetReached
		}
		start := time.Now()
		pid, pErr := c.adapter.SanitizeID(b.ProductID)
		if pErr != nil {
			c.metrics.SkippedLines.Add(1)
			c.logger.Warn("skipping invalid product id in replay", "raw_id", b.ProductID, "err", pErr)
			return nil
		}
		if !c.dedup.Add(pid) {
			c.metrics.Deduplicated.Add(1)
			return nil
		}

		// Parse before WAL registration so adapter-excluded items never pollute Excel or CrawlAudit.
		rec, parseErr := c.adapter.ParseBundle(c.cfg.BaseURL, b)
		if parseErr == nil {
			if exclude, reason := c.adapter.ShouldExclude(rec); exclude {
				c.logger.Info("skipping excluded item in replay", "adapter", c.adapter.Name(), "product_id", pid, "name", rec.ProductName, "reason", reason)
				return nil
			}
		}

		// Resume idempotently if already COMPLETED in WAL.
		if existing, ok := c.store.Get(pid); ok && existing.Status == domain.StatusCompleted {
			if parseErr != nil {
				c.logger.Warn("failed re-parsing resumed completed product", "product_id", pid, "err", parseErr)
				return nil
			}
			c.recordEnrichmentMetrics(rec)
			results = append(results, rec)
			return nil
		}

		c.metrics.Discovered.Add(1)
		if _, regErr := c.store.RegisterDiscovered(pid, b.SourceTaxonomy); regErr != nil {
			return fmt.Errorf("register discovered %s: %w", pid, regErr)
		}

		job, owner, claimed, cErr := c.store.Claim(pid, c.cfg.LeaseTTL)
		if cErr != nil {
			return fmt.Errorf("claim job %s: %w", pid, cErr)
		}
		if !claimed {
			return nil
		}

		c.metrics.RecordLatency(time.Since(start))
		if parseErr != nil {
			cls := domain.ClassOf(parseErr)
			if trErr := c.store.Transition(pid, owner, job.Version, domain.StatusFailedPermanent, cls, parseErr.Error()); trErr != nil {
				return fmt.Errorf("persist failed transition for %s: %w", pid, trErr)
			}
			c.metrics.FailedPermanent.Add(1)
			c.logger.Warn("bundle parse failed -> DLQ", "product_id", pid, "class", cls, "err", parseErr)
			return nil
		}

		if trErr := c.store.Transition(pid, owner, job.Version, domain.StatusCompleted, "", ""); trErr != nil {
			return fmt.Errorf("persist completed transition for %s: %w", pid, trErr)
		}
		c.metrics.Completed.Add(1)
		c.recordEnrichmentMetrics(rec)
		results = append(results, rec)
		return nil
	})
	c.metrics.SkippedLines.Add(int64(skipped))
	if errors.Is(err, errTargetReached) {
		return results, nil
	}
	return results, err
}

func (c *Crawler) discover(ctx context.Context) ([]domain.TaxonomySeed, error) {
	var collected []domain.TaxonomySeed
	for _, query := range c.cfg.SeedTaxonomies {
		if len(collected) >= c.cfg.TargetMax {
			break
		}
		startIdx := 0
		zeroNewPages := 0
		for {
			if ctx.Err() != nil {
				return collected, ctx.Err()
			}
			if len(collected) >= c.cfg.TargetMax {
				break
			}
			u := c.adapter.ListURL(c.cfg.BaseURL, query, startIdx)
			body, err := c.fetchResilient(ctx, u, nil)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return collected, err
				}
				if len(collected) >= c.cfg.TargetMin {
					c.logger.Warn("stopping discovery early after error (min target met)", "query", query, "start", startIdx, "err", err)
					return collected, nil
				}
				return collected, fmt.Errorf("taxonomy discovery failed (%s start=%d): %w", query, startIdx, err)
			}
			seeds, total, viewSize, pErr := c.adapter.ParseListPage(c.cfg.BaseURL, query, body)
			if pErr != nil {
				return collected, pErr
			}
			if len(seeds) == 0 {
				break
			}
			addedThisPage := 0
			for _, s := range seeds {
				if len(collected) >= c.cfg.TargetMax {
					break
				}
				if !c.dedup.Add(s.ProductID) {
					c.metrics.Deduplicated.Add(1)
					continue
				}
				if _, regErr := c.store.RegisterDiscovered(s.ProductID, s.SourceTaxonomy); regErr != nil {
					return collected, fmt.Errorf("register discovered %s: %w", s.ProductID, regErr)
				}
				c.metrics.Discovered.Add(1)
				collected = append(collected, s)
				addedThisPage++
			}
			// Guard against looping forever if upstream repeats the same page.
			if addedThisPage == 0 {
				zeroNewPages++
				if zeroNewPages >= 2 {
					c.logger.Warn("stopping taxonomy pagination after consecutive duplicate pages", "query", query, "start", startIdx)
					break
				}
			} else {
				zeroNewPages = 0
			}
			if viewSize <= 0 {
				viewSize = len(seeds)
			}
			startIdx += viewSize
			if startIdx >= total {
				break
			}
		}
	}
	return collected, nil
}

func (c *Crawler) processSeed(ctx context.Context, workerID int, seed domain.TaxonomySeed) (domain.ProductRecord, bool) {
	job, owner, claimed, err := c.store.Claim(seed.ProductID, c.cfg.LeaseTTL)
	if err != nil {
		c.logger.Error("claim failed", "worker", workerID, "product_id", seed.ProductID, "err", err)
		return domain.ProductRecord{}, false
	}
	if !claimed {
		return domain.ProductRecord{}, false
	}

	// Bound job execution strictly inside the acquired lease so we never outlive our fence.
	jobCtx := ctx
	var cancelJob context.CancelFunc
	if job.LeaseUntil != nil {
		deadline := job.LeaseUntil.Add(-5 * time.Second)
		if time.Until(deadline) > 0 {
			jobCtx, cancelJob = context.WithDeadline(ctx, deadline)
			defer cancelJob()
		}
	}

	start := time.Now()
	checkSubErr := func(name string, subErr error) (abort bool) {
		if errors.Is(subErr, context.Canceled) || ctx.Err() != nil {
			c.handleJobFailure(ctx, job, owner, context.Canceled)
			return true
		}
		if domain.ClassOf(subErr) == domain.ErrClassBlocked {
			c.handleJobFailure(ctx, job, owner, subErr)
			return true
		}
		return false
	}

	bundle, fatalErr, aborted := c.adapter.FetchBundle(jobCtx, c.cfg.BaseURL, c.cfg.ReviewsPerPage, c.fetchResilient, seed, checkSubErr)
	if aborted {
		return domain.ProductRecord{}, false
	}
	if fatalErr != nil {
		c.handleJobFailure(ctx, job, owner, fatalErr)
		return domain.ProductRecord{}, false
	}

	// Final cancel guard before committing COMPLETED.
	if ctx.Err() != nil {
		c.handleJobFailure(ctx, job, owner, context.Canceled)
		return domain.ProductRecord{}, false
	}

	rec, parseErr := c.adapter.ParseBundle(c.cfg.BaseURL, bundle)
	c.metrics.RecordLatency(time.Since(start))
	if parseErr != nil {
		if trErr := c.store.Transition(job.ProductID, owner, job.Version, domain.StatusFailedPermanent, domain.ClassOf(parseErr), parseErr.Error()); trErr != nil {
			c.logger.Error("persist parse failure failed", "product_id", job.ProductID, "err", trErr)
		}
		c.metrics.FailedPermanent.Add(1)
		return domain.ProductRecord{}, false
	}
	if exclude, reason := c.adapter.ShouldExclude(rec); exclude {
		c.logger.Info("skipping excluded item", "adapter", c.adapter.Name(), "worker", workerID, "product_id", job.ProductID, "name", rec.ProductName, "reason", reason)
		if trErr := c.store.Transition(job.ProductID, owner, job.Version, domain.StatusFailedPermanent, domain.ErrClassNonRetryable, reason); trErr != nil {
			c.logger.Error("persist exclusion failed", "product_id", job.ProductID, "err", trErr)
		}
		return domain.ProductRecord{}, false
	}

	if err := c.store.Transition(job.ProductID, owner, job.Version, domain.StatusCompleted, "", ""); err != nil {
		c.logger.Error("fenced state transition failed", "worker", workerID, "product_id", job.ProductID, "err", err)
		return domain.ProductRecord{}, false
	}
	c.metrics.Completed.Add(1)
	c.recordEnrichmentMetrics(rec)
	return rec, true
}

func (c *Crawler) handleJobFailure(rootCtx context.Context, job domain.CrawlJob, owner string, err error) {
	// Graceful cancellation MUST leave the job retryable without polluting DLQ!
	if errors.Is(err, context.Canceled) || rootCtx.Err() != nil {
		if trErr := c.store.Transition(job.ProductID, owner, job.Version, domain.StatusFailedRetryable, domain.ErrClassRetryable, "interrupted by shutdown"); trErr != nil {
			c.logger.Warn("failed marking canceled job retryable", "product_id", job.ProductID, "err", trErr)
		}
		c.metrics.FailedRetryable.Add(1)
		return
	}

	cls := domain.ClassOf(err)
	nextStatus := domain.StatusFailedPermanent
	switch cls {
	case domain.ErrClassBlocked:
		nextStatus = domain.StatusManualReview
		c.metrics.ManualReview.Add(1)
	case domain.ErrClassRetryable, domain.ErrClassRateLimited, domain.ErrClassTimeout, domain.ErrClassCircuitOpen, domain.ErrClassBulkheadFull:
		if job.Attempts <= c.cfg.MaxRetries {
			nextStatus = domain.StatusFailedRetryable
			c.metrics.FailedRetryable.Add(1)
		} else {
			nextStatus = domain.StatusManualReview
			c.metrics.ManualReview.Add(1)
		}
	default:
		c.metrics.FailedPermanent.Add(1)
	}
	if trErr := c.store.Transition(job.ProductID, owner, job.Version, nextStatus, cls, err.Error()); trErr != nil {
		c.logger.Error("persist job failure transition failed", "product_id", job.ProductID, "to", nextStatus, "err", trErr)
	}
}

// fetchResilient composes BoundedRetry -> RateLimiter -> Bulkhead -> CircuitBreaker -> Transport.
// Local throttling waits run before breaker.Allow() so backpressure timeouts never trip the
// upstream breaker or hold a HALF_OPEN probe slot idle during cooldown.
// Uses defer around recordCB so panics never leave the breaker wedged in HALF_OPEN.
func (c *Crawler) fetchResilient(ctx context.Context, rawURL string, headers map[string]string) ([]byte, error) {
	var body []byte
	policy := resilience.RetryPolicy{
		MaxAttempts: c.cfg.MaxRetries + 1, // initial attempt + MaxRetries retries
		BaseDelay:   c.cfg.RetryBaseDelay,
		MaxDelay:    c.cfg.RetryMaxDelay,
		OnRetry: func(attempt int, delay time.Duration, err error) {
			c.metrics.HTTPRetries.Add(1)
			c.logger.Warn("retrying upstream request",
				"url", rawURL, "attempt", attempt, "delay", delay, "class", domain.ClassOf(err))
		},
	}

	err := resilience.Do(ctx, policy, func(attemptCtx context.Context, _ int) (callErr error) {
		if err := c.limiter.Wait(attemptCtx); err != nil {
			return err
		}
		releaseBH, err := c.bulkhead.Acquire(attemptCtx)
		if err != nil {
			return err
		}
		defer releaseBH()

		recordCB, cbErr := c.breaker.Allow()
		if cbErr != nil {
			return cbErr
		}
		t0 := time.Now()
		recorded := false
		defer func() {
			if r := recover(); r != nil {
				recordCB(time.Since(t0), domain.NewError(domain.ErrClassAmbiguous, rawURL, fmt.Sprintf("transport panic: %v", r), nil))
				panic(r)
			}
			if !recorded {
				recordCB(time.Since(t0), callErr)
			}
		}()

		reqCtx, cancel := context.WithTimeout(attemptCtx, c.cfg.RequestTimeout)
		defer cancel()

		t0 = time.Now()
		c.metrics.HTTPRequests.Add(1)
		data, fetchErr := c.client.FetchJSON(reqCtx, rawURL, headers)
		recorded = true
		recordCB(time.Since(t0), fetchErr)

		if fetchErr != nil {
			if errors.Is(fetchErr, context.Canceled) {
				return fetchErr
			}
			switch domain.ClassOf(fetchErr) {
			case domain.ErrClassRateLimited:
				c.metrics.RateLimited.Add(1)
				backoff := domain.RetryAfterOf(fetchErr)
				if backoff <= 0 {
					backoff = 5 * time.Second
				}
				c.limiter.Penalize(backoff)
			case domain.ErrClassRetryable:
				if ra := domain.RetryAfterOf(fetchErr); ra > 0 {
					c.limiter.Penalize(ra)
				}
			case domain.ErrClassBlocked:
				c.metrics.WAFBlocked.Add(1)
				cd := c.cfg.WAFCooldown
				if cd <= 0 {
					cd = 15 * time.Second
				}
				c.limiter.Penalize(cd)
			}
			return fetchErr
		}

		c.metrics.BytesReceived.Add(int64(len(data)))
		body = data
		return nil
	})
	return body, err
}

func (c *Crawler) recordEnrichmentMetrics(rec domain.ProductRecord) {
	if len(rec.SizeChartTables) > 0 {
		c.metrics.sizeChartFound.Add(1)
		for _, t := range rec.SizeChartTables {
			if t.SourceType == "garment-measurement" {
				c.metrics.garmentFound.Add(1)
				break
			}
		}
	}
	if len(rec.Reviews) > 0 || rec.ReviewSummary.TotalReviewCount > 0 {
		c.metrics.reviewsFound.Add(1)
	}
	if len(rec.CoordinatedProducts) > 0 {
		c.metrics.ctlFound.Add(1)
	}
}

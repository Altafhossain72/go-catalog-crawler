package config

import (
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// Config holds runtime configuration validated fail-fast at startup.
type Config struct {
	Mode              string        // "replay" | "http"
	InputJSONL        string        // path to raw captured JSONL for replay mode
	OutputXLSX        string        // path to generated .xlsx file
	StateWAL          string        // path to checkpoint/WAL file
	DLQPath           string        // path to dead-letter export JSONL
	TargetMin         int           // required minimum product count (default 200)
	TargetMax         int           // required maximum product count (default 300)
	Workers           int           // bounded worker pool size
	MaxInFlight       int           // bulkhead semaphore capacity
	RatePerSecond     float64       // token bucket refill rate
	RateBurst         int           // token bucket burst size
	RequestTimeout    time.Duration // per-request context timeout
	LeaseTTL          time.Duration // worker lease TTL (must strictly exceed RequestTimeout + margin)
	MaxRetries        int           // number of retry attempts after initial try (total attempts = MaxRetries+1)
	RetryBaseDelay    time.Duration // initial exponential backoff delay
	RetryMaxDelay     time.Duration // max backoff cap
	MaxResponseBytes  int64         // hard response body read cap to prevent OOM
	ReviewsPerPage    int           // page size for Bazaarvoice/reviews API
	CBFailureRate     float64       // circuit breaker failure ratio (0, 1]
	CBMinRequests     int           // minimum requests before evaluating trip
	CBOpenDuration    time.Duration // cooldown before half-open probe
	CBSlowCall        time.Duration // latency threshold considered slow (0 disables)
	WAFCooldown       time.Duration // global limiter pause after 403/WAF block
	MaxPenalty        time.Duration // hard ceiling on adaptive Retry-After / WAF cooldown
	MetricsAddr       string        // optional HTTP address for /healthz and /metrics (empty disables)
	SeedTaxonomies    []string      // Adidas JP men's taxonomy queries
	BaseURL           string        // canonical storefront base URL
	AllowSmallCatalog bool          // permits < TargetMin in unit/fixture smoke runs
	AllowPartial      bool          // permits exit 0 on partial hard errors if >= TargetMin
	UserAgent         string
}

// DefaultConfig returns production-safe defaults tailored to the 200-300 product brief.
func DefaultConfig() Config {
	return Config{
		Mode:             "replay",
		OutputXLSX:       "output/adidas_jp_men_products.xlsx",
		StateWAL:         "output/crawl_state.wal.jsonl",
		DLQPath:          "output/dead_letters.jsonl",
		TargetMin:        200,
		TargetMax:        300,
		Workers:          3,
		MaxInFlight:      4,
		RatePerSecond:    1.5,
		RateBurst:        2,
		RequestTimeout:   15 * time.Second,
		LeaseTTL:         60 * time.Second,
		MaxRetries:       3,
		RetryBaseDelay:   1 * time.Second,
		RetryMaxDelay:    20 * time.Second,
		MaxResponseBytes: 4 * 1024 * 1024, // 4 MiB hard cap per response
		ReviewsPerPage:   20,
		CBFailureRate:    0.50,
		CBMinRequests:    6,
		CBOpenDuration:   30 * time.Second,
		CBSlowCall:       8 * time.Second,
		WAFCooldown:      15 * time.Second,
		MaxPenalty:       60 * time.Second,
		BaseURL:          "https://www.adidas.jp",
		SeedTaxonomies: []string{
			"メンズ-ウェア・服",
			"メンズ-シューズ・靴-スニーカー",
			"メンズ-シューズ・靴-ランニング",
			"ボトムス-メンズ",
		},
		UserAgent: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
	}
}

// Normalize lowercases/trims string fields before validation & dispatch.
func (c *Config) Normalize() {
	c.Mode = strings.ToLower(strings.TrimSpace(c.Mode))
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	c.InputJSONL = strings.TrimSpace(c.InputJSONL)
	c.OutputXLSX = strings.TrimSpace(c.OutputXLSX)
	c.StateWAL = strings.TrimSpace(c.StateWAL)
	c.DLQPath = strings.TrimSpace(c.DLQPath)
}

// Validate enforces production invariants before any work starts.
func (c *Config) Validate() error {
	c.Normalize()
	switch c.Mode {
	case "replay", "http":
	default:
		return fmt.Errorf("invalid mode %q: must be one of replay, http", c.Mode)
	}
	if c.Mode == "replay" && c.InputJSONL == "" {
		return fmt.Errorf("replay mode requires InputJSONL path")
	}
	if c.Mode == "http" && len(c.SeedTaxonomies) == 0 {
		return fmt.Errorf("http mode requires at least one SeedTaxonomy")
	}
	if c.OutputXLSX == "" {
		return fmt.Errorf("OutputXLSX path is required")
	}
	if c.StateWAL != "" && c.DLQPath != "" && filepath.Clean(c.StateWAL) == filepath.Clean(c.DLQPath) {
		return fmt.Errorf("StateWAL and DLQPath must be distinct files")
	}
	if c.TargetMax <= 0 || c.TargetMin < 0 || c.TargetMin > c.TargetMax || c.TargetMax > 1_000_000 {
		return fmt.Errorf("invalid target bounds: min=%d max=%d", c.TargetMin, c.TargetMax)
	}
	if !c.AllowSmallCatalog && (c.TargetMin < 200 || c.TargetMax > 300) {
		return fmt.Errorf("assignment bounds require 200..300 products (got %d..%d); set AllowSmallCatalog for tests", c.TargetMin, c.TargetMax)
	}
	if c.Workers <= 0 || c.Workers > 64 {
		return fmt.Errorf("workers must be in [1, 64], got %d", c.Workers)
	}
	if c.MaxInFlight <= 0 || c.MaxInFlight > 256 {
		return fmt.Errorf("MaxInFlight must be in [1, 256], got %d", c.MaxInFlight)
	}
	if math.IsNaN(c.RatePerSecond) || math.IsInf(c.RatePerSecond, 0) || c.RatePerSecond <= 0 || c.RateBurst <= 0 {
		return fmt.Errorf("rate limiter must have finite positive rate (%f) and burst (%d)", c.RatePerSecond, c.RateBurst)
	}
	if c.RequestTimeout <= 0 {
		return fmt.Errorf("RequestTimeout must be positive")
	}
	minLease := c.RequestTimeout + 5*time.Second
	if c.LeaseTTL < minLease {
		return fmt.Errorf("LeaseTTL (%s) must be >= RequestTimeout+5s (%s)", c.LeaseTTL, minLease)
	}
	if c.MaxRetries < 0 || c.MaxRetries > 10 {
		return fmt.Errorf("MaxRetries must be in [0, 10], got %d", c.MaxRetries)
	}
	if c.RetryBaseDelay <= 0 || c.RetryMaxDelay < c.RetryBaseDelay {
		return fmt.Errorf("invalid retry delays: base=%s max=%s", c.RetryBaseDelay, c.RetryMaxDelay)
	}
	if c.MaxResponseBytes < 1024 || c.MaxResponseBytes > 64*1024*1024 {
		return fmt.Errorf("MaxResponseBytes must be in [1KiB, 64MiB], got %d", c.MaxResponseBytes)
	}
	if c.ReviewsPerPage <= 0 || c.ReviewsPerPage > 100 {
		return fmt.Errorf("ReviewsPerPage must be in [1, 100], got %d", c.ReviewsPerPage)
	}
	if math.IsNaN(c.CBFailureRate) || math.IsInf(c.CBFailureRate, 0) || c.CBFailureRate <= 0 || c.CBFailureRate > 1 {
		return fmt.Errorf("CBFailureRate must be finite in (0, 1], got %f", c.CBFailureRate)
	}
	if c.CBMinRequests <= 0 {
		return fmt.Errorf("CBMinRequests must be positive")
	}
	if c.CBOpenDuration <= 0 {
		return fmt.Errorf("CBOpenDuration must be positive")
	}
	if c.CBSlowCall < 0 || c.WAFCooldown < 0 || c.MaxPenalty < 0 {
		return fmt.Errorf("durations CBSlowCall/WAFCooldown/MaxPenalty must be non-negative")
	}
	if err := validateBaseURL(c.BaseURL); err != nil {
		return err
	}
	return nil
}

func validateBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid BaseURL %q: %w", raw, err)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("BaseURL %q must include a host", raw)
	}
	if u.User != nil {
		return fmt.Errorf("BaseURL %q must not embed credentials", raw)
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if host == "127.0.0.1" || host == "localhost" || host == "::1" {
			return nil
		}
		return fmt.Errorf("BaseURL %q must use HTTPS (plain HTTP allowed only for loopback tests)", raw)
	default:
		return fmt.Errorf("BaseURL %q uses unsupported scheme %q", raw, u.Scheme)
	}
}

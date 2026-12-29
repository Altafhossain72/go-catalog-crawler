package domain

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// ErrorClass defines how the crawler pipeline classifies and reacts to failures.
// Enforces a fail-closed taxonomy: unknown/transient/ambiguous outcomes never silently
// masquerade as success or deletion.
type ErrorClass string

const (
	ErrClassRetryable         ErrorClass = "RETRYABLE"
	ErrClassNonRetryable      ErrorClass = "NON_RETRYABLE"
	ErrClassNotFound          ErrorClass = "NOT_FOUND"
	ErrClassRateLimited       ErrorClass = "RATE_LIMITED"
	ErrClassBlocked           ErrorClass = "BLOCKED_WAF"
	ErrClassCircuitOpen       ErrorClass = "CIRCUIT_OPEN"
	ErrClassBulkheadFull      ErrorClass = "BULKHEAD_FULL"
	ErrClassParse             ErrorClass = "PARSE_ERROR"
	ErrClassInvalidTransition ErrorClass = "INVALID_STATE_TRANSITION"
	ErrClassTimeout           ErrorClass = "TIMEOUT"
	ErrClassSizeExceeded      ErrorClass = "RESPONSE_SIZE_EXCEEDED"
	ErrClassAmbiguous         ErrorClass = "AMBIGUOUS"
)

// CrawlError is a structured error carrying classification, HTTP status, target URL,
// optional Retry-After hint, and wrapped cause.
type CrawlError struct {
	Class      ErrorClass
	StatusCode int
	URL        string
	Message    string
	RetryAfter time.Duration
	Cause      error
}

func (e *CrawlError) Error() string {
	base := fmt.Sprintf("[%s]", e.Class)
	if e.StatusCode > 0 {
		base += fmt.Sprintf(" http=%d", e.StatusCode)
	}
	if e.URL != "" {
		base += fmt.Sprintf(" url=%s", e.URL)
	}
	if e.Message != "" {
		base += ": " + e.Message
	}
	if e.Cause != nil {
		base += " (" + e.Cause.Error() + ")"
	}
	return base
}

func (e *CrawlError) Unwrap() error { return e.Cause }

// IsRetryable reports whether bounded retry with backoff is appropriate.
// Notably, BLOCKED_WAF (403 bot wall) is NOT blindly retried to avoid hammering upstream
// or triggering escalating bans; it trips circuit protection and escalates cleanly.
func (e *CrawlError) IsRetryable() bool {
	switch e.Class {
	case ErrClassRetryable, ErrClassRateLimited, ErrClassTimeout, ErrClassBulkheadFull:
		return true
	default:
		return false
	}
}

// TripsCircuit reports whether this error indicates upstream distress/unavailability
// that should count toward the circuit breaker failure threshold.
func (e *CrawlError) TripsCircuit() bool {
	switch e.Class {
	case ErrClassBlocked, ErrClassRateLimited, ErrClassTimeout, ErrClassRetryable, ErrClassAmbiguous:
		return true
	default:
		return false
	}
}

// NewError creates a CrawlError.
func NewError(class ErrorClass, url, msg string, cause error) *CrawlError {
	return &CrawlError{Class: class, URL: url, Message: msg, Cause: cause}
}

// ClassifyHTTPStatus maps raw HTTP status codes fail-closed.
// 5xx is retryable/transient; 429 is rate-limited; 403 is BLOCKED_WAF (do not blind-retry);
// 404/410 is NOT_FOUND; unexpected 4xx is NON_RETRYABLE.
func ClassifyHTTPStatus(status int, url string, retryAfter time.Duration) *CrawlError {
	switch {
	case status == http.StatusTooManyRequests:
		return &CrawlError{
			Class:      ErrClassRateLimited,
			StatusCode: status,
			URL:        url,
			Message:    "upstream rate limited request",
			RetryAfter: retryAfter,
		}
	case status == http.StatusForbidden:
		return &CrawlError{
			Class:      ErrClassBlocked,
			StatusCode: status,
			URL:        url,
			Message:    "access denied / possible WAF or bot protection",
		}
	case status == http.StatusNotFound || status == http.StatusGone:
		return &CrawlError{
			Class:      ErrClassNotFound,
			StatusCode: status,
			URL:        url,
			Message:    "resource not found",
		}
	case status == http.StatusRequestTimeout:
		return &CrawlError{
			Class:      ErrClassTimeout,
			StatusCode: status,
			URL:        url,
			Message:    "request timeout",
		}
	case status >= 500 && status <= 599:
		return &CrawlError{
			Class:      ErrClassRetryable,
			StatusCode: status,
			URL:        url,
			Message:    fmt.Sprintf("upstream server error %d", status),
			RetryAfter: retryAfter,
		}
	case status >= 400 && status <= 499:
		return &CrawlError{
			Class:      ErrClassNonRetryable,
			StatusCode: status,
			URL:        url,
			Message:    fmt.Sprintf("client error %d", status),
		}
	default:
		return &CrawlError{
			Class:      ErrClassAmbiguous,
			StatusCode: status,
			URL:        url,
			Message:    fmt.Sprintf("unexpected HTTP status %d", status),
		}
	}
}

// ClassOf extracts the ErrorClass from any error value.
func ClassOf(err error) ErrorClass {
	if err == nil {
		return ""
	}
	var ce *CrawlError
	if errors.As(err, &ce) {
		return ce.Class
	}
	return ErrClassAmbiguous
}

// IsRetryable checks whether an arbitrary error should be retried.
func IsRetryable(err error) bool {
	if err == nil {
		return false
	}
	var ce *CrawlError
	if errors.As(err, &ce) {
		return ce.IsRetryable()
	}
	return false
}

// RetryAfterOf returns a server-provided Retry-After hint if present.
func RetryAfterOf(err error) time.Duration {
	var ce *CrawlError
	if errors.As(err, &ce) {
		return ce.RetryAfter
	}
	return 0
}

// TripsCircuit reports whether err should increment circuit breaker failure counters.
// Caller-initiated context.Canceled is NOT an upstream failure.
func TripsCircuit(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var ce *CrawlError
	if errors.As(err, &ce) {
		return ce.TripsCircuit()
	}
	return true
}

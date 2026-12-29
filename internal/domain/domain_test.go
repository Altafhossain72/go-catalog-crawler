package domain_test

import (
	"context"
	"testing"

	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
)

func TestTripsCircuitIgnoresContextCanceled(t *testing.T) {
	if domain.TripsCircuit(context.Canceled) {
		t.Fatalf("context.Canceled must NOT trip circuit breaker")
	}
	if !domain.TripsCircuit(domain.ClassifyHTTPStatus(503, "https://x", 0)) {
		t.Fatalf("503 should trip circuit breaker")
	}
	if domain.ClassifyHTTPStatus(403, "https://x", 0).IsRetryable() {
		t.Fatalf("403 BLOCKED_WAF must NOT be retryable")
	}
}

func TestStateMachineRejectsInvalidTransitions(t *testing.T) {
	if err := domain.ValidateTransition(domain.StatusInFlight, domain.StatusInFlight); err == nil {
		t.Fatalf("IN_FLIGHT -> IN_FLIGHT must be rejected by ValidateTransition")
	}
	if !domain.CanReclaimExpiredLease(domain.StatusInFlight) {
		t.Fatalf("expired IN_FLIGHT lease should be reclaimable via store.Claim")
	}
	if err := domain.ValidateTransition(domain.StatusCompleted, domain.StatusInFlight); err == nil {
		t.Fatalf("terminal COMPLETED cannot re-enter IN_FLIGHT")
	}
}

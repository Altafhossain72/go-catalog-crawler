package domain

import "fmt"

// JobStatus represents an explicit state in a product crawl workflow.
// No implicit flags; every transition is validated and fenced by monotonic Version.
type JobStatus string

const (
	StatusDiscovered      JobStatus = "DISCOVERED"
	StatusInFlight        JobStatus = "IN_FLIGHT"
	StatusCompleted       JobStatus = "COMPLETED"
	StatusFailedRetryable JobStatus = "FAILED_RETRYABLE"
	StatusFailedPermanent JobStatus = "FAILED_PERMANENT"
	StatusManualReview    JobStatus = "PENDING_MANUAL_REVIEW"
)

// IsTerminal returns true when no automatic worker should re-process the job.
func (s JobStatus) IsTerminal() bool {
	switch s {
	case StatusCompleted, StatusFailedPermanent, StatusManualReview:
		return true
	default:
		return false
	}
}

var allowedTransitions = map[JobStatus]map[JobStatus]bool{
	StatusDiscovered: {
		StatusInFlight:        true,
		StatusFailedPermanent: true,
	},
	StatusInFlight: {
		StatusCompleted:       true,
		StatusFailedRetryable: true,
		StatusFailedPermanent: true,
		StatusManualReview:    true,
	},
	StatusFailedRetryable: {
		StatusInFlight:        true,
		StatusFailedPermanent: true,
		StatusManualReview:    true,
	},
	// Terminal states permit no automatic transitions.
	StatusCompleted:       {},
	StatusFailedPermanent: {},
	StatusManualReview:    {},
}

// CanReclaimExpiredLease reports whether an expired IN_FLIGHT job may be re-claimed.
func CanReclaimExpiredLease(s JobStatus) bool {
	return s == StatusInFlight
}

// ValidateTransition enforces the workflow state machine.
func ValidateTransition(from, to JobStatus) error {
	if from == "" {
		if to == StatusDiscovered {
			return nil
		}
		return NewError(ErrClassInvalidTransition, "",
			fmt.Sprintf("new job must start at %s, got %s", StatusDiscovered, to), nil)
	}
	next, ok := allowedTransitions[from]
	if !ok || !next[to] {
		return NewError(ErrClassInvalidTransition, "",
			fmt.Sprintf("illegal state transition %s -> %s", from, to), nil)
	}
	return nil
}

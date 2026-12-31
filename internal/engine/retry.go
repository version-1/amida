package engine

import (
	"math"
	"slices"
	"time"
)

type ErrorClass string

const (
	Timeout     ErrorClass = "timeout"
	Transient   ErrorClass = "transient"
	RateLimit   ErrorClass = "rate_limit"
	Validation  ErrorClass = "validation"
	Permission  ErrorClass = "permission"
	Execution   ErrorClass = "execution"
	WaitTimeout ErrorClass = "wait_timeout"
	Unknown     ErrorClass = "unknown"
)

type RetryPolicy struct {
	MaxAttempts int          `json:"max_attempts"`
	IntervalMS  int64        `json:"interval_ms"`
	Multiplier  float64      `json:"multiplier"`
	Errors      []ErrorClass `json:"errors"`
}

// The zero policy allows only the initial attempt. An explicit error list
// replaces the defaults, including for output validation failures.
func (p RetryPolicy) delay(class ErrorClass, attempt int) (time.Duration, bool) {
	if class == "" || attempt >= p.MaxAttempts {
		return 0, false
	}
	targets := p.Errors
	if targets == nil {
		targets = []ErrorClass{Timeout, Transient, RateLimit}
	}
	if !slices.Contains(targets, class) {
		return 0, false
	}
	if p.IntervalMS == 0 {
		return 0, true
	}
	factor := max(1, p.Multiplier)
	ns := float64(p.IntervalMS) * float64(time.Millisecond) * math.Pow(factor, float64(attempt-1))
	if ns >= float64(math.MaxInt64) || ns < 0 || math.IsNaN(ns) {
		return 0, false
	}
	return time.Duration(ns), true
}

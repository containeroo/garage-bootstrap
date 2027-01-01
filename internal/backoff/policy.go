// Package backoff calculates delays between Garage API requests.
package backoff

import (
	"errors"
	"time"
)

// Strategy controls how the delay changes after each failure.
type Strategy string

const (
	// Exponential doubles the delay until it reaches MaxInterval.
	Exponential Strategy = "exponential"
	// Linear waits the same interval between attempts.
	Linear Strategy = "linear"
)

// Policy limits retries for one API operation.
type Policy struct {
	// Strategy selects the delay calculation.
	Strategy Strategy
	// Interval is the initial wait after a transient failure.
	Interval time.Duration
	// MaxInterval caps each wait.
	MaxInterval time.Duration
	// MaxAttempts counts the initial request and all retries.
	MaxAttempts int
}

// Default returns the retry settings shared by serve, apply, and plan.
func Default() Policy {
	return Policy{
		Strategy:    Exponential,
		Interval:    time.Second,
		MaxInterval: 5 * time.Minute,
		MaxAttempts: 9,
	}
}

// Validate rejects invalid settings before the first API call.
func (p Policy) Validate() error {
	switch {
	case p.Strategy != Exponential && p.Strategy != Linear:
		return errors.New("retry-strategy must be exponential or linear")
	case p.Interval <= 0:
		return errors.New("retry-interval must be positive")
	case p.MaxInterval < p.Interval:
		return errors.New("retry-max-interval must be at least retry-interval")
	case p.MaxAttempts < 1:
		return errors.New("retry-max-attempts must be at least 1")
	}
	return nil
}

// Delay returns the wait after a failed attempt, starting with attempt one.
func (p Policy) Delay(attempt int) time.Duration {
	if p.Strategy == Linear {
		return p.Interval
	}

	delay := p.Interval
	for attempt > 1 {
		// Check before doubling so even the largest duration cannot overflow.
		if delay > p.MaxInterval/2 {
			return p.MaxInterval
		}
		delay *= 2
		attempt--
	}
	return delay
}

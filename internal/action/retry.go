package action

import (
	"context"
	"errors"
	"log/slog"
	"time"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/httpx"
)

// RetryPolicy controls retry-on-RetryableError behavior for fn calls
// (typically engine.Compute or committer API operations).
type RetryPolicy struct {
	Retries int           // total attempts = Retries + 1
	Delay   time.Duration // wait between attempts
	// Logger receives a Warn record for each failed attempt that is
	// retried. nil uses slog.Default().
	Logger *slog.Logger
}

// Do invokes fn up to (Retries + 1) times. It retries when fn's
// returned error is wrapped (anywhere in the chain) in
// *xerrors.RetryableError. Any other error class fails fast — no
// further attempts, return immediately.
//
// errors.As is used (research R-002) so wrapped chains like
// fmt.Errorf("engine: %w", retryErr) are recognized correctly.
//
// A retryable error that is a GitHub rate limit with a known reset time
// waits until that reset when it is later than Delay, or ends the
// retries when the reset is more than [httpx.RateLimitBackoffCap] away.
//
// Context cancellation aborts the loop; ctx.Err() is returned even
// when fn's last call had not yet failed.
func (p RetryPolicy) Do(ctx context.Context, fn func() error) error {
	attempts := p.Retries + 1
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := fn()
		if err == nil {
			return nil
		}
		lastErr = err

		var re *xerrors.RetryableError
		if !errors.As(err, &re) {
			// Non-retryable: fail-fast.
			return err
		}

		if i < attempts-1 {
			delay, ok := retryDelay(err, p.Delay)
			if !ok {
				return err
			}
			logger := p.Logger
			if logger == nil {
				logger = slog.Default()
			}
			logger.Warn("attempt failed; retrying",
				"attempt", i+1, "attempts", attempts, "delay", delay, "err", err)
			timer := time.NewTimer(delay)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			}
		}
	}
	return lastErr
}

// retryDelay is the wait before retrying after err: delay, or until the
// reset of a rate limit err carries when that is later. ok is false
// when the reset is more than [httpx.RateLimitBackoffCap] away.
func retryDelay(err error, delay time.Duration) (time.Duration, bool) {
	var rateLimitErr *httpx.RateLimitedError
	if !errors.As(err, &rateLimitErr) || rateLimitErr.RetryAt.IsZero() {
		return delay, true
	}
	untilReset := time.Until(rateLimitErr.RetryAt)
	if untilReset > httpx.RateLimitBackoffCap {
		return 0, false
	}
	return max(delay, untilReset), true
}

package action

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/httpx"
)

func TestRetry_FirstSuccess(t *testing.T) {
	t.Parallel()
	p := RetryPolicy{Retries: 3, Delay: time.Millisecond}
	calls := 0
	err := p.Do(context.Background(), func() error { calls++; return nil })
	if err != nil {
		t.Errorf("err = %v", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1", calls)
	}
}

func TestRetry_RetryableThenSuccess(t *testing.T) {
	t.Parallel()
	p := RetryPolicy{Retries: 3, Delay: time.Millisecond}
	calls := 0
	err := p.Do(context.Background(), func() error {
		calls++
		if calls == 1 {
			return xerrors.NewRetryableError(errors.New("transient"))
		}
		return nil
	})
	if err != nil {
		t.Errorf("err = %v", err)
	}
	if calls != 2 {
		t.Errorf("calls = %d, want 2", calls)
	}
}

func TestRetry_NonRetryable_FailFast(t *testing.T) {
	t.Parallel()
	p := RetryPolicy{Retries: 3, Delay: time.Millisecond}
	calls := 0
	want := errors.New("plain")
	err := p.Do(context.Background(), func() error {
		calls++
		return want
	})
	if !errors.Is(err, want) {
		t.Errorf("err = %v, want plain sentinel via errors.Is", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1 (fail-fast)", calls)
	}
}

func TestRetry_ContextCancel_DuringDelay(t *testing.T) {
	t.Parallel()
	policy := RetryPolicy{Retries: 3, Delay: 100 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	err := policy.Do(ctx, func() error {
		calls++
		return xerrors.NewRetryableError(errors.New("transient"))
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if calls < 1 || calls > 4 {
		t.Errorf("calls = %d, expected 1..4", calls)
	}
}

func TestRetry_ContextCancel_BeforeAttempt(t *testing.T) {
	t.Parallel()
	p := RetryPolicy{Retries: 3, Delay: time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	err := p.Do(ctx, func() error { calls++; return nil })
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if calls != 0 {
		t.Errorf("calls = %d, want 0 (cancel before first attempt)", calls)
	}
}

func TestRetry_RetriesZero(t *testing.T) {
	t.Parallel()
	p := RetryPolicy{Retries: 0, Delay: time.Millisecond}
	calls := 0
	_ = p.Do(context.Background(), func() error {
		calls++
		return xerrors.NewRetryableError(errors.New("x"))
	})
	if calls != 1 {
		t.Errorf("calls = %d, want 1 (Retries=0 = single attempt)", calls)
	}
}

// TestRetry_Exhausted asserts every failed attempt that is
// retried is logged at Warn with its error, and the last one is not
// (the caller reports it).
func TestRetry_Exhausted(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	policy := RetryPolicy{Retries: 2, Delay: time.Millisecond, Logger: slog.New(slog.NewTextHandler(&buf, nil))}
	calls := 0
	err := policy.Do(context.Background(), func() error {
		calls++
		return fmt.Errorf("engine: %w", xerrors.NewRetryableError(fmt.Errorf("upstream 502 on call %d", calls)))
	})
	var retryable *xerrors.RetryableError
	if calls != 3 || !errors.As(err, &retryable) {
		t.Fatalf("got %d calls and %v, want 3 calls and a retryable error", calls, err)
	}
	got := buf.String()
	if count := strings.Count(got, `msg="attempt failed; retrying"`); count != 2 {
		t.Errorf("retry warnings = %d, want 2 for 3 attempts:\n%s", count, got)
	}
	for _, want := range []string{"level=WARN", "attempt=1", "attempt=2", "upstream 502 on call 1", "upstream 502 on call 2"} {
		if !strings.Contains(got, want) {
			t.Errorf("log missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "call 3") {
		t.Errorf("last attempt logged as retried:\n%s", got)
	}
}

// TestRetryDelay verifies that a rate limit's known reset lengthens the
// wait, and one beyond httpx.RateLimitBackoffCap ends the retries.
func TestRetryDelay(t *testing.T) {
	t.Parallel()
	limited := func(retryAt time.Time) error {
		return xerrors.NewRetryableError(fmt.Errorf("update: %w", &httpx.RateLimitedError{RetryAt: retryAt}))
	}
	if delay, ok := retryDelay(errors.New("plain"), time.Second); !ok || delay != time.Second {
		t.Errorf("plain error: %v, %v; want 1s, true", delay, ok)
	}
	if delay, ok := retryDelay(limited(time.Time{}), time.Second); !ok || delay != time.Second {
		t.Errorf("no reset: %v, %v; want 1s, true", delay, ok)
	}
	if delay, ok := retryDelay(limited(time.Now().Add(time.Minute)), time.Second); !ok || delay < 50*time.Second {
		t.Errorf("reset in 1m: %v, %v; want about 1m, true", delay, ok)
	}
	if delay, ok := retryDelay(limited(time.Now().Add(time.Millisecond)), time.Second); !ok || delay != time.Second {
		t.Errorf("reset sooner than delay: %v, %v; want 1s, true", delay, ok)
	}
	if _, ok := retryDelay(limited(time.Now().Add(time.Hour)), time.Second); ok {
		t.Error("reset in 1h: ok = true, want the retries ended")
	}
}

package deck

import (
	"context"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	githubRetryAttempts    = 3
	githubRetryFirstWindow = 250 * time.Millisecond
	githubRetryWaitBudget  = 4 * time.Second
)

// A githubRetry is shared by all workers using one GitHub rate-limit bucket.
// Search and ordinary REST requests must have separate instances.
type githubRetry struct {
	mu        sync.Mutex
	holdUntil time.Time
	holdMeta  FetchMeta
	changed   chan struct{}

	jitter func(time.Duration) time.Duration
}

func newGitHubRetry() *githubRetry {
	return &githubRetry{
		changed: make(chan struct{}),
		jitter: func(window time.Duration) time.Duration {
			half := window / 2
			return half + time.Duration(rand.Int64N(int64(window-half)))
		},
	}
}

// The third result flags a 200 whose body was interrupted at the transport layer.
// It is kept separate from FetchMeta so a generic representation error cannot
// make a successful HTTP status eligible for retry.
type githubAttempt func() (result FetchResult[[]byte], header http.Header, interruptedBody bool)

func statusOnlyAttempt(attempt func() (FetchResult[[]byte], http.Header)) githubAttempt {
	return func() (FetchResult[[]byte], http.Header, bool) {
		result, headers := attempt()
		return result, headers, false
	}
}

// run returns the last real response, unless a stronger shared hold prevents a
// request; then it returns that rate-limit diagnostic without response headers.
// On cancellation it returns the last response (or a synthetic transport error
// before any attempt); the caller must check ctx.Err() before using the result.
func (r *githubRetry) run(ctx context.Context, attempt func() (FetchResult[[]byte], http.Header)) (FetchResult[[]byte], http.Header) {
	return r.runWithLimit(ctx, githubRetryAttempts, statusOnlyAttempt(attempt))
}

// runOnce applies the same gate and records rate limits but never retries the
// unconditional request made after an unexpected 304.
func (r *githubRetry) runOnce(ctx context.Context, attempt func() (FetchResult[[]byte], http.Header)) (FetchResult[[]byte], http.Header) {
	return r.runWithLimit(ctx, 1, statusOnlyAttempt(attempt))
}

func (r *githubRetry) runWithLimit(ctx context.Context, limit int, attempt githubAttempt) (FetchResult[[]byte], http.Header) {
	result := FetchResult[[]byte]{Meta: classifyHTTP(0, nil, time.Now())}
	var header http.Header
	var notBefore time.Time
	remainingWait := githubRetryWaitBudget

	for attempts := 0; ; {
		if ctx.Err() != nil {
			return result, header
		}
		// Snapshot the gate before every attempt, including the first. Requests
		// already admitted here are in flight as far as the gate is concerned;
		// network I/O never runs with the mutex held.
		sharedUntil, sharedMeta, changed := r.hold()
		readyAt := notBefore
		fromShared := sharedUntil.After(readyAt)
		if fromShared {
			readyAt = sharedUntil
		}
		now := time.Now()
		delay := max(0, readyAt.Sub(now))
		if delay > remainingWait {
			if fromShared {
				return FetchResult[[]byte]{Meta: sharedMeta}, nil
			}
			return result, header
		}
		if delay > 0 {
			waitForGitHubRetry(ctx, delay, changed)
			// Only time spent waiting counts, not time spent doing HTTP. A new
			// shared hold may wake us early: charge the elapsed time, then recheck.
			remainingWait -= max(0, time.Since(now))
			continue
		}
		if ctx.Err() != nil {
			return result, header
		}
		var interruptedBody bool
		result, header, interruptedBody = attempt()
		attempts++
		meta := result.Meta
		rateLimited := meta.Status == FetchRateLimited && (meta.HTTPStatus == http.StatusTooManyRequests || meta.HTTPStatus == http.StatusForbidden)
		if !rateLimited {
			status := meta.HTTPStatus
			retryable := status == 0 || status == http.StatusRequestTimeout || status >= 500 && status < 600 || status == http.StatusOK && interruptedBody
			if attempts == limit || !retryable {
				return result, header
			}
		}
		now = time.Now()
		notBefore = now.Add(max(r.jitter(githubRetryFirstWindow<<(attempts-1)), githubServerRetryDelay(meta, header, now, rateLimited)))
		if rateLimited {
			// Publish even on the final attempt so siblings don't immediately
			// send another request into a limit with no time hint.
			r.extendHold(notBefore, meta)
		}
		if attempts == limit {
			return result, header
		}
	}
}

func (r *githubRetry) hold() (time.Time, FetchMeta, <-chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.holdUntil, r.holdMeta, r.changed
}

func (r *githubRetry) extendHold(until time.Time, meta FetchMeta) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if until.After(r.holdUntil) {
		r.holdUntil, r.holdMeta = until, meta
		close(r.changed)
		r.changed = make(chan struct{})
	}
}

func githubServerRetryDelay(meta FetchMeta, header http.Header, now time.Time, rateLimited bool) time.Duration {
	delay := meta.RetryAfter
	if delay > 0 && !meta.FetchedAt.IsZero() {
		delay = meta.FetchedAt.Add(delay).Sub(now)
	}
	// FetchMeta cannot represent very large decimal Retry-After values. A
	// syntactically valid overflow must still prevent an immediate retry.
	if meta.RetryAfter == 0 {
		raw := strings.TrimSpace(header.Get("Retry-After"))
		if sec, _ := strconv.ParseUint(raw, 10, 64); sec > uint64(math.MaxInt64/int64(time.Second)) && strings.Trim(raw, "0123456789") == "" {
			delay = time.Duration(math.MaxInt64)
		}
	}
	if rateLimited {
		delay = max(delay, meta.RateResetAt.Sub(now))
	}
	return delay
}

func waitForGitHubRetry(ctx context.Context, delay time.Duration, changed <-chan struct{}) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-changed:
	case <-timer.C:
	}
}
